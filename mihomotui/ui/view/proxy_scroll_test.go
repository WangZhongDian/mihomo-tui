package view

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
	"mihomotui/mihomotui/ui/widget"
)

// scrollTestState 构造一个含 n 个节点的视图状态，光标停在首个节点。
func scrollTestState(n int) *proxyViewState {
	state := &proxyViewState{}
	nodes := make([]core.ProxyNode, n)
	for i := range nodes {
		nodes[i] = node(nameOfIndex(i), 100+i)
	}
	state.applyServerGroups([]core.ProxyGroup{testGroup("G", nodes[0].Name, nodes...)})
	state.groupName = "G"
	state.cursorName = nodes[0].Name
	return state
}

func nameOfIndex(i int) string {
	return "n" + string(rune('A'+i))
}

// 键盘上下键按「行」移动：一行有两张卡，所以一次跨两个节点。
func TestMoveByRowsSkipsWholeRow(t *testing.T) {
	state := scrollTestState(8)
	// 可视 4 行、每行 2 个。
	if !state.moveByRows(1, 4, 2) {
		t.Fatal("向下移动应成功")
	}
	if state.cursorName != "nC" {
		t.Fatalf("向下应移动一行到 nC，实际 %q", state.cursorName)
	}
	if state.scrollTop != 0 {
		t.Fatalf("仍在首屏，滚动位置应为 0，实际 %d", state.scrollTop)
	}
	if !state.moveByRows(1, 4, 2) {
		t.Fatal("再次向下应成功")
	}
	if state.cursorName != "nE" {
		t.Fatalf("应移动到 nE，实际 %q", state.cursorName)
	}
}

// 光标越过可视区底部时，视口必须跟着滚动，否则选中的节点看不见。
func TestMoveByRowsScrollsViewport(t *testing.T) {
	state := scrollTestState(20) // 每行 2 个 → 10 行
	visible := 3                 // 可视 3 行
	// 移动到第 4 行（索引 6），此时视口必须下移。
	for i := 0; i < 4; i++ {
		if !state.moveByRows(1, visible, 2) {
			t.Fatalf("第 %d 次向下移动失败", i+1)
		}
	}
	if state.cursorName != "nI" {
		t.Fatalf("应移动到 nI（第 4 行），实际 %q", state.cursorName)
	}
	// 光标行 = 8/2 = 4，可视 3 行 → 顶部应为 4-3+1 = 2。
	if state.scrollTop != 2 {
		t.Fatalf("视口应滚动到第 2 行，实际 %d", state.scrollTop)
	}
}

// 到达首行/末行后返回 false，调用方据此跳过重绘。
func TestMoveByRowsStopsAtEdges(t *testing.T) {
	state := scrollTestState(4)
	if state.moveByRows(-1, 4, 2) {
		t.Fatal("已在首行，向上移动应返回 false")
	}
	state.cursorName = "nC"
	if state.moveByRows(1, 4, 2) {
		t.Fatal("已在末行，向下移动应返回 false")
	}
	if state.cursorName != "nC" {
		t.Fatalf("末行向下不应改变光标，实际 %q", state.cursorName)
	}
}

// 光标为空（刚切组回来）时，移动先把光标落到可视区首行，而不是乱跳。
func TestMoveByRowsWithoutSelection(t *testing.T) {
	state := scrollTestState(8)
	state.cursorName = ""
	state.scrollTop = 2
	if !state.moveByRows(1, 4, 2) {
		t.Fatal("无光标时向下应成功")
	}
	// 光标落到可视区首行对应的节点（第 2 行 → 索引 4 = nE）。
	if state.cursorName != "nE" {
		t.Fatalf("应落到可视区首行 nE，实际 %q", state.cursorName)
	}
	if !state.moveByRows(1, 4, 2) {
		t.Fatal("第二次向下应成功")
	}
	if state.cursorName != "nG" {
		t.Fatalf("第二次向下应到 nG，实际 %q", state.cursorName)
	}
}

