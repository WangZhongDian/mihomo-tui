package view

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
)

// cardText 渲染卡片并返回全部行的拼接文本，用于断言状态符号。
func cardText(t *testing.T, node core.ProxyNode, st proxyCardState) string {
	t.Helper()
	card := createProxyCard(node, st, 20, func() {}, func() {})
	return strings.Join(renderPrimitive(t, card, 30, 4), "\n")
}

// 选中（实际生效）与焦点（键盘停留）必须是两种不同的视觉状态。
// 这是用户报告的核心缺陷：两者样式相同，无法分辨"正在用哪个"。
func TestCardSelectedAndFocusedAreDistinct(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	n := core.ProxyNode{Name: "节点A", Type: "Trojan", Delay: 80}

	selected := cardText(t, n, proxyCardState{Selected: true})
	focused := cardText(t, n, proxyCardState{Focused: true})
	plain := cardText(t, n, proxyCardState{})

	if selected == focused {
		t.Fatalf("选中态与焦点态渲染完全相同，无法区分:\n%s", selected)
	}
	if selected == plain {
		t.Fatalf("选中态与普通态渲染完全相同:\n%s", selected)
	}
	if focused == plain {
		t.Fatalf("焦点态与普通态渲染完全相同:\n%s", focused)
	}

	// 选中用 ✓，焦点用 ▸，普通用 ●：符号层面就能区分，不只靠颜色。
	if !strings.Contains(selected, "✓") {
		t.Errorf("选中态应带 ✓ 标记:\n%s", selected)
	}
	if !strings.Contains(focused, "▸") {
		t.Errorf("焦点态应带 ▸ 标记:\n%s", focused)
	}
	if !strings.Contains(plain, "●") {
		t.Errorf("普通态应带 ● 标记:\n%s", plain)
	}
	if strings.Contains(focused, "✓") {
		t.Errorf("焦点态不应显示 ✓（尚未生效）:\n%s", focused)
	}
}

// 选中优先于焦点：同一张卡片既是选中又是焦点时，必须显示成"选中"。
// 否则用户把光标停在当前节点上就看不到 ✓ 了。
func TestCardSelectedWinsOverFocused(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	n := core.ProxyNode{Name: "节点A", Type: "Trojan", Delay: 80}

	both := cardText(t, n, proxyCardState{Selected: true, Focused: true})
	onlySelected := cardText(t, n, proxyCardState{Selected: true})
	if both != onlySelected {
		t.Fatalf("同时选中+聚焦时应与纯选中的外观一致:\n两者: %s\n选中: %s", both, onlySelected)
	}
	if !strings.Contains(both, "✓") {
		t.Errorf("同时选中+聚焦时必须显示 ✓:\n%s", both)
	}
}

// 悬停只在既非选中也非焦点时才生效，避免盖掉更重要的状态。
func TestCardHoverDoesNotOverrideStrongerStates(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	n := core.ProxyNode{Name: "节点A", Type: "Trojan", Delay: 80}

	hover := cardText(t, n, proxyCardState{Hovered: true})
	plain := cardText(t, n, proxyCardState{})
	if hover == plain {
		// 悬停只改边框颜色，文本相同是正常的；这里只要求它不引入 ✓/▸。
		if strings.Contains(hover, "✓") || strings.Contains(hover, "▸") {
			t.Errorf("悬停态不应带选中/焦点标记:\n%s", hover)
		}
	}
	if strings.Contains(hover, "✓") || strings.Contains(hover, "▸") {
		t.Errorf("悬停态不应带选中/焦点标记:\n%s", hover)
	}

	// 悬停 + 选中：仍然显示选中。
	both := cardText(t, n, proxyCardState{Selected: true, Hovered: true})
	if !strings.Contains(both, "✓") {
		t.Errorf("悬停不应盖掉选中标记:\n%s", both)
	}
}

// 服务端刷新只改节点内容，不得重置光标位置。
// 光标是独立概念，被同步弹回首个节点会让用户"看得好好的突然跳走"。
func TestApplyServerGroupsKeepsCursor(t *testing.T) {
	state := scrollTestState(6)
	state.cursorName = "nD"

	// 服务端返回同名节点但顺序变化、延迟更新。
	incoming := []core.ProxyGroup{testGroup("G", "nA",
		node("nA", 90), node("nD", 95), node("nB", 96),
		node("nC", 97), node("nE", 98), node("nF", 99))}
	state.applyServerGroups(incoming)

	if state.cursorName != "nD" {
		t.Fatalf("同步后光标被重置为 %q，应保持 nD", state.cursorName)
	}
}

