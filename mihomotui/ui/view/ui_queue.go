package view

import (
	"sync"

	"github.com/rivo/tview"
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
	actual, loaded := uiQueues.LoadOrStore(app, q)
	if loaded {
		return actual.(*uiQueue)
	}
	go q.consume(app)
	return q
}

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

// consume 串行地把任务送进事件循环。
//
// 这里用阻塞的 QueueUpdateDraw 是安全的：调用方是队列自己的 goroutine，
// 不在事件循环里，阻塞等待正好实现"一次只跑一个更新"。
//
// 没有 Run 的 Application（单元测试）会让第一次调用永久停在这里——这与
// 改动前测试里直接调用 QueueUpdateDraw 的表现一致，也顺带保证了测试中的
// 绘制与回调不会并发。
func (q *uiQueue) consume(app *tview.Application) {
	for {
		f, ok := q.pop()
		if !ok {
			<-q.ready
			continue
		}
		app.QueueUpdateDraw(f)
	}
}