// 滚轮与键盘必须走同一条路径：滚一格等于按一次下方向键。
func TestWheelMatchesArrowKeys(t *testing.T) {
	byKeyboard := scrollTestState(20)
	byKeyboard.moveByRows(1, 3, 2)

	byWheel := scrollTestState(20)
	page := buildScrollTestPage(t, byWheel, 3)
	dispatchWheel(t, page, tcell.WheelDown)

	if byWheel.cursorName != byKeyboard.cursorName || byWheel.scrollTop != byKeyboard.scrollTop {
		t.Fatalf("滚轮与方向键结果不一致: 滚轮 %q/%d, 键盘 %q/%d",
			byWheel.cursorName, byWheel.scrollTop, byKeyboard.cursorName, byKeyboard.scrollTop)
	}
}

// 滚轮向上在下滚之后应回到原位。
func TestWheelScrollsBothDirections(t *testing.T) {
	state := scrollTestState(20)
	page := buildScrollTestPage(t, state, 3)

	dispatchWheel(t, page, tcell.WheelDown)
	dispatchWheel(t, page, tcell.WheelDown)
	if state.cursorName != "nE" {
		t.Fatalf("两次下滚应到 nE，实际 %q", state.cursorName)
	}

	dispatchWheel(t, page, tcell.WheelUp)
	if state.cursorName != "nC" {
		t.Fatalf("上滚应回到 nC，实际 %q", state.cursorName)
	}
}

// 滚轮必须被页面消费，不能漏给内层控件造成双重滚动。
func TestWheelIsConsumedByPage(t *testing.T) {
	state := scrollTestState(2)
	page := buildScrollTestPage(t, state, 3)
	page.SetRect(0, 0, 80, 24)

	// 已在首行：滚轮上滚不应该产生移动，但事件仍要被消费。
	ev := tcell.NewEventMouse(5, 5, tcell.WheelUp, 0)
	consumed, _ := page.MouseHandler()(tview.MouseScrollUp, ev, func(tview.Primitive) {})
	if !consumed {
		t.Fatal("滚轮事件应被页面消费")
	}
	if state.cursorName != "nA" {
		t.Fatalf("首行再上滚不应移动，实际 %q", state.cursorName)
	}
}

// 翻页键应按屏移动光标，且视口跟随，不会出现"翻页后又弹回来"。
func TestPageDownMovesByScreenful(t *testing.T) {
	state := scrollTestState(20) // 每行 2 个 → 10 行
	visible := 3
	pageDown := func() bool {
		moved := false
		for i := 0; i < visible; i++ {
			if !state.moveByRows(1, visible, 2) {
				break
			}
			moved = true
		}
		return moved
	}
	if !pageDown() {
		t.Fatal("向下翻页应成功")
	}
	// 从第 0 行移动 3 行 → 第 3 行（索引 6 = nG）。
	if state.cursorName != "nG" {
		t.Fatalf("翻一屏应到 nG，实际 %q", state.cursorName)
	}
	if state.scrollTop != 1 {
		t.Fatalf("视口应跟随到第 1 行，实际 %d", state.scrollTop)
	}
	// 再按一次 ↓ 不能把视口拉回去（历史缺陷：翻页后弹回）。
	state.moveByRows(1, visible, 2)
	if state.scrollTop < 1 {
		t.Fatalf("继续下移时视口不应回退，实际 %d", state.scrollTop)
	}
}

// 内容不足以填满可视区时滑动条完全不画（避免"满格滑块"噪音）。
func TestScrollBarHiddenWhenContentFits(t *testing.T) {
	sb := widget.NewScrollBar(
		func() (total, top, height int) { return 2, 0, 4 },
		func(int) {},
	)
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(4, 4)
	sb.SetRect(0, 0, 1, 4)
	sb.Draw(screen)
	screen.Show()

	cells, w, _ := screen.GetContents()
	for y := 0; y < 4; y++ {
		if _, bg, _ := cells[y*w].Style.Decompose(); bg == kit.ColorBorder || bg == kit.ColorAccent {
			t.Fatalf("内容放得下时不应绘制滑动条（第 %d 行背景被改）", y)
		}
	}
}

