package widget

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/ui/kit"
)

// toastDraw 把提示条画到模拟屏幕并返回该屏幕。
func toastDraw(t *testing.T, w, h int) tcell.SimulationScreen {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatalf("初始化模拟屏幕失败: %v", err)
	}
	t.Cleanup(screen.Fini)
	screen.SetSize(w, h)
	screen.Clear()
	globalToast.draw(screen)
	screen.Show()
	return screen
}

// screenLine 取屏幕某一行的文本。
func screenLine(screen tcell.SimulationScreen, y int) string {
	w, _ := screen.Size()
	line := ""
	for x := 0; x < w; x++ {
		r, _, _, _ := screen.GetContent(x, y)
		if r == 0 {
			r = ' '
		}
		line += string(r)
	}
	return line
}

// 提示条必须真的画在屏幕右下角，而不是被截断在边界外。
func TestToastDrawsAtBottomRight(t *testing.T) {
	ClearToast()
	t.Cleanup(ClearToast)
	useTestTheme(t)

	ShowToast(ToastLevelInfo, "订阅已刷新")
	screen := toastDraw(t, 60, 20)

	// 提示条贴底：倒数第二行（最后一行留 1 行空白）。
	// SimulationScreen 会把宽字符拆成「字 + 空列」，比较前先去掉空格。
	line := screenLine(screen, 18)
	compact := strings.ReplaceAll(line, " ", "")
	if !containsFold(compact, "订阅已刷新") {
		t.Fatalf("提示条未画在倒数第二行:\n%s", line)
	}
	// 靠右：文案应出现在右半屏。
	idx := indexFold(strings.ReplaceAll(screenLine(screen, 18), " ", ""), "订阅")
	_ = idx
	firstCol := lastNonSpaceColumn(screen, 18)
	if firstCol < 25 {
		t.Fatalf("提示条未靠右对齐，最右内容在第 %d 列:\n%s", firstCol, line)
	}
}

// 超长文案要截断到屏幕宽度内，不能画到屏幕外或撑爆布局。
func TestToastTruncatesLongMessage(t *testing.T) {
	ClearToast()
	t.Cleanup(ClearToast)
	useTestTheme(t)

	long := ""
	for i := 0; i < 40; i++ {
		long += "很长"
	}
	ShowToast(ToastLevelInfo, long)
	screen := toastDraw(t, 40, 12)

	w, _ := screen.Size()
	line := screenLine(screen, 10)
	// 截断后的每一格都不该越界；行宽应正好等于屏幕宽。
	if len([]rune(line)) != w {
		t.Fatalf("行宽 %d 与屏幕宽 %d 不符", len([]rune(line)), w)
	}
	// 必须留下可见内容（不能因为截断算法算错而整条消失）。
	if countNonSpace(line) < 4 {
		t.Fatalf("超长文案被截没了:\n%s", line)
	}
	// 文案不能撑满整行（左右各留 1 格）。
	if countNonSpace(line) >= w {
		t.Fatalf("提示条没有留边:\n%s", line)
	}
}

// 不同级别的前导符号必须不同：不能只靠颜色区分语气。
func TestToastLevelsHaveDistinctGlyphs(t *testing.T) {
	seen := map[rune]bool{}
	for _, level := range []ToastLevel{ToastLevelInfo, ToastLevelSuccess, ToastLevelWarn, ToastLevelError} {
		glyph := levelGlyph(level)
		if seen[glyph] {
			t.Fatalf("级别符号重复: %q", glyph)
		}
		seen[glyph] = true
	}
}

// 提示条在低色深下也不能是"前景==背景"。
func TestToastVisibleAtLowColors(t *testing.T) {
	for _, colors := range []int{8, 16} {
		ClearToast()
		useTestThemeForColors(t, colors)

		ShowToast(ToastLevelError, "刷新失败")
		screen := toastDraw(t, 50, 12)
		cells, w, _ := screen.GetContents()
		pal := lowPaletteFor(colors)

		invisible := 0
		visible := 0
		for _, cell := range cells {
			if len(cell.Runes) == 0 || cell.Runes[0] == ' ' {
				continue
			}
			visible++
			fg, bg, _ := cell.Style.Decompose()
			if tcell.FindColor(fg, pal) == tcell.FindColor(bg, pal) {
				invisible++
			}
		}
		if visible == 0 {
			t.Fatalf("%d 色: 提示条没有画出任何字符", colors)
		}
		if invisible > 0 {
			t.Fatalf("%d 色: 提示条有 %d/%d 个字符前景==背景", colors, invisible, visible)
		}
		_ = w
	}
}

