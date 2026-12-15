package view

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
)

// fakeRules 生成 n 条规则，内容带序号便于核对。
func fakeRules(n int) []core.Rule {
	rules := make([]core.Rule, n)
	for i := range rules {
		rules[i] = core.Rule{
			Content: "DOMAIN,site" + itoaPadded(i) + ".com,DIRECT",
			Type:    "Domain",
			Policy:  "DIRECT",
		}
	}
	return rules
}

// itoaPadded 生成定宽序号，避免 9/10 长度不同影响列宽断言。
func itoaPadded(i int) string {
	const digits = "0123456789"
	if i < 10 {
		return "00" + string(digits[i])
	}
	if i < 100 {
		return "0" + string(digits[i/10]) + string(digits[i%10])
	}
	return string(digits[i/100]) + string(digits[i/10%10]) + string(digits[i%10])
}

// drawRulesPage 画一次页面，返回逐行文本。
func drawRulesPage(t *testing.T, p tview.Primitive, w, h int) []string {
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

// 核心回归：后台定时刷新不得把用户的滚动位置弹回顶部。
//
// 历史缺陷：ticker 每 10 秒拉一次规则，走的是「用户改过滤条件」的路径，
// 那条路径会把 scrollTop 置 0，于是正在看第 200 条的用户每隔几秒就被弹回顶部。
func TestRulesListPeriodicRefreshKeepsScroll(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()

	rules := fakeRules(200)
	_, page := newRulesListPageWithReload(tview.NewApplication(), tview.NewPages())
	page.Reload(rules)
	drawRulesPage(t, page.Primitive, 100, 30)

	// 向下滚 30 行。
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(100, 30)
	page.Primitive.SetRect(0, 0, 100, 30)
	page.Primitive.Draw(screen)
	screen.Show()

	for i := 0; i < 30; i++ {
		page.Primitive.MouseHandler()(tview.MouseScrollDown,
			tcell.NewEventMouse(50, 15, tcell.WheelDown, 0), func(tview.Primitive) {})
	}
	before := page.ScrollTop()
	if before == 0 {
		t.Fatal("滚轮未生效，滚动位置仍为 0")
	}

	// 模拟一次后台刷新（内容相同）。
	page.Reload(rules)
	after := page.ScrollTop()
	if after != before {
		t.Fatalf("后台刷新把滚动位置冲掉了: %d → %d", before, after)
	}
}

// 用户改过滤条件时，结果集变了，回到顶部是正确行为。
func TestRulesListFilterResetsScroll(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()

	rules := fakeRules(100)
	_, page := newRulesListPageWithReload(tview.NewApplication(), tview.NewPages())
	page.Reload(rules)
	drawRulesPage(t, page.Primitive, 100, 30)

	for i := 0; i < 20; i++ {
		page.Primitive.MouseHandler()(tview.MouseScrollDown,
			tcell.NewEventMouse(50, 15, tcell.WheelDown, 0), func(tview.Primitive) {})
	}
	if page.ScrollTop() == 0 {
		t.Fatal("滚轮未生效")
	}

	// 触发过滤器变更（模拟用户输入）。
	if input := findInputField(page.Primitive); input != nil {
		input.SetText("site001")
		if got := page.ScrollTop(); got != 0 {
			t.Fatalf("改过滤条件后应回到顶部，实际 %d", got)
		}
	} else {
		t.Skip("未能定位过滤输入框")
	}
}

// findInputField 在指定 primitive 树里找第一个 InputField。
func findInputField(p tview.Primitive) *tview.InputField {
	if f, ok := p.(*tview.InputField); ok {
		return f
	}
	if flex, ok := p.(*tview.Flex); ok {
		for i := 0; i < flex.GetItemCount(); i++ {
			if found := findInputField(flex.GetItem(i)); found != nil {
				return found
			}
		}
	}
	return nil
}
