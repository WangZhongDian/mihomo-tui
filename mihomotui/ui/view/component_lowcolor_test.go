package view

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
)

// 代理页与日志页在无数据时只画出边框和工具条（约 14 个字符），
// 页面级扫描（allpages_lowcolor_test.go）把它们排除了，避免空转假通过。
// 这里改用组件级扫描覆盖它们的核心内容。

// 代理卡片三种状态在 8/16 色下都必须可见。
func TestProxyCardStatesVisibleAtLowColors(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyThemeForColors(8)
	t.Cleanup(func() { kit.ApplyThemeForColors(1 << 24) })

	node := core.ProxyNode{Name: "香港 01", Type: "Shadowsocks", Delay: 88}
	states := []struct {
		name string
		st   proxyCardState
	}{
		{"plain", proxyCardState{}},
		{"selected", proxyCardState{Selected: true}},
		{"focused", proxyCardState{Focused: true}},
		{"hovered", proxyCardState{Hovered: true}},
	}
	for _, colors := range []int{8, 16} {
		kit.ApplyThemeForColors(colors)
		pal := lowPalette(colors)
		for _, sc := range states {
			card := createProxyCard(node, sc.st, 20, func() {}, func() {})
			screen := renderPage(t, card, 32, 4)
			if n := countVisible(screen); n < 10 {
				t.Fatalf("%d 色 / %s: 卡片只渲染了 %d 个字符", colors, sc.name, n)
			}
			bad, samples := invisibleCells(screen, pal)
			if bad > 0 {
				t.Errorf("%d 色 / %s: %d 个字符不可见，样例 %v", colors, sc.name, bad, samples)
			}
		}
	}
}

// 日志行（DEBUG/INFO/WARNING/ERROR 四级）在 8/16 色下都必须可见。
func TestLogLinesVisibleAtLowColors(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyThemeForColors(8)
	t.Cleanup(func() { kit.ApplyThemeForColors(1 << 24) })

	levels := []string{"DEBUG", "INFO", "WARNING", "ERROR"}
	for _, colors := range []int{8, 16} {
		kit.ApplyThemeForColors(colors)
		pal := lowPalette(colors)
		for _, level := range levels {
			line := formatLogLine(LogEntry{Time: "12:00:00", Level: level, Msg: "connection established"})
			tv := tview.NewTextView().SetDynamicColors(true).SetText(line)
			screen := renderPage(t, tv, 60, 1)
			bad, samples := invisibleCells(screen, pal)
			if bad > 0 {
				t.Errorf("%d 色 / %s: %d 个字符不可见，样例 %v", colors, level, bad, samples)
			}
		}
	}
}

// 流量卡片的趋势图（▁▂▃▄▅▆▇█）与数值在低色深下必须可见。
//
// 趋势图靠前景色成形，前景==背景时会整段消失。
func TestTrafficTextVisibleAtLowColors(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	t.Cleanup(func() { kit.ApplyThemeForColors(1 << 24) })

	up := []float64{1, 2, 3, 4, 5, 6, 7, 8}
	down := []float64{8, 7, 6, 5, 4, 3, 2, 1}
	for _, colors := range []int{8, 16} {
		kit.ApplyThemeForColors(colors)
		pal := lowPalette(colors)
		text := buildTrafficText(12.5, 34.5, 100.0, up, down)
		tv := tview.NewTextView().SetDynamicColors(true).SetText(text)
		screen := renderPage(t, tv, 70, 5)
		bad, samples := invisibleCells(screen, pal)
		if bad > 0 {
			t.Errorf("%d 色: 流量卡片 %d 个字符不可见，样例 %v", colors, bad, samples)
		}
	}
}

var _ = tcell.ColorDefault