// 内容超出时滑动条必须画出滑块，且滑块位置随滚动位置移动。
func TestScrollBarThumbTracksPosition(t *testing.T) {
	var top int
	sb := widget.NewScrollBar(
		func() (total, top2, height int) { return 10, top, 4 },
		func(int) {},
	)
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(4, 4)

	thumbRows := func() []int {
		sb.SetRect(0, 0, 1, 4)
		sb.Draw(screen)
		screen.Show()
		cells, w, _ := screen.GetContents()
		var rows []int
		for y := 0; y < 4; y++ {
			if _, bg, _ := cells[y*w].Style.Decompose(); bg == kit.ColorAccent {
				rows = append(rows, y)
			}
		}
		return rows
	}

	top = 0
	first := thumbRows()
	if len(first) == 0 {
		t.Fatal("应绘制滑块")
	}
	top = 6 // 滚到底
	last := thumbRows()
	if len(last) == 0 {
		t.Fatal("应绘制滑块")
	}
	if first[0] >= last[0] {
		t.Fatalf("滚动到底时滑块应更靠下: 顶部 %v, 底部 %v", first, last)
	}
	// 滑到底时滑块底边必须贴着最后一格。
	if last[len(last)-1] != 3 {
		t.Fatalf("滚到底时滑块应贴底，实际末行 %d", last[len(last)-1])
	}
}

// 点击滑动条轨道应跳到对应位置。
func TestScrollBarClickJumps(t *testing.T) {
	var jumped = -1
	sb := widget.NewScrollBar(
		func() (total, top, height int) { return 10, 0, 4 },
		func(top int) { jumped = top },
	)
	sb.SetRect(0, 0, 1, 4)

	// 点击最底一格 → 应跳到最大顶部行号（10-4=6）。
	sb.MouseHandler()(tview.MouseLeftDown,
		tcell.NewEventMouse(0, 3, tcell.ButtonPrimary, 0), func(tview.Primitive) {})
	if jumped != 6 {
		t.Fatalf("点击底部应跳到 6，实际 %d", jumped)
	}

	jumped = -1
	sb.MouseHandler()(tview.MouseLeftDown,
		tcell.NewEventMouse(0, 0, tcell.ButtonPrimary, 0), func(tview.Primitive) {})
	if jumped != 0 {
		t.Fatalf("点击顶部应跳到 0，实际 %d", jumped)
	}
}

// 拖动滑动条是"自由浏览"：视口位置由用户决定，不能被光标弹回去。
// 同时光标必须被拉进可视区，否则按一下 ↓ 视口会突然跳回光标处。
func TestScrollToKeepsViewportAndSnapsCursor(t *testing.T) {
	state := scrollTestState(40) // 20 行
	state.cursorName = "nA"      // 光标在第 0 行
	visible := 4

	state.scrollTo(10, visible, 2)
	if state.scrollTop != 10 {
		t.Fatalf("拖动后视口应停在 10，实际 %d（被光标拉回了）", state.scrollTop)
	}
	// 光标原本在上方，应被收到可视区首行（第 10 行 → 索引 20 = nU）。
	if got := indexOfNode(state.currentGroup().Nodes, state.cursorName) / 2; got != 10 {
		t.Fatalf("光标应收到可视区首行（第 10 行），实际第 %d 行", got)
	}
}

// 光标已在可视区内时，拖动视口不应挪动光标。
func TestScrollToKeepsCursorWhenAlreadyVisible(t *testing.T) {
	state := scrollTestState(40)
	visible := 6
	state.cursorName = "nK" // 索引 10 → 第 5 行
	state.scrollTo(4, visible, 2)
	if state.cursorName != "nK" {
		t.Fatalf("光标已在可视区内，不应被挪动，实际 %q", state.cursorName)
	}
}

// 拖动到底后光标被收到末行，再按 ↓ 不会让视口跳走。
func TestScrollToBottomThenArrowDownStays(t *testing.T) {
	state := scrollTestState(40) // 20 行
	visible := 4
	state.cursorName = "nA"
	state.scrollTo(100, visible, 2) // 远超边界，收敛到底
	if state.scrollTop != 16 {
		t.Fatalf("应收敛到底部第 16 行，实际 %d", state.scrollTop)
	}
	before := state.scrollTop
	state.moveByRows(-1, visible, 2) // 向上移动
	if state.scrollTop > before {
		t.Fatalf("向上移动时视口不应下移，实际 %d → %d", before, state.scrollTop)
	}
}

// buildScrollTestPage 构造一个挂好滚轮捕获的最小页面。
// 直接使用生产实现 proxyScrollCapture，避免测试里另写一份逻辑。
func buildScrollTestPage(t *testing.T, state *proxyViewState, visible int) *tview.Flex {
	t.Helper()
	cardsPerRow := 2
	page := tview.NewFlex().SetDirection(tview.FlexRow)
	page.SetMouseCapture(proxyScrollCapture(state,
		func() int { return visible },
		func() int { return cardsPerRow },
		func(bool) {},
	))
	return page
}

