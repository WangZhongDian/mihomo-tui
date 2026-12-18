package view

import (
	"fmt"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
)

// 低色深（8 色）下的全站可见性扫描。
//
// 起因：1Panel / xterm.js 等 Web 终端常以 TERM=xterm 启动，tcell 据此只拿到
// 8 个颜色槽位。真彩色调色板里 #161a23（背景）与 #2d3646（边框）会双双降级
// 成 black，所有卡片轮廓消失。颜色修好之后，还需要确认**所有页面**都没有
// 其它依赖真彩色的视觉表达（选中高亮、状态点、进度条、滚动条、趋势图…）。
//
// 判定标准只有一条，但足以覆盖绝大多数"看不见"的事故：
// **画出来的字符，前景色不能等于它所在那一格的背景色。**

// lowPalette 构造 n 色终端里 tcell 实际会用的调色板。
func lowPalette(n int) []tcell.Color {
	pal := make([]tcell.Color, n)
	for i := 0; i < n; i++ {
		pal[i] = tcell.Color(i) | tcell.ColorValid
	}
	return pal
}

// degrade 模拟 tcell 在低色深终端上的颜色降级。
func degrade(c tcell.Color, pal []tcell.Color) tcell.Color {
	if !c.Valid() {
		return c
	}
	return tcell.FindColor(c, pal)
}

// countVisible 统计画出来的非空白字符数，用于识别"页面几乎没渲染内容"的空转。
func countVisible(screen tcell.SimulationScreen) int {
	cells, _, _ := screen.GetContents()
	n := 0
	for _, cell := range cells {
		if len(cell.Runes) > 0 && cell.Runes[0] != ' ' {
			n++
		}
	}
	return n
}

// minPageCells 一个页面至少要画出这么多字符，才算"测到了东西"。
//
// 代理页与日志页在无数据（没有 mihomo 内核 / 没有日志）时只画出边框和
// 工具条，约 14 个字符。若不加这条，它们会用"没内容可渲染"的方式通过
// 可见性检查——那是假通过。这两个页面改由组件级扫描覆盖（见
// widget_lowcolor_test.go）。
const minPageCells = 100

// invisibleCells 统计"前景与背景同色"的可见字符，并按字符去重返回样例。
//
// 空白字符跳过：它们本来就该与背景同色。
func invisibleCells(screen tcell.SimulationScreen, pal []tcell.Color) (count int, samples []string) {
	cells, w, h := screen.GetContents()
	seen := map[string]bool{}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			cell := cells[y*w+x]
			if len(cell.Runes) == 0 {
				continue
			}
			ch := cell.Runes[0]
			if ch == ' ' || ch == '\t' {
				continue
			}
			fg, bg, _ := cell.Style.Decompose()
			// 彩色块符号（趋势图的 ▁▂▃、进度条的 ━─）本来就靠前景色成形，
			// 前景==背景时它确实不可见，同样要算进来。
			if degrade(fg, pal) != degrade(bg, pal) {
				continue
			}
			count++
			if !seen[string(ch)] && len(samples) < 6 {
				seen[string(ch)] = true
				samples = append(samples, fmt.Sprintf("%q@(%d,%d)", ch, x, y))
			}
		}
	}
	return count, samples
}

// renderPage 把页面画到模拟屏幕上并返回屏幕。
func renderPage(t *testing.T, page tview.Primitive, w, h int) tcell.SimulationScreen {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatalf("初始化模拟屏幕失败: %v", err)
	}
	t.Cleanup(screen.Fini)
	screen.SetSize(w, h)
	page.SetRect(0, 0, w, h)
	page.Draw(screen)
	screen.Show()
	return screen
}

// pageCase 描述一个待扫描页面。
type pageCase struct {
	name  string
	build func(*tview.Application) tview.Primitive
}

