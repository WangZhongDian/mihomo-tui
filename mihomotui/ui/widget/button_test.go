package widget

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/ui/kit"
)

// drawToStrings 把 primitive 画到模拟屏幕上，返回去除尾随空白的逐行文本。
func drawToStrings(t *testing.T, width, height int, prims []tview.Primitive) []string {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(width, height)
	for _, p := range prims {
		p.Draw(screen)
	}
	screen.Show()
	cells, w, h := screen.GetContents()
	rows := make([]string, 0, h)
	for y := 0; y < h; y++ {
		var sb strings.Builder
		for x := 0; x < w; x++ {
			cell := cells[y*w+x]
			if len(cell.Runes) == 0 {
				sb.WriteRune(' ')
				continue
			}
			sb.WriteString(string(cell.Runes))
		}
		rows = append(rows, strings.TrimRight(sb.String(), " "))
	}
	return rows
}

// bgOf 返回某格背景色，用来验证"胶囊占了多少列"。
func bgOf(screen tcell.Screen, x, y int) tcell.Color {
	_, _, style, _ := screen.GetContent(x, y)
	_, bg, _ := style.Decompose()
	return bg
}

// 胶囊宽度必须由文字决定，而不是铺满整个矩形。
//
// 这是自定义按钮区别于 tview.Button 的核心：tview 的按钮总是填满给定矩形，
// 在 Flex 里按比例分配宽度时会变成一整条长色块。
func TestButtonChipShrinksToLabel(t *testing.T) {
	useTestTheme(t)
	b := NewButton("刷新")
	b.SetRect(0, 0, 30, 1)

	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(30, 1)
	b.Draw(screen)
	screen.Show()

	// 期望宽度 = 文字 4 + 左右各 2 = 8，居中于 30 列，即 x=11..18。
	if got := bgOf(screen, 11, 0); got != kit.ColorSurfaceAlt {
		t.Fatalf("胶囊应从第 11 列开始，背景色=%v", got)
	}
	if got := bgOf(screen, 19, 0); got == kit.ColorSurfaceAlt {
		t.Fatalf("胶囊不应延伸到第 19 列（宽度应收缩）")
	}
	if got := bgOf(screen, 0, 0); got == kit.ColorSurfaceAlt {
		t.Fatalf("左侧留白不应有胶囊底色")
	}
}

// 单字按钮的内边距要更窄，否则在紧凑布局里会挤掉相邻信息。
func TestButtonNarrowPaddingForShortLabels(t *testing.T) {
	useTestTheme(t)
	if got, want := NewButton("测").MinWidth(), 4; got != want {
		t.Fatalf("单字按钮最小宽度 = %d，期望 %d", got, want)
	}
	if got, want := NewButton("刷新").MinWidth(), 8; got != want {
		t.Fatalf("两字按钮最小宽度 = %d，期望 %d", got, want)
	}
}

// 标签首尾空白必须被裁掉：内边距由组件负责，调用方拼空格会破坏居中。
func TestButtonTrimsLabelPadding(t *testing.T) {
	b := NewButton("  刷新  ")
	if got := b.GetLabel(); got != "刷新" {
		t.Fatalf("标签未裁掉首尾空白: %q", got)
	}
	if got, want := b.MinWidth(), NewButton("刷新").MinWidth(); got != want {
		t.Fatalf("带空白的标签改变了最小宽度: %d != %d", got, want)
	}
}

// 焦点态用强调色填充，禁用态退化为弱化色——两者必须可区分，
// 否则用户看不出键盘停在哪个按钮上。
func TestButtonFocusAndDisabledAreDistinct(t *testing.T) {
	useTestTheme(t)

	normal := NewButton("刷新")
	normal.SetRect(0, 0, 12, 1)
	focused := NewButton("刷新")
	focused.SetRect(0, 1, 12, 1)
	focused.Focus(nil)
	disabled := NewButton("刷新")
	disabled.SetRect(0, 2, 12, 1)
	disabled.SetDisabled(true)

	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(12, 3)
	for _, p := range []tview.Primitive{normal, focused, disabled} {
		p.Draw(screen)
	}
	screen.Show()

	normalBG := bgOf(screen, 2, 0)
	focusedBG := bgOf(screen, 2, 1)
	disabledBG := bgOf(screen, 2, 2)
	if normalBG == focusedBG {
		t.Fatal("焦点态与常态背景色相同，看不出焦点")
	}
	if disabledBG == focusedBG {
		t.Fatal("禁用态与焦点态背景色相同")
	}
}

// 空间不够时文字必须被截断而不是溢出到相邻控件。
func TestButtonTruncatesWhenTooNarrow(t *testing.T) {
	useTestTheme(t)
	b := NewButton("更新最新内核版本")
	b.SetRect(0, 0, 8, 1)
	rows := drawToStrings(t, 20, 1, []tview.Primitive{b})
	if !strings.Contains(rows[0], "…") {
		t.Fatalf("长文案应被截断为省略号: %q", rows[0])
	}
}

