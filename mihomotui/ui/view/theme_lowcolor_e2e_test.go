package view

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/ui/kit"
)

// 端到端：8 色终端（1Panel / xterm.js 这类 Web 终端）上，真实页面的
// 框线前景必须与背景可区分。
//
// 这是用户报告外观异常的直接断言：修复前，真彩色调色板里的
// #2d3646（边框）与 #161a23（背景）都被 tcell 压进 black 槽位，
// 于是 662 个边框字符一个都看不见——整页只剩文字散落在黑底上。
func TestDashboardBorderVisibleAt8Colors(t *testing.T) {
	useTestLanguage(t, "zh-CN")

	// 模拟真实启动流程：先按 8 色档位装上调色板，再构建页面。
	kit.ApplyThemeForColors(8)
	t.Cleanup(func() { kit.ApplyThemeForColors(1 << 24) })

	page, _ := NewDashboard(tview.NewApplication())
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatalf("初始化模拟屏幕失败: %v", err)
	}
	defer screen.Fini()
	screen.SetSize(120, 40)
	page.SetRect(0, 0, 120, 40)
	page.Draw(screen)
	screen.Show()

	cells, w, h := screen.GetContents()
	// 8 色终端里 tcell 实际会比对的调色板。
	pal := make([]tcell.Color, 8)
	for i := range pal {
		pal[i] = tcell.Color(i) | tcell.ColorValid
	}
	degrade := func(c tcell.Color) tcell.Color {
		if !c.Valid() {
			return c
		}
		return tcell.FindColor(c, pal)
	}
	bg := degrade(kit.ColorSurface)

	isBorder := func(r []rune) bool {
		if len(r) == 0 {
			return false
		}
		switch r[0] {
		case tview.BoxDrawingsLightHorizontal, tview.BoxDrawingsLightVertical,
			tview.BoxDrawingsLightArcDownAndRight, tview.BoxDrawingsLightArcDownAndLeft,
			tview.BoxDrawingsLightArcUpAndRight, tview.BoxDrawingsLightArcUpAndLeft:
			return true
		}
		return false
	}

	seen, readable := 0, 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			cell := cells[y*w+x]
			if !isBorder(cell.Runes) {
				continue
			}
			seen++
			fg, _, _ := cell.Style.Decompose()
			if degrade(fg) != bg {
				readable++
			}
		}
	}
	if seen == 0 {
		t.Fatal("页面上没有渲染出任何边框字符，布局本身有问题")
	}
	if readable == 0 {
		t.Fatalf("8 色下 %d 个框线全部与背景同色 —— 边框整体隐形（用户看到的\"外观异常\"）", seen)
	}
	// 允许少量框线落在有色底上（例如卡片标题处），但绝大多数必须可见。
	if readable*10 < seen*9 {
		t.Fatalf("8 色下框线可见率过低: %d/%d", readable, seen)
	}
}
