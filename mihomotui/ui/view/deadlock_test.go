package view

import (
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/ui/widget"
)

// startTestApp 启动一个带模拟屏幕的 Application 事件循环，返回停止函数。
//
// go test 里默认屏幕通常不可用（stdout 被重定向），所以必须显式注入
// SimulationScreen，否则 tcell.NewScreen 会直接失败。
func startTestApp(t *testing.T) (*tview.Application, func()) {
	t.Helper()
	app := tview.NewApplication()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatalf("初始化模拟屏幕失败: %v", err)
	}
	screen.SetSize(80, 24)
	app.SetScreen(screen)

	exited := make(chan struct{})
	go func() {
		_ = app.SetRoot(tview.NewBox(), true).Run()
		close(exited)
	}()
	if !waitUntil(3*time.Second, func() bool { return app.GetFocus() != nil }) {
		app.Stop()
		t.Fatal("事件循环没有启动")
	}
	stop := func() {
		app.Stop()
		select {
		case <-exited:
		case <-time.After(3 * time.Second):
			t.Fatal("事件循环没有退出")
		}
	}
	return app, stop
}

// 回归：点击内核启停按钮后界面完全卡死，只有重启终端才恢复。
//
// 根因是 tview 的 QueueUpdateDraw **阻塞**：它从事件循环内部调用时会等
// 事件循环执行自己，永远返回不了。而按钮的重绘请求早期直接注入
// QueueUpdateDraw，于是按下按钮 → SetBusy(true) → 重绘请求 → 死锁：
// 按钮永远等不到 SetBusy(false)，状态卡片也不再刷新。重启终端后内核本就
// 没起来，看起来就是"状态没有变化"。
func TestBusyInsideEventLoopDoesNotDeadlock(t *testing.T) {
	app, stop := startTestApp(t)
	defer stop()

	// 与 view.Run 注入的重绘入口一致。
	widget.SetRedrawRequest(func() { appDo(app, func() {}) })
	t.Cleanup(func() { widget.SetRedrawRequest(nil) })

	btn := widget.NewButton("start")
	workDone := make(chan struct{}, 1)
	btn.SetSelectedFunc(func() {
		// 这一行就是历史上卡死的位置：它跑在事件循环里。
		btn.SetBusy(true)
		go func() {
			defer btn.SetBusy(false)
			appDo(app, func() { workDone <- struct{}{} })
		}()
	})

	app.SetRoot(tview.NewFlex().AddItem(btn, 0, 1, true), true)
	app.SetFocus(btn)

	activated := make(chan struct{})
	go func() {
		// 模拟一次点击：Activate 在事件循环内执行回调。
		app.QueueUpdate(func() { btn.Activate() })
		close(activated)
	}()
	select {
	case <-activated:
	case <-time.After(3 * time.Second):
		t.Fatal("在事件循环里 SetBusy 永久阻塞（界面卡死的直接原因）")
	}

	select {
	case <-workDone:
	case <-time.After(3 * time.Second):
		t.Fatal("后台完成后队列没有把 UI 更新送回来")
	}
	if !waitUntil(3*time.Second, func() bool { return !btn.GetBusy() }) {
		t.Fatal("任务结束后按钮仍停在忙碌态，点击会被永久拒绝")
	}
}

// appDo 在事件循环内部必须立即返回，且投递的任务最终会被执行。
func TestAppDoFromEventLoopIsNonBlocking(t *testing.T) {
	app, stop := startTestApp(t)
	defer stop()

	ran := make(chan struct{}, 1)
	returned := make(chan struct{})
	go func() {
		app.QueueUpdate(func() {
			appDo(app, func() { ran <- struct{}{} })
			close(returned)
		})
	}()
	select {
	case <-returned:
	case <-time.After(3 * time.Second):
		t.Fatal("appDo 在事件循环内阻塞")
	}
	select {
	case <-ran:
	case <-time.After(3 * time.Second):
		t.Fatal("appDo 投递的任务没有执行")
	}
}

// 顺序必须保持：连续投递不能在事件循环里乱序执行。
func TestAppDoPreservesOrder(t *testing.T) {
	app, stop := startTestApp(t)
	defer stop()

	const n = 30
	got := make(chan int, n)
	for i := 0; i < n; i++ {
		i := i
		appDo(app, func() { got <- i })
	}
	for want := 0; want < n; want++ {
		select {
		case v := <-got:
			if v != want {
				t.Fatalf("执行顺序被打乱：期望 %d，实际 %d", want, v)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("第 %d 个任务没有被执行", want)
		}
	}
}

// app 为 nil 时退化为同步执行（页面在部分测试里拿不到 Application）。
func TestAppDoNilAppRunsInline(t *testing.T) {
	ran := false
	appDo(nil, func() { ran = true })
	if !ran {
		t.Fatal("app 为 nil 时应同步执行")
	}
}
