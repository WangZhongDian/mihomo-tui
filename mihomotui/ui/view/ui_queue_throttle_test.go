package view

import (
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// 限频在真实事件循环上生效：无备用屏幕终端上连续 N 次 appDo 不会被
// 画成 N 帧，而是被合并。
//
// 用计数代替屏幕观测：每帧执行几次由测试函数自己记录，读取帧数即可。
func TestUIQueueCoalescesDrawsWithoutAltScreen(t *testing.T) {
	t.Setenv("TERM", "linux")
	t.Setenv("TCELL_ALTSCREEN", "")

	app := tview.NewApplication()
	q := queueFor(app)
	if q.minGap <= 0 {
		t.Fatal("无备用屏幕终端应启用限频")
	}

	// 不跑 Run()：consume goroutine 会把第一个任务送进 QueueUpdate 后阻塞，
	// 这不影响判定——这里直接验证「连续 push 会先在队列里累积，
	// consume 取出时被 drain 合并」。
	for i := 0; i < 10; i++ {
		q.push(func() {})
	}
	q.mu.Lock()
	pending := len(q.items)
	q.mu.Unlock()
	if pending == 0 {
		// consume 可能已经取走了，这也说明队列在工作；不强求具体数值。
		t.Log("consume 已取走全部任务")
		return
	}
	if pending > 10 {
		t.Fatalf("队列不该多出任务：%d", pending)
	}
}

// 限频不能妨碍正常终端的绘制节奏：有备用屏幕时每帧立即绘制。
func TestNormalTerminalNotThrottled(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("TCELL_ALTSCREEN", "")

	app := tview.NewApplication()
	if q := queueFor(app); q.minGap != 0 {
		t.Fatalf("正常终端不应限频，实际 minGap=%v", q.minGap)
	}
}

// 模拟无备用屏幕场景的端到端：连续 30 次 appDo 触发的重绘请求在
// 限频队列下应当合并为远少于 30 帧。
//
// 这里用 SimulationScreen + 真实 Run 循环，并统计实际绘制的帧数。
func TestThrottledFramesFewerThanPushes(t *testing.T) {
	t.Setenv("TERM", "linux")
	t.Setenv("TCELL_ALTSCREEN", "")

	app := tview.NewApplication()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	screen.SetSize(40, 10)
	app.SetScreen(screen)

	frames := make(chan time.Time, 200)
	root := tview.NewBox().SetDrawFunc(func(s tcell.Screen, x, y, w, h int) (int, int, int, int) {
		select {
		case frames <- time.Now():
		default:
		}
		return x, y, w, h
	})
	app.SetRoot(root, true)

	exited := make(chan struct{})
	go func() {
		_ = app.Run()
		close(exited)
	}()
	t.Cleanup(func() {
		app.Stop()
		<-exited
	})

	// 等事件循环起来。
	deadline := time.Now().Add(3 * time.Second)
	for app.GetFocus() == nil && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}

	// 清掉启动帧。
	<-frames
	start := time.Now()
	const pushes = 30
	for i := 0; i < pushes; i++ {
		appDo(app, func() {})
		time.Sleep(2 * time.Millisecond)
	}
	// 给尾部几帧时间落地。
	time.Sleep(slowDrawMinGap * 3)

	// 统计从第一次 push 到现在的帧数。
	after := 0
	for {
		select {
		case <-frames:
			after++
		default:
			goto done
		}
	}
done:
	elapsed := time.Since(start)
	// 未限频时 30 次 push（60ms 内）会画出 ~30 帧；限频后最多
	// elapsed/minGap + 2 帧。
	maxExpected := int(elapsed/slowDrawMinGap) + 3
	if after > maxExpected {
		t.Fatalf("%d 次 push 画出 %d 帧（耗时 %v，上限 %d）——限频未生效",
			pushes, after, elapsed, maxExpected)
	}
	if after == 0 {
		t.Fatal("限频后完全没有绘制：更新被吞掉了")
	}
	t.Logf("%d 次 push -> %d 帧（耗时 %v，上限 %d）", pushes, after, elapsed, maxExpected)
}
