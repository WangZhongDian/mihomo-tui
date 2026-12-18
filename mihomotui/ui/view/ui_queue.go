package view

import (
	"sync"
	"time"

	"github.com/rivo/tview"
	"mihomotui/mihomotui/ui/kit"
)

// appDo 是把更新送进 UI 线程的正确方式：**永不阻塞调用方**。
//
// 背景：tview 的 QueueUpdate / QueueUpdateDraw 会阻塞到事件循环把函数
// 执行完才返回。它在事件循环内部被调用时就是"自己等自己"——事件循环被
// 卡住，界面不再绘制、也不再响应按键，只能重启终端。
//
// 内核启停按钮卡死正是这条路径：
//
//	actionBtn.SetSelectedFunc(...)      // 回调本身跑在事件循环里
//	  → actionBtn.SetBusy(true)
//	    → requestButtonRedraw()
//	      → app.QueueUpdateDraw(...)    // 等事件循环，而它就是事件循环
//
// 于是 SetBusy(false) 永远不执行、状态卡片也不再刷新；重启终端后内核
// 本来就没启动，看起来就是"状态没有变化"。同类隐患还有 busyIndicator
// 的 Begin/End（同样在按钮回调里同步调用），以及所有"回调里再刷新界面"
// 的地方。
//
// 做法：每个 Application 配一条队列 goroutine。页面只往队列里投递，由队列
// goroutine 串行地调用 app.QueueUpdateDraw。投递方（后台 goroutine 或事件
// 循环本身）都不会被阻塞，顺序也保持。
//
// 无备用屏幕的终端（TERM=xterm 的 1Panel/xterm.js、Linux 控制台等）额外
// 限频：见 uiQueue.minGap。
func appDo(app *tview.Application, f func()) {
	if f == nil {
		return
	}
	if app == nil {
		// 没有 Application（部分测试/精简场景）：直接执行。
		f()
		return
	}
	queueFor(app).push(f)
}

// uiQueue 是绑在单个 Application 上的无界投递队列。
//
// 用无界队列而不是带缓冲 channel：channel 满时投递方会阻塞——测试里
// Application 没有 Run，消费 goroutine 会永久停在第一个 QueueUpdateDraw
// 上，稍多一点更新就能把调用方堵死（那正是我们要消灭的阻塞）。
type uiQueue struct {
	mu    sync.Mutex
	items []func()
	ready chan struct{} // 容量 1，用作"有新任务"的信号
	// minGap 是两次绘制之间的最小间隔（0 表示不限频）。
	//
	// 为什么需要它：没有备用屏幕时，tcell 每帧都会发清屏 + 全屏重绘序列，
	// 这些输出落在主屏幕滚动缓冲里而不是覆盖同一个缓冲区。频繁重绘会把
	// 滚动缓冲迅速灌满，1Panel 等 Web 终端随后插入「输出已截断」横幅，
	// 横幅把光标挤偏，下一帧从错误位置继续画——表现为画面突然被打乱。
	//
	// 限频之后：短时间内到来的多次更新合并成一帧，绘制频率从"每次 appDo"
	// 降到"最多每 200ms 一次"。有备用屏幕的终端保持 0，行为完全不变。
	minGap time.Duration
}

// queueFor 返回 app 对应的队列，首次使用时启动消费 goroutine。
//
// 以 Application 实例为 key，而不是全局单例：测试里每个用例都新建
// Application，各自独立的队列互不干扰。
func queueFor(app *tview.Application) *uiQueue {
	if existing, ok := uiQueues.Load(app); ok {
		return existing.(*uiQueue)
	}
	q := &uiQueue{ready: make(chan struct{}, 1)}
	// 只在无备用屏幕的终端上启用限频；正常终端保持原样。
	if !kit.SupportsAltScreen() {
		q.minGap = slowDrawMinGap
	}
	actual, loaded := uiQueues.LoadOrStore(app, q)
	if loaded {
		return actual.(*uiQueue)
	}
	go q.consume(app)
	return q
}

// slowDrawMinGap 是无备用屏幕终端上两次绘制之间的最小间隔。
//
// 取 200ms：一秒最多 5 帧，远低于 1Panel 这类终端的滚动缓冲容量，
// 又足够让转圈动画与状态变化看起来是实时的。
const slowDrawMinGap = 200 * time.Millisecond

var uiQueues sync.Map // *tview.Application -> *uiQueue

// push 入队一次 UI 更新。永不阻塞。
func (q *uiQueue) push(f func()) {
	q.mu.Lock()
	q.items = append(q.items, f)
	q.mu.Unlock()
	// 非阻塞通知：信号槽本身就是 1，重复通知会被吸收。
	select {
	case q.ready <- struct{}{}:
	default:
	}
}

// pop 取出最早的任务。
func (q *uiQueue) pop() (func(), bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) == 0 {
		return nil, false
	}
	f := q.items[0]
	// 及时释放已执行项，避免长时间运行时切片底层数组常驻。
	q.items[0] = nil
	q.items = q.items[1:]
	return f, true
}

// drain 取出并拼接当前队列里的全部任务，返回单个合并后的函数。
//
// 限频后同一帧可能积累了多条更新（例如转圈重绘 + 状态刷新 + 悬停），
// 一次性在同一个 draw 里执行它们，避免为每一条各画一帧。
func (q *uiQueue) drain() (func(), bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) == 0 {
		return nil, false
	}
	items := q.items
	q.items = nil
	if len(items) == 1 {
		return items[0], true
	}
	return func() {
		for _, f := range items {
			f()
		}
	}, true
}

// consume 串行地把任务送进事件循环。
//
// 这里用阻塞的 QueueUpdateDraw 是安全的：调用方是队列自己的 goroutine，
// 不在事件循环里，阻塞等待正好实现"一次只跑一个更新"。
//
// 没有 Run 的 Application（单元测试）会让第一次调用永久停在这里——这与
// 改动前测试里直接调用 QueueUpdateDraw 的表现一致，也顺带保证了测试中的
// 绘制与回调不会并发。
func (q *uiQueue) consume(app *tview.Application) {
	if q.minGap <= 0 {
		for {
			f, ok := q.pop()
			if !ok {
				<-q.ready
				continue
			}
			app.QueueUpdateDraw(f)
		}
	}

	// 限频路径：每次绘制前记录时间，距上次不足 minGap 时等待剩余时间；
	// 期间新到的任务会被 drain 合并进下一次绘制。
	lastDraw := time.Time{}
	for {
		f, ok := q.drain()
		if !ok {
			<-q.ready
			continue
		}
		if !lastDraw.IsZero() {
			if wait := q.minGap - time.Since(lastDraw); wait > 0 {
				time.Sleep(wait)
				// 等待期间可能有新任务入队：取最新的合并进来，
				// 这样一次绘制画出的就是当前最新状态。
				if more, ok := q.drain(); ok {
					prev := f
					f = func() {
						prev()
						more()
					}
				}
			}
		}
		app.QueueUpdateDraw(f)
		lastDraw = time.Now()
	}
}