// 按钮文字按字面量绘制：含 `[...]` 的标签不能被当成 tview 样式标签吞掉。
func TestButtonKeepsBracketLabel(t *testing.T) {
	useTestTheme(t)
	b := NewButton("[List]")
	b.SetRect(0, 0, 20, 1)
	rows := drawToStrings(t, 20, 1, []tview.Primitive{b})
	if !strings.Contains(rows[0], "[List]") {
		t.Fatalf("方括号文案被吞掉: %q", rows[0])
	}
}

// 点击触发回调，回车同样触发，禁用后两者都不触发。
func TestButtonActivation(t *testing.T) {
	clicks := 0
	b := NewButton("刷新")
	b.SetRect(0, 0, 12, 1)
	b.SetSelectedFunc(func() { clicks++ })

	b.MouseHandler()(tview.MouseLeftDown, tcell.NewEventMouse(2, 0, tcell.ButtonPrimary, 0), func(tview.Primitive) {})
	b.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(2, 0, tcell.ButtonPrimary, 0), func(tview.Primitive) {})
	if clicks != 1 {
		t.Fatalf("点击应触发一次回调，实际 %d", clicks)
	}

	b.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), func(tview.Primitive) {})
	if clicks != 2 {
		t.Fatalf("回车应触发回调，实际 %d", clicks)
	}

	b.SetDisabled(true)
	b.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), func(tview.Primitive) {})
	b.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(2, 0, tcell.ButtonPrimary, 0), func(tview.Primitive) {})
	if clicks != 2 {
		t.Fatalf("禁用后不应再触发，实际 %d", clicks)
	}
}

// 在按钮外松手必须清掉按下状态，否则按下配色会永久残留。
func TestButtonReleaseOutsideClearsPressed(t *testing.T) {
	b := NewButton("刷新")
	b.SetRect(0, 0, 12, 1)
	b.MouseHandler()(tview.MouseLeftDown, tcell.NewEventMouse(2, 0, tcell.ButtonPrimary, 0), func(tview.Primitive) {})
	if !b.pressed {
		t.Fatal("按下后应进入 pressed 状态")
	}
	// 指针移出矩形后松手。
	b.MouseHandler()(tview.MouseLeftUp, tcell.NewEventMouse(50, 50, tcell.ButtonNone, 0), func(tview.Primitive) {})
	if b.pressed {
		t.Fatal("在按钮外松手后 pressed 应被清除，否则按下配色残留")
	}
}

// 悬停态在指针离开后必须被清除。
func TestButtonHoverClearedOnLeave(t *testing.T) {
	b := NewButton("刷新")
	b.SetRect(0, 0, 12, 1)

	b.captureHover(tview.MouseMove, tcell.NewEventMouse(2, 0, tcell.ButtonNone, 0))
	if !b.isHovered() {
		t.Fatal("指针进入后应进入悬停态")
	}
	b.captureHover(tview.MouseMove, tcell.NewEventMouse(50, 50, tcell.ButtonNone, 0))
	if b.isHovered() {
		t.Fatal("指针离开后悬停态应被清除")
	}
}

// TabBar 只有一个 tab 处于选中态；点击后会切换选中项。
func TestTabBarSelectsOne(t *testing.T) {
	useTestTheme(t)
	bar := NewTabBar()
	var picked []int
	bar.Add("一", func() { picked = append(picked, 0) })
	bar.Add("二", func() { picked = append(picked, 1) })
	bar.Add("三", func() { picked = append(picked, 2) })
	bar.SetActive(1)

	count := 0
	for i := 0; i < 3; i++ {
		if bar.buttons[i].GetSelected() {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("应恰好有一个 tab 选中，实际 %d", count)
	}
	if !bar.buttons[1].GetSelected() {
		t.Fatal("SetActive(1) 后第二个 tab 应为选中")
	}

	bar.buttons[2].Activate()
	if bar.GetActive() != 2 {
		t.Fatalf("点击后应切到第 3 个 tab，实际 %d", bar.GetActive())
	}
	if len(picked) != 1 || picked[0] != 2 {
		t.Fatalf("回调参数错误: %v", picked)
	}
}

// TabBar.SetActive 越界时必须忽略而不是 panic。
func TestTabBarIgnoresOutOfRange(t *testing.T) {
	bar := NewTabBar()
	bar.Add("一", nil)
	bar.SetActive(5)
	if bar.GetActive() != 0 {
		t.Fatalf("越界下标不应改变选中项，实际 %d", bar.GetActive())
	}
	bar.SetLabel(-1, "x") // 不应 panic
	bar.SetTabDisabled(9, true)
}