// 选中状态来自 group.Now，与光标完全无关：
// 浏览到别的节点不能让"正在使用"的标记消失。
func TestSelectionIndependentOfCursor(t *testing.T) {
	state := scrollTestState(6)
	state.currentGroup().Now = "nB" // 实际生效的是 nB
	state.cursorName = "nE"         // 用户滚下去看 nE

	if state.selectedName() != "nB" {
		t.Fatalf("选中态应为 nB，实际 %q", state.selectedName())
	}
	if state.cursorName != "nE" {
		t.Fatalf("光标应停在 nE，实际 %q", state.cursorName)
	}
}

// 提交选中后 group.Now 更新，但光标仍可独立移动。
func TestApplySelectionUpdatesNowOnly(t *testing.T) {
	state := scrollTestState(6)
	state.cursorName = "nA"
	state.applySelection("G", "nC")

	if state.selectedName() != "nC" {
		t.Fatalf("提交后选中应为 nC，实际 %q", state.selectedName())
	}
	// applySelection 只改选中，不碰光标。
	if state.cursorName != "nA" {
		t.Fatalf("applySelection 不应改动光标，实际 %q", state.cursorName)
	}
}

// 组被删除时悬停节点也要清空，避免残留一个不存在的节点名。
func TestNormalizeClearsStaleHover(t *testing.T) {
	state := scrollTestState(4)
	state.hoverName = "nG" // 不存在的节点

	state.normalizeGroup()

	if state.hoverName != "" {
		t.Fatalf("失效的悬停节点应被清空，实际 %q", state.hoverName)
	}
}

// 鼠标悬停反查：命中卡片返回节点名，落在空白处返回空串。
func TestNodeAtResolvesCardRect(t *testing.T) {
	state := &proxyViewState{}
	state.nodeRects = []proxyCardRect{
		{name: "A", x: 0, y: 0, w: 20, h: 4},
		{name: "B", x: 20, y: 0, w: 20, h: 4},
	}

	if got := state.nodeAt(5, 2); got != "A" {
		t.Fatalf("(5,2) 应命中 A，实际 %q", got)
	}
	if got := state.nodeAt(25, 2); got != "B" {
		t.Fatalf("(25,2) 应命中 B，实际 %q", got)
	}
	// 右下边界属于卡片内（左闭右开）。
	if got := state.nodeAt(19, 3); got != "A" {
		t.Fatalf("(19,3) 应命中 A，实际 %q", got)
	}
	if got := state.nodeAt(19, 4); got != "" {
		t.Fatalf("(19,4) 在卡片下方，应未命中，实际 %q", got)
	}
	if got := state.nodeAt(50, 10); got != "" {
		t.Fatalf("远距离坐标不应命中，实际 %q", got)
	}
}

// 签名必须包含悬停节点：否则鼠标移到另一张卡片时画面不刷新。
func TestSignatureIncludesHover(t *testing.T) {
	state := scrollTestState(4)
	before := state.signature(20, 4, 2)
	state.hoverName = "nB"
	if state.signature(20, 4, 2) == before {
		t.Fatal("悬停节点变化后签名应不同，否则不会重绘")
	}
}