func dispatchWheel(t *testing.T, page *tview.Flex, button tcell.ButtonMask) {
	t.Helper()
	page.SetRect(0, 0, 80, 24)
	action := tview.MouseScrollDown
	if button == tcell.WheelUp {
		action = tview.MouseScrollUp
	}
	page.MouseHandler()(action, tcell.NewEventMouse(5, 5, button, 0), func(tview.Primitive) {})
}

// 点击卡片不能把焦点交给内层 TextView：一旦焦点离开页面，
// 页面级方向键守卫（app.GetFocus() != page）就会放行所有按键，
// 键盘彻底失效（历史缺陷）。
func TestCardClickKeepsKeyboardUsable(t *testing.T) {
	app := tview.NewApplication()
	clicked := 0
	card := createProxyCard(node("节点", 100), proxyCardState{}, 20,
		func() { clicked++ },
		func() {},
	)
	// 手工布局：卡片 0,0 30x4；信息区占左侧，按钮在右侧 4 列。
	card.SetRect(0, 0, 30, 4)

	root := tview.NewPages()
	root.AddPage("main", card, true, true)
	app.SetRoot(root, true)
	app.SetFocus(card)
	setFocus := func(p tview.Primitive) { app.SetFocus(p) }

	card.MouseHandler()(tview.MouseLeftDown, tcell.NewEventMouse(3, 2, tcell.ButtonPrimary, 0), setFocus)

	if clicked == 0 {
		t.Fatal("点击卡片应触发选中回调")
	}
	if _, ok := app.GetFocus().(*tview.TextView); ok {
		t.Fatal("点击后焦点不应落到内层 TextView，否则键盘失效")
	}
}

// 「测」按钮与整卡点击必须各司其职：
// 点按钮 = 测速，不选中；点信息区/边框 = 选中，不测速。
func TestCardClickDoesNotStealTestButton(t *testing.T) {
	kit.ApplyTheme()
	selected, tested := 0, 0
	card := createProxyCard(node("节点", 100), proxyCardState{}, 20,
		func() { selected++ },
		func() { tested++ },
	)
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(40, 6)
	card.SetRect(0, 0, 40, 4)
	card.Draw(screen)

	btn := card.(*tview.Flex).GetItem(1).(*widget.Button)
	bx, by, bw, bh := btn.GetRect()
	click := func(x, y int) {
		card.MouseHandler()(tview.MouseLeftClick,
			tcell.NewEventMouse(x, y, tcell.ButtonPrimary, 0), func(tview.Primitive) {})
	}

	click(bx+bw/2, by+bh/2)
	if tested != 1 {
		t.Fatalf("点「测」按钮应触发测速，实际 tested=%d", tested)
	}
	if selected != 0 {
		t.Fatalf("点「测」按钮不应触发选中，实际 selected=%d", selected)
	}

	click(3, 2)
	if selected != 1 {
		t.Fatalf("点信息区应触发选中，实际 selected=%d", selected)
	}
	if tested != 1 {
		t.Fatalf("点信息区不应触发测速，实际 tested=%d", tested)
	}
}

// 节点名所在的 TextView 不能被当成可滚动区域，否则滚轮会被它吃掉。
func TestProxyCardInfoNotScrollable(t *testing.T) {
	card := createProxyCard(node("节点", 100), proxyCardState{}, 20, func() {}, func() {})
	info := findTextView(card)
	if info == nil {
		t.Fatal("卡片内应存在信息 TextView")
	}
	// 滚轮事件应被信息区消费掉（不让焦点跑掉），而不是滚动文本。
	info.SetRect(0, 0, 26, 2)
	consumed, _ := info.MouseHandler()(tview.MouseScrollDown,
		tcell.NewEventMouse(1, 1, tcell.WheelDown, 0), func(tview.Primitive) {})
	if !consumed {
		t.Fatal("信息区应消费滚轮，事件才会继续交给页面滚动")
	}
}

// findTextView 在 Flex 子项中查找第一个 TextView。
func findTextView(p tview.Primitive) *tview.TextView {
	flex, ok := p.(*tview.Flex)
	if !ok {
		return nil
	}
	if tv, ok := flex.GetItem(0).(*tview.TextView); ok {
		return tv
	}
	return nil
}
