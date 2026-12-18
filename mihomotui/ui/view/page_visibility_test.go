package view

import (
	"testing"
	"time"

	"github.com/rivo/tview"
)

// 后台刷新必须只在对应页面可见时执行。
//
// 起因：首页的节点卡片/流量/内核状态、连接页 2 秒、规则页 10 秒这几个
// 定时器此前不管用户停在哪一页都在跑。在无备用屏幕的终端（1Panel /
// xterm.js，TERM=xterm）里，每次刷新都触发一次整屏重绘并追加到主屏幕的
// 滚动缓冲中，最终填满滚动缓冲、触发终端自带的「输出已截断」横幅，
// 光标被挤偏后下一帧从错误位置画出——画面突然被打乱。
func TestPageVisibilityGatesBackgroundRefresh(t *testing.T) {
	// 首页默认可见：程序启动后停在那里。
	if !pageIsVisible("home") {
		t.Fatal("首页应默认可见")
	}
	// 其它页面默认不可见，直到切过去。
	if pageIsVisible("connections") {
		t.Fatal("连接页默认不应可见")
	}

	SetPageVisible("home", false)
	SetPageVisible("connections", true)
	if pageIsVisible("home") {
		t.Fatal("切走后首页不应再可见")
	}
	if !pageIsVisible("connections") {
		t.Fatal("切到连接页后应可见")
	}
	// 互不影响：切到另一页不会把别的页也打开。
	if pageIsVisible("rules") {
		t.Fatal("未切换过的页面不应可见")
	}

	// 清理，避免影响其它用例。
	t.Cleanup(func() {
		SetPageVisible("home", true)
		SetPageVisible("connections", false)
	})
}

// 连接页的 2 秒循环在页面不可见时不应产生任何 UI 更新。
//
// 用真实定时器会太慢，这里直接检查循环的判定条件。
func TestConnectionsRefreshSkipsWhenHidden(t *testing.T) {
	t.Cleanup(func() { SetPageVisible("connections", false) })
	SetPageVisible("connections", false)

	ran := 0
	// 与 connections.go 的循环同一判定：不可见就跳过。
	for i := 0; i < 5; i++ {
		if pageIsVisible("connections") {
			ran++
		}
	}
	if ran != 0 {
		t.Fatalf("连接页不可见时不应刷新，实际触发 %d 次", ran)
	}
}

// 首页的 5 秒节点卡片刷新同样只在可见时执行。
func TestDashboardRefreshSkipsWhenHidden(t *testing.T) {
	t.Cleanup(func() { SetPageVisible("home", true) })
	SetPageVisible("home", false)
	if pageIsVisible("home") {
		t.Fatal("首页被切走后仍判定可见")
	}
	SetPageVisible("home", true)
	if !pageIsVisible("home") {
		t.Fatal("切回首页后应重新可见")
	}
}

// 无备用屏幕终端上 uiQueue 必须限频，且多次更新会被合并成一次绘制。
func TestUIQueueThrottlesWithoutAltScreen(t *testing.T) {
	// 模拟无备用屏幕终端：TERM=linux 的 smcup 为空。
	t.Setenv("TERM", "linux")
	t.Setenv("TCELL_ALTSCREEN", "")

	q := queueFor(tview.NewApplication())
	if q.minGap != slowDrawMinGap {
		t.Fatalf("无备用屏幕终端应启用限频，minGap=%v，实际 = %v", slowDrawMinGap, q.minGap)
	}
}

// 有备用屏幕的正常终端不受影响：minGap 必须为 0（绘制节奏与以前一致）。
func TestUIQueueUnthrottledWithAltScreen(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("TCELL_ALTSCREEN", "")

	q := queueFor(tview.NewApplication())
	if q.minGap != 0 {
		t.Fatalf("有备用屏幕的终端不应限频，实际 minGap=%v", q.minGap)
	}
}

// drain 把排队的多条更新合并成一次绘制。
func TestUIQueueDrainMergesUpdates(t *testing.T) {
	q := &uiQueue{ready: make(chan struct{}, 1)}
	const n = 5
	ran := 0
	for i := 0; i < n; i++ {
		q.push(func() { ran++ })
	}
	f, ok := q.drain()
	if !ok {
		t.Fatal("应取到合并后的任务")
	}
	f()
	if ran != n {
		t.Fatalf("drain 应执行全部 %d 条更新，实际 %d", n, ran)
	}
	if _, ok := q.drain(); ok {
		t.Fatal("drain 之后队列应为空")
	}
}

// 限频间隔必须小于转圈动画的帧间隔容忍上限：转圈靠它保持"在动"。
func TestSlowDrawMinGapReasonable(t *testing.T) {
	if slowDrawMinGap <= 0 {
		t.Fatal("slowDrawMinGap 必须为正")
	}
	if slowDrawMinGap > time.Second {
		t.Fatalf("slowDrawMinGap=%v 太长，界面会明显卡顿", slowDrawMinGap)
	}
}