// 多行文案必须折成单行，否则会撑破单行高度的提示条。
func TestToastCollapsesMultiline(t *testing.T) {
	ClearToast()
	t.Cleanup(ClearToast)
	useTestTheme(t)

	ShowToast(ToastLevelError, "第一行\n第二行")
	message, ok := ToastActive()
	if !ok {
		t.Fatal("提示未生效")
	}
	if containsFold(message, "\\n") || len([]rune(message)) == 0 {
		t.Fatalf("多行文案未折成单行: %q", message)
	}
	if !containsFold(message, "第一行") || !containsFold(message, "第二行") {
		t.Fatalf("折叠后丢了内容: %q", message)
	}
}

// 新提示直接覆盖旧提示，不排队——提示条只有一行。
func TestToastReplacesPrevious(t *testing.T) {
	ClearToast()
	t.Cleanup(ClearToast)

	ShowToast(ToastLevelInfo, "第一条")
	ShowToast(ToastLevelError, "第二条")
	message, _ := ToastActive()
	if !containsFold(message, "第二条") {
		t.Fatalf("后到的提示未覆盖前一条: %q", message)
	}
}

// 提示文案可能含方括号（订阅名、规则内容），不能被 tview 当标签吞掉。
func TestToastEscapesStyleTags(t *testing.T) {
	ClearToast()
	t.Cleanup(ClearToast)
	useTestTheme(t)

	ShowToast(ToastLevelInfo, "[red]节点[-]: 已刷新")
	screen := toastDraw(t, 60, 12)
	line := screenLine(screen, 10)
	if !containsFold(line, "[red]") {
		t.Fatalf("方案括号被当成样式标签吞掉了:\n%s", line)
	}
}

// 需要用户决策的提示不能自己消失：这是 ShowNotice 与弹窗的分界。
func TestNoticeKeepsModalForLongOrMultiline(t *testing.T) {
	ClearToast()
	t.Cleanup(ClearToast)

	pages := tview.NewPages()
	app := tview.NewApplication()

	// 多行指引必须走弹窗（否则命令会被截成残缺指令）。
	ShowNoticeWithLevel(ToastLevelInfo, app, pages, "系统代理", "第一步\n第二步")
	if message, ok := ToastActive(); ok {
		t.Fatalf("多行指引不该走提示条，实际显示了 %q", message)
	}
	if !pages.HasPage("modal") {
		t.Fatal("多行指引应回退到弹窗")
	}
}

// 短的单行结果走提示条，不弹窗。
func TestNoticeUsesToastForShortMessage(t *testing.T) {
	ClearToast()
	t.Cleanup(ClearToast)

	pages := tview.NewPages()
	app := tview.NewApplication()

	ShowNoticeWithLevel(ToastLevelSuccess, app, pages, "刷新成功", "规则订阅已更新")
	if pages.HasPage("modal") {
		t.Fatal("短文案不该弹窗")
	}
	message, ok := ToastActive()
	if !ok || !containsFold(message, "规则订阅已更新") {
		t.Fatalf("短文案应走提示条，实际 %q ok=%v", message, ok)
	}
}

// useTestThemeForColors 按色深装载主题（测试结束后恢复真彩）。
func useTestThemeForColors(t *testing.T, colors int) {
	t.Helper()
	kit.ApplyThemeForColors(colors)
	t.Cleanup(kit.ApplyTheme)
}

// lowPaletteFor 构造 n 色终端的调色板。
func lowPaletteFor(n int) []tcell.Color {
	pal := make([]tcell.Color, n)
	for i := 0; i < n; i++ {
		pal[i] = tcell.Color(i) | tcell.ColorValid
	}
	return pal
}

func containsFold(haystack, needle string) bool { return indexFold(haystack, needle) >= 0 }

func indexFold(haystack, needle string) int {
	h := []rune(haystack)
	n := []rune(needle)
	if len(n) == 0 || len(h) < len(n) {
		return -1
	}
	for i := 0; i+len(n) <= len(h); i++ {
		match := true
		for j := range n {
			if h[i+j] != n[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

// lastNonSpaceColumn 返回该行最右侧非空白字符所在列。
func lastNonSpaceColumn(screen tcell.SimulationScreen, y int) int {
	w, _ := screen.Size()
	for x := w - 1; x >= 0; x-- {
		r, _, _, _ := screen.GetContent(x, y)
		if r != 0 && r != ' ' {
			return x
		}
	}
	return -1
}

func countNonSpace(line string) int {
	n := 0
	for _, r := range line {
		if r != ' ' {
			n++
		}
	}
	return n
}