// allPages 覆盖导航栏里的全部页面。
func allPages() []pageCase {
	return []pageCase{
		{"dashboard", func(app *tview.Application) tview.Primitive {
			p, _ := NewDashboard(app)
			return p
		}},
		// proxy 与 logs 在无数据时画不出内容，改为组件级扫描
		// （见 ui/widget/widget_lowcolor_test.go），不放这里假通过。
		{"subscription", NewSubscriptionPage},
		{"subscription-pools", NewSubscriptionPoolPage},
		{"connections", NewConnectionsPage},
		{"rules", NewRulesPage},
		// 规则页的四个 Tab 各自是一棵独立的控件树，页面默认只显示第一个；
		// 自定义规则/内置规则这两页有卡片边框、按钮与标题，单独扫一遍。
		{"rules-custom", func(app *tview.Application) tview.Primitive {
			return newCustomRulesPage(app, tview.NewPages())
		}},
		{"rules-builtin", func(app *tview.Application) tview.Primitive {
			return newBuiltInRulesPage(app, tview.NewPages())
		}},
		{"resources", NewResourcePage},
		{"settings", NewSettingsPage},
	}
}

// 8 色终端下任何页面都不能有"前景==背景"的字符。
func TestAllPagesVisibleAt8Colors(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyThemeForColors(8)
	t.Cleanup(func() { kit.ApplyThemeForColors(1 << 24) })
	// 订阅页的内容来自 GlobalConfig：不 seed 的话空配置下只剩 28 个字符，
	// 会触发 assertNotEmpty（而且测试结果会依赖本机配置文件）。
	seedSubscriptions(t, 3)

	pal := lowPalette(8)
	for _, pc := range allPages() {
		t.Run(pc.name, func(t *testing.T) {
			page := pc.build(tview.NewApplication())
			screen := renderPage(t, page, 120, 40)
			assertNotEmpty(t, pc.name, screen)
			count, samples := invisibleCells(screen, pal)
			if count > 0 {
				t.Errorf("%s 在 8 色下有 %d 个字符不可见（前景==背景），样例: %v",
					pc.name, count, samples)
			}
		})
	}
}

// 16 色终端同样不能有不可见字符。
func TestAllPagesVisibleAt16Colors(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyThemeForColors(16)
	t.Cleanup(func() { kit.ApplyThemeForColors(1 << 24) })
	seedSubscriptions(t, 3)

	pal := lowPalette(16)
	for _, pc := range allPages() {
		t.Run(pc.name, func(t *testing.T) {
			page := pc.build(tview.NewApplication())
			screen := renderPage(t, page, 120, 40)
			assertNotEmpty(t, pc.name, screen)
			count, samples := invisibleCells(screen, pal)
			if count > 0 {
				t.Errorf("%s 在 16 色下有 %d 个字符不可见（前景==背景），样例: %v",
					pc.name, count, samples)
			}
		})
	}
}

// assertNotEmpty 在页面几乎没渲染内容时失败，避免用空页面假通过。
//
// 无数据页面（代理/日志）本来就画不出多少字符，它们不在本文件的扫描范围，
// 由 ui/widget/widget_lowcolor_test.go 的组件级扫描覆盖。
func assertNotEmpty(t *testing.T, name string, screen tcell.SimulationScreen) {
	t.Helper()
	if n := countVisible(screen); n < minPageCells {
		t.Fatalf("%s 只渲染了 %d 个字符（阈值 %d），可见性断言会假通过；"+
			"该页面需要测试数据，或改用组件级扫描", name, n, minPageCells)
	}
}

// 窄终端下也不能丢字：低色深常见的搭配是小窗口（Web 终端默认 80x24）。
func TestAllPagesVisibleAt8ColorsNarrow(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyThemeForColors(8)
	t.Cleanup(func() { kit.ApplyThemeForColors(1 << 24) })
	seedSubscriptions(t, 3)

	pal := lowPalette(8)
	for _, pc := range allPages() {
		t.Run(pc.name, func(t *testing.T) {
			page := pc.build(tview.NewApplication())
			screen := renderPage(t, page, 80, 24)
			assertNotEmpty(t, pc.name, screen)
			count, samples := invisibleCells(screen, pal)
			if count > 0 {
				t.Errorf("%s 在 80x24 / 8 色下有 %d 个字符不可见，样例: %v",
					pc.name, count, samples)
			}
		})
	}
}

var _ = core.ColorMuted
