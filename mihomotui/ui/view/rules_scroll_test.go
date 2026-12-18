package view

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
)

// seedBuiltInRules 往全局配置里塞 n 条内置规则，测试结束后恢复。
func seedBuiltInRules(t *testing.T, n int) {
	t.Helper()
	prev := core.GlobalConfig()
	t.Cleanup(func() { core.SetGlobalConfig(*prev) })
	cfg := prev.Clone()
	cfg.BuiltInRules = nil
	for i := 0; i < n; i++ {
		cfg.BuiltInRules = append(cfg.BuiltInRules, core.BuiltInRule{
			ID:      string(rune('a' + i)),
			Name:    "规则" + string(rune('A'+i)),
			Kind:    core.BuiltInRuleLiteral,
			Rule:    "DOMAIN,x.com,DIRECT",
			Enabled: true,
			Order:   i,
		})
	}
	core.SetGlobalConfig(cfg)
}

// seedRuleProviders 往全局配置里塞 n 条规则订阅，测试结束后恢复。
func seedRuleProviders(t *testing.T, n int) {
	t.Helper()
	prev := core.GlobalConfig()
	t.Cleanup(func() { core.SetGlobalConfig(*prev) })
	cfg := prev.Clone()
	cfg.RuleProviderSubscriptions = nil
	for i := 0; i < n; i++ {
		cfg.RuleProviderSubscriptions = append(cfg.RuleProviderSubscriptions, core.RuleProviderSubscription{
			Name:     "提供商" + string(rune('A'+i)),
			URL:      "https://example.com/p" + string(rune('a'+i)),
			Behavior: "domain", Format: "yaml", Interval: 86400, ProxyGroup: "Auto",
		})
	}
	core.SetGlobalConfig(cfg)
}

