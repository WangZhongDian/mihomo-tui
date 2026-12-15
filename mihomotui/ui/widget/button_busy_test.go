package widget

import (
	"strings"
	"testing"
	"time"

	"github.com/rivo/tview"
)

// 忙碌态必须让按钮拒绝再次触发。
//
// 这是防连点：导入订阅、刷新版本列表这类操作重复触发会真的发两次请求，
// 用户看到的只是"点了没反应"。
func TestButtonBusyRejectsActivation(t *testing.T) {
	useTestTheme(t)

	clicks := 0
	b := NewButton("刷新").SetSelectedFunc(func() { clicks++ })
	b.Activate()
	if clicks != 1 {
		t.Fatalf("正常状态点击应触发回调，实际 %d 次", clicks)
	}

	b.SetBusy(true)
	b.Activate()
	if clicks != 1 {
		t.Fatalf("忙碌状态不应再次触发回调，实际 %d 次", clicks)
	}

	b.SetBusy(false)
	b.Activate()
	if clicks != 2 {
		t.Fatalf("忙碌结束后应恢复可点击，实际 %d 次", clicks)
	}
}

// 忙碌态要在胶囊里画出一个转圈字形。
//
// 字形画在左侧内边距里，因此按钮宽度不变——宽度一变，同一行的其它按钮
// 就会被挤动一格，看起来像界面抖了一下。
func TestButtonBusyDrawsSpinnerWithoutChangingWidth(t *testing.T) {
	useTestTheme(t)

	b := NewButton("刷新")
	plainWidth := b.MinWidth()
	b.SetRect(0, 0, plainWidth, 1)

	plain := strings.Join(drawToStrings(t, plainWidth, 1, []tview.Primitive{b}), "")

	b.SetBusy(true)
	defer b.SetBusy(false)
	if b.GetBusy() != true {
		t.Fatal("SetBusy(true) 后 GetBusy 应为 true")
	}
	if b.MinWidth() != plainWidth {
		t.Fatalf("忙碌态改变了最小宽度: %d → %d", plainWidth, b.MinWidth())
	}

	busy := strings.Join(drawToStrings(t, plainWidth, 1, []tview.Primitive{b}), "")
	if busy == plain {
		t.Fatalf("忙碌态渲染与常态相同，没有转圈: %q", busy)
	}
	if !strings.ContainsAny(busy, "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏") {
		t.Fatalf("忙碌态缺少转圈字形: %q", busy)
	}
	// 文字本身必须还在：转圈只是前缀，不能把按钮标签顶掉。
	//
	// SimulationScreen 会把宽字符拆成"字符 + 空格"，因此不能直接匹配
	// "刷新" 这种中文串；按单字检查更稳。
	for _, runeWanted := range []string{"刷", "新"} {
		if !strings.Contains(busy, runeWanted) {
			t.Fatalf("忙碌态把按钮文字 %q 弄丢了: %q", runeWanted, busy)
		}
	}
}

// SetBusy 幂等；从忙碌切回常态要真的把转圈收掉（否则界面留下静止的圆点）。
func TestButtonBusyIsIdempotentAndClears(t *testing.T) {
	useTestTheme(t)

	b := NewButton("导入")
	b.SetRect(0, 0, b.MinWidth(), 1)

	b.SetBusy(true)
	b.SetBusy(true)
	if !b.GetBusy() {
		t.Fatal("重复 SetBusy(true) 后仍应为忙碌")
	}

	b.SetBusy(false)
	if b.GetBusy() {
		t.Fatal("SetBusy(false) 后应为常态")
	}
	rendered := strings.Join(drawToStrings(t, b.MinWidth(), 1, []tview.Primitive{b}), "")
	if strings.ContainsAny(rendered, "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏") {
		t.Fatalf("停止后仍残留转圈字形: %q", rendered)
	}
}

// BusyFunc 必须保证工作结束后收起忙碌态，即使没有手动调用 SetBusy(false)。
// 漏收是这类反馈组件最典型的 bug：按钮永远转圈、永远点不动。
func TestBusyFuncAlwaysClears(t *testing.T) {
	useTestTheme(t)

	b := NewButton("导入")
	done := make(chan struct{})
	BusyFunc(b, func() { close(done) })
	<-done

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !b.GetBusy() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("BusyFunc 执行完后按钮仍在忙碌态")
}

// 忙碌期间再次调用 BusyFunc 不应重复执行工作。
func TestBusyFuncSkipsWhenAlreadyBusy(t *testing.T) {
	useTestTheme(t)

	b := NewButton("刷新")
	runs := 0
	finished := make(chan struct{}, 4)
	work := func() {
		runs++
		finished <- struct{}{}
	}

	BusyFunc(b, work)
	<-finished
	BusyFunc(b, work) // 上一轮已结束，这次应执行
	<-finished
	if runs != 2 {
		t.Fatalf("顺序调用应执行两次，实际 %d", runs)
	}

	// 手动置忙碌后，BusyFunc 会被挡掉。
	b.SetBusy(true)
	BusyFunc(b, work)
	if runs != 2 {
		t.Fatalf("忙碌状态下的 BusyFunc 不应执行，实际 %d 次", runs)
	}
	b.SetBusy(false)
}
