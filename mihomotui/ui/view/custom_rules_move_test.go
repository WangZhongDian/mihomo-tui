package view

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/ui/widget"
)

// customRulesParts 取出自定义规则页的表单与列表。
//
// 页面结构：[form, scrollArea]，scrollArea 内是 [list, scrollBar]。
func customRulesParts(t *testing.T, page tview.Primitive) (form, list *tview.Flex) {
	t.Helper()
	body := page.(*tview.Flex)
	form = body.GetItem(0).(*tview.Flex)
	scrollArea := body.GetItem(1).(*tview.Flex)
	list = scrollArea.GetItem(0).(*tview.Flex)
	return form, list
}

// ruleButtons 返回第 row 项的 ↑ / ↓ / ✕ 按钮。
//
// 列表结构：标题行（1 行）+ 每条规则一行，每行是
// [info, ↑, ↓, ✕] 的四项 Flex。
func ruleButtons(t *testing.T, list *tview.Flex, row int) (up, down, del *widget.Button) {
	t.Helper()
	rowFlex := list.GetItem(row).(*tview.Flex)
	return rowFlex.GetItem(1).(*widget.Button),
		rowFlex.GetItem(2).(*widget.Button),
		rowFlex.GetItem(3).(*widget.Button)
}

// 上移/下移必须立即生效，且连续点击不会交换错条目。
//
// 历史缺陷有两个：
//  1. 每次移动都要等一次完整 IPC（daemon 生成配置 + 热重载内核）才刷新界面，
//     点一下要好几秒；
//  2. 按钮闭包按**下标**定位，列表重绘后下标已过期，连点会交换到别的规则。
func TestCustomRuleMoveIsImmediateAndStable(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	seedCustomRules(t, []string{"FIRST", "SECOND", "THIRD"}, nil)

	// 提交被挡住：界面变化只能来自乐观更新，不能来自提交完成后的重读。
	fake := &fakeSubmit{release: make(chan struct{})}
	t.Cleanup(setSubmitConfigChange(fake.submit))

	page := newCustomRulesPage(tview.NewApplication(), tview.NewPages())
	page.SetRect(0, 0, 110, 24)

	// 用真实的绘制路径建立矩形与可视行数，按钮点击依赖它。
	drawToScreen(t, page, 110, 24)
	_, list := customRulesParts(t, page)

	// 列表项顺序：前置规则标题、FIRST、SECOND、THIRD、后置规则标题。
	// 每次点击后列表会重建子项，因此按钮必须重新取，不能用旧指针。
	if got := renderedText(page, 110, 24); !strings.Contains(got, "FIRST") {
		t.Fatalf("初始顺序不正确:\n%s", got)
	}

	// 末位再按 ↓ 应当是空操作（不崩、不丢条目）。
	_, downThird, _ := ruleButtons(t, list, 3)
	downThird.Activate()
	// 把 THIRD 提两次：它最终应在首位。
	upThird, _, _ := ruleButtons(t, list, 3)
	upThird.Activate()
	upThird, _, _ = ruleButtons(t, list, 2)
	upThird.Activate()

	// 顺序必须是 THIRD, FIRST, SECOND：按渲染文本里的出现次序核对。
	if order := ruleOrderInText(renderedText(page, 110, 24), []string{"FIRST", "SECOND", "THIRD"}); !equalStrings(order, []string{"THIRD", "FIRST", "SECOND"}) {
		t.Fatalf("连续上移后顺序 = %v, want [THIRD FIRST SECOND]", order)
	}
	close(fake.release)
	waitFor(t, func() bool { return fake.batchCount() >= 1 })
}

// 添加规则必须立刻出现在列表里。
func TestCustomRuleAddIsImmediate(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	seedCustomRules(t, nil, nil)

	fake := &fakeSubmit{release: make(chan struct{})}
	t.Cleanup(setSubmitConfigChange(fake.submit))

	page := newCustomRulesPage(tview.NewApplication(), tview.NewPages())
	page.SetRect(0, 0, 110, 20)
	form, _ := customRulesParts(t, page)
	// [ruleType, input, policy, position, noResolveRow, add]
	input := form.GetItem(1).(*tview.InputField)
	add := form.GetItem(5).(*widget.Button)

	input.SetText("example.com")
	add.Activate()

	if got := renderedText(page, 110, 20); !strings.Contains(got, "example.com") {
		t.Fatalf("添加后规则未立即出现:\n%s", got)
	}
	if input.GetText() != "" {
		t.Fatalf("添加后输入框未清空: %q", input.GetText())
	}
	close(fake.release)
	waitFor(t, func() bool { return fake.batchCount() >= 1 })
}

// 删除需要确认，确认后条目立刻消失。
func TestCustomRuleDeleteIsImmediate(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	seedCustomRules(t, []string{"ONLY"}, nil)

	fake := &fakeSubmit{release: make(chan struct{})}
	t.Cleanup(setSubmitConfigChange(fake.submit))

	pages := tview.NewPages()
	page := newCustomRulesPage(tview.NewApplication(), pages)
	page.SetRect(0, 0, 110, 20)
	_, list := customRulesParts(t, page)
	drawToScreen(t, page, 110, 20)

	_, _, del := ruleButtons(t, list, 1)
	del.Activate()

	// 先出现确认弹窗，条目仍在。
	if got := renderedText(page, 110, 20); !strings.Contains(got, "ONLY") {
		t.Fatalf("确认前条目不应消失:\n%s", got)
	}
	// 确认弹窗的「确认」按钮：index 0。
	confirmOverlay(t, pages)

	if got := renderedText(page, 110, 20); strings.Contains(got, "1. ONLY") {
		t.Fatalf("确认删除后条目仍在:\n%s", got)
	}
	close(fake.release)
	waitFor(t, func() bool { return fake.batchCount() >= 1 })
}

// confirmOverlay 按下确认弹窗的首个按钮。
//
// widget.ShowConfirmModal 用 ShowModal 把弹窗注册成名为 "modal" 的页。
// tview.Modal 不暴露按钮，但它把按键转交给内部 Form，而 Form 的默认焦点
// 就在第一个按钮上——发一个 Enter 即可点中「确认」。
func confirmOverlay(t *testing.T, pages *tview.Pages) {
	t.Helper()
	prim := pages.GetPage("modal")
	modal, ok := prim.(*tview.Modal)
	if !ok {
		t.Fatal("未找到确认弹窗")
	}
	modal.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), func(tview.Primitive) {})
}

// 渲染并保证控件拿到矩形：tview 按矩形绘制，不给矩形就是 0 尺寸。
func drawToScreen(t *testing.T, p tview.Primitive, w, h int) {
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
}

// ruleOrderInText 按在渲染文本中首次出现的位置排序给定标识。
func ruleOrderInText(text string, names []string) []string {
	type at struct {
		pos  int
		name string
	}
	var found []at
	for _, name := range names {
		if i := strings.Index(text, name); i >= 0 {
			found = append(found, at{pos: i, name: name})
		}
	}
	for i := 1; i < len(found); i++ {
		for j := i; j > 0 && found[j].pos < found[j-1].pos; j-- {
			found[j], found[j-1] = found[j-1], found[j]
		}
	}
	out := make([]string, len(found))
	for i, f := range found {
		out[i] = f.name
	}
	return out
}