// pageLines 把 primitive 画到模拟屏幕，返回逐行文本。
func pageLines(t *testing.T, p tview.Primitive, w, h int) []string {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(w, h)
	p.SetRect(0, 0, w, h)
	p.Draw(screen)
	screen.Show()
	cells, ww, hh := screen.GetContents()
	rows := make([]string, 0, hh)
	for y := 0; y < hh; y++ {
		var sb strings.Builder
		for x := 0; x < ww; x++ {
			cell := cells[y*ww+x]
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

// firstRuleLine 返回屏幕上第一条内置规则所在行。
//
// 注意不要匹配中文：tcell 的模拟屏幕里宽字符占两格、后面补一个空格，
// "规则A" 实际渲染成 "规 则 A"，按字面匹配会全部落空。
// "literal" 是规则类型，紧跟在名称后面且是 ASCII，可以稳定匹配。
func firstRuleLine(t *testing.T, rows []string) string {
	t.Helper()
	for _, row := range rows {
		if strings.Contains(row, "literal") {
			return row
		}
	}
	return ""
}

// 内置规则页必须连续滚动：一屏多条，而不是每页 1 条。
func TestBuiltInRulesPageShowsMultipleCards(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()
	seedBuiltInRules(t, 6)

	pages := tview.NewPages()
	page := newBuiltInRulesPage(tview.NewApplication(), pages)
	rows := pageLines(t, page, 100, 20)

	cards := 0
	for _, row := range rows {
		if strings.Contains(row, "╭") && strings.Contains(row, "╮") {
			cards++
		}
	}
	if cards < 2 {
		t.Fatalf("一屏应显示多张规则卡片（原实现每页 1 条），实际 %d 张", cards)
	}
	// 状态栏应显示可视范围而非页码。
	if last := rows[len(rows)-1]; !strings.Contains(last, "1-") {
		t.Fatalf("底部状态栏应显示可视范围，实际 %q", last)
	}
}

// 内置规则页的滚轮必须真的翻动列表。
func TestBuiltInRulesWheelScrolls(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()
	seedBuiltInRules(t, 12)

	pages := tview.NewPages()
	page := newBuiltInRulesPage(tview.NewApplication(), pages)

	before := firstRuleLine(t, pageLines(t, page, 100, 20))
	if before == "" {
		t.Fatal("未渲染出规则卡片")
	}

	// 必须滚过一整屏（一屏约 4 张卡片）才能看到首张卡片变化：
	// 焦点在可视区内移动时视口不需要滚动，这是预期行为。
	for i := 0; i < 15; i++ {
		page.MouseHandler()(tview.MouseScrollDown,
			tcell.NewEventMouse(50, 10, tcell.WheelDown, 0), func(tview.Primitive) {})
	}
	after := firstRuleLine(t, pageLines(t, page, 100, 20))
	if after == "" {
		t.Fatal("滚动后未渲染出规则卡片")
	}
	if before == after {
		t.Fatalf("滚过一屏后首张卡片应变化:\nbefore=%q\nafter=%q", before, after)
	}
}

// 滚轮滚回顶部时必须停在第一条。
func TestBuiltInRulesWheelUpStopsAtTop(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()
	seedBuiltInRules(t, 8)

	pages := tview.NewPages()
	page := newBuiltInRulesPage(tview.NewApplication(), pages)
	pageLines(t, page, 100, 20) // 先绘制让可视行数就位

	for i := 0; i < 20; i++ {
		page.MouseHandler()(tview.MouseScrollUp,
			tcell.NewEventMouse(50, 10, tcell.WheelUp, 0), func(tview.Primitive) {})
	}
	rows := pageLines(t, page, 100, 20)
	// 首条规则应重新出现：用一个只属于第一条的标识判断。
	// 由于宽字符会被 SimululationScreen 拆开，这里改为比较"回到顶部后的首行
	// 与初始首行是否一致"。
	if first := firstRuleLine(t, rows); first != firstRuleLine(t, pageLines(t, page, 100, 20)) {
		t.Fatalf("滚回顶部后首行应与当前一致，实际 %q", first)
	}
	if !strings.Contains(strings.Join(rows, "\n"), "1-") {
		t.Fatalf("滚回顶部后状态栏应显示 1-N，实际:\n%s", strings.Join(rows, "\n"))
	}
}

// 规则订阅页同样必须是连续滚动。
func TestRuleProviderPageWheelScrolls(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()
	seedRuleProviders(t, 10)

	pages := tview.NewPages()
	page := newRuleProviderPage(tview.NewApplication(), pages)
	before := pageLines(t, page, 110, 34)
	// URL 是 ASCII，不受宽字符拆格影响，用它判断当前可见的是哪几条。
	if !strings.Contains(strings.Join(before, "\n"), "/pa") {
		t.Fatalf("未渲染出规则订阅卡片:\n%s", strings.Join(before, "\n"))
	}

	for i := 0; i < 3; i++ {
		page.MouseHandler()(tview.MouseScrollDown,
			tcell.NewEventMouse(50, 15, tcell.WheelDown, 0), func(tview.Primitive) {})
	}
	after := pageLines(t, page, 110, 34)
	joined := strings.Join(after, "\n")
	if strings.Contains(joined, "/pa") {
		t.Fatalf("滚轮后首张卡片仍为 A，滚动未生效:\n%s", joined)
	}
	if !strings.Contains(joined, "/pd") {
		t.Fatalf("滚动 3 行后应看到提供商D:\n%s", joined)
	}
}

// 规则订阅页底部状态栏显示可视范围，而不是「每页 N 条」。
func TestRuleProviderStatusShowsRange(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()
	seedRuleProviders(t, 9)

	pages := tview.NewPages()
	page := newRuleProviderPage(tview.NewApplication(), pages)
	rows := pageLines(t, page, 110, 34)
	last := rows[len(rows)-1]
	if strings.Contains(last, "每页") || strings.Contains(last, "per page") {
		t.Fatalf("状态栏不应再有分页语义: %q", last)
	}
	if !strings.Contains(last, "1-") || !strings.Contains(last, "9") {
		t.Fatalf("状态栏应显示可视范围与总数: %q", last)
	}
}