// namedCard.Draw 必须在绘制时回写真实矩形。
//
// 这里守的是一个真实踩过的坑：早先想用页面级 SetDrawFunc 采集矩形，
// 但那早于子项布局，读到的全是 (0,0)，导致每次悬停都命中第一张卡。
func TestNamedCardWritesRealRectOnDraw(t *testing.T) {
	kit.ApplyTheme()
	useTestLanguage(t, "zh-CN")

	state := &proxyViewState{}
	state.applyServerGroups([]core.ProxyGroup{testGroup("G", "nA",
		node("nA", 10), node("nB", 20), node("nC", 30), node("nD", 40))})

	nodesFlex := tview.NewFlex().SetDirection(tview.FlexRow)
	cardsPerRow := 2
	var rowFlex *tview.Flex
	state.nodeRects = make([]proxyCardRect, 0, 8)
	count := 0
	for i := 0; i < 4; i++ {
		if count%cardsPerRow == 0 {
			if rowFlex != nil {
				nodesFlex.AddItem(rowFlex, 4, 0, false)
			}
			rowFlex = tview.NewFlex()
		}
		n := state.currentGroup().Nodes[i]
		card := createProxyCard(n, proxyCardState{}, 20, func() {}, func() {})
		state.nodeRects = append(state.nodeRects, proxyCardRect{name: n.Name})
		slot := &state.nodeRects[len(state.nodeRects)-1]
		rowFlex.AddItem(&namedCard{Primitive: card, name: n.Name, rect: slot}, 0, 1, false)
		count++
	}
	if rowFlex != nil {
		nodesFlex.AddItem(rowFlex, 4, 0, false)
	}

	page := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(nodesFlex, 0, 1, false)
	renderPrimitive(t, page, 60, 10)

	for _, r := range state.nodeRects {
		if r.w == 0 || r.h == 0 {
			t.Fatalf("%s 的矩形仍是零值，Draw 没有回写坐标", r.name)
		}
		if got := state.nodeAt(r.x+1, r.y+1); got != r.name {
			t.Errorf("(%d,%d) 命中 %q，期望 %s", r.x+1, r.y+1, got, r.name)
		}
	}
	// 同一行的两张卡片必须横向错开，不能重合在左上角。
	if state.nodeRects[0].x == state.nodeRects[1].x && state.nodeRects[0].y == state.nodeRects[1].y {
		t.Fatalf("相邻卡片矩形重合在 (%d,%d)，说明坐标没被正确回写",
			state.nodeRects[0].x, state.nodeRects[0].y)
	}
}

// 悬停必须不向 tview 报告 consumed=true。
//
// tview 在 fireMouseActions 里只要 consumed 为真就调用 a.draw()（整屏重绘，
// 实测约 100µs）。鼠标移动事件量极大，若每次移动都整屏重画，事件队列会
// 持续积压，表现为"悬停要 2-3 秒才跟上鼠标"。
// 返回 nil 事件 + 非 MouseConsumed 的 action 可以让 Box.WrapMouseHandler
// 既不派发、也不置 consumed。
func TestHoverDoesNotTriggerFullRedraw(t *testing.T) {
	kit.ApplyTheme()
	useTestLanguage(t, "zh-CN")

	app := tview.NewApplication()
	prim := NewProxyPage(app)
	page := prim.(*proxyPage).Primitive

	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(100, 30)
	page.SetRect(0, 0, 100, 30)
	page.Draw(screen)
	screen.Show()

	setFocus := func(p tview.Primitive) { app.SetFocus(p) }
	consumed, _ := page.MouseHandler()(tview.MouseMove,
		tcell.NewEventMouse(10, 5, tcell.ButtonNone, 0), setFocus)
	if consumed {
		t.Fatal("悬停不应报告 consumed=true，否则每次鼠标移动都会整屏重绘")
	}
}

// 悬停节流：窗口内的连续移动只应合并成极少数重绘。
// 这里验证处理本身足够快（不阻塞事件队列），重绘合并由 60ms 窗口保证。
func TestHoverMoveHandlingIsCheap(t *testing.T) {
	kit.ApplyTheme()
	useTestLanguage(t, "zh-CN")

	app := tview.NewApplication()
	prim := NewProxyPage(app)
	page := prim.(*proxyPage).Primitive

	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(120, 40)
	page.SetRect(0, 0, 120, 40)
	page.Draw(screen)
	screen.Show()

	setFocus := func(p tview.Primitive) { app.SetFocus(p) }
	handler := page.MouseHandler()

	// 模拟鼠标快速划过：200 个移动事件。
	// 每个事件若触发一次整屏重绘（约 100µs），这里会耗时 20ms 以上并积压；
	// 现在处理只更新状态，应当远低于这个量级。
	start := time.Now()
	for i := 0; i < 200; i++ {
		x := (i * 3) % 120
		y := 2 + (i % 8)
		handler(tview.MouseMove, tcell.NewEventMouse(x, y, tcell.ButtonNone, 0), setFocus)
	}
	elapsed := time.Since(start)
	if elapsed > 50*time.Millisecond {
		t.Fatalf("处理 200 次悬停移动耗时 %v，说明仍在逐事件重绘并积压", elapsed)
	}
}

// 签名必须包含选中节点：切换生效节点后卡片样式要变。
func TestSignatureIncludesSelection(t *testing.T) {
	state := scrollTestState(4)
	before := state.signature(20, 4, 2)
	state.applySelection("G", "nC")
	if state.signature(20, 4, 2) == before {
		t.Fatal("选中节点变化后签名应不同，否则不会重绘")
	}
}
