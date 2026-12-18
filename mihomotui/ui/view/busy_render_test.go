package view

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/ui/kit"
)

// 端到端：SUBSCRIBE 页那种"状态栏左侧计数 + 右侧转圈"的布局，
// 在模拟屏幕上必须真的画出会变的转圈字形，而不仅仅是状态位翻转。
//
// 这条测试覆盖的是渲染链路：Spinner.Draw → 全局帧号 → screen 内容。
// 组件单测已经验证 Start/Stop 的引用计数，这里补"看得见"的部分。
func TestBusyIndicatorRendersSpinnerOnScreen(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()

	b := testBusyIndicator()
	status := tview.NewTextView().SetText(" 1-3 / 10 ")
	bar := b.Attach(tview.NewFlex().AddItem(status, 0, 1, false))
	bar.SetRect(0, 0, 60, 1)

	b.Begin("正在刷新订阅 demo")
	defer b.End()

	first := renderBusyBar(t, bar)
	if !strings.ContainsAny(first, "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏") {
		t.Fatalf("忙碌时状态栏没有转圈字形: %q", first)
	}
	if !strings.Contains(first, "1-3") {
		t.Fatalf("忙碌提示把左侧计数挤掉了: %q", first)
	}

	// 等帧推进后必须换成另一个字形（证明是动画，不是静态字符）。
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if next := renderBusyBar(t, bar); next != first {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("等待 2 秒后状态栏画面完全没变，动画没渲染出来")
}

// 结束忙碌后转圈必须从画面上消失（否则会留下一个静止的小圆点）。
func TestBusyIndicatorClearsAfterEnd(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()

	b := testBusyIndicator()
	bar := b.Attach(tview.NewFlex())
	bar.SetRect(0, 0, 40, 1)

	b.Begin("正在导入订阅")
	if !strings.ContainsAny(renderBusyBar(t, bar), "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏") {
		t.Fatal("忙碌时应有转圈")
	}

	b.End()
	// 最短可见时长内仍会亮着（避免一闪而过），之后必须消失。
	if !waitUntil(2*time.Second, func() bool {
		return !strings.ContainsAny(renderBusyBar(t, bar), "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
	}) {
		t.Fatalf("结束后仍残留转圈: %q", renderBusyBar(t, bar))
	}
}

// 极快完成的操作也必须真的出现在屏幕上——否则用户点下去仍然"没任何反应"。
func TestBusyIndicatorShortOperationStaysVisible(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()

	b := testBusyIndicator()
	bar := b.Attach(tview.NewFlex())
	bar.SetRect(0, 0, 40, 1)

	b.Begin("正在保存")
	b.End() // 立刻结束，模拟本地快速操作

	// End 之后仍应处于可见状态。
	if !strings.ContainsAny(renderBusyBar(t, bar), "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏") {
		t.Fatalf("短操作的忙碌提示没有出现在屏幕上: %q", renderBusyBar(t, bar))
	}
}

// renderBusyBar 把布局画到模拟屏幕并返回去空白后的单行文本。
func renderBusyBar(t *testing.T, bar tview.Primitive) string {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(60, 1)

	uiTestMu.Lock()
	bar.Draw(screen)
	uiTestMu.Unlock()
	screen.Show()
	cells, w, h := screen.GetContents()
	var sb strings.Builder
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			cell := cells[y*w+x]
			if len(cell.Runes) == 0 {
				sb.WriteRune(' ')
				continue
			}
			sb.WriteString(string(cell.Runes))
		}
	}
	return strings.TrimSpace(sb.String())
}
