package view

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/ui/kit"
)

// visibleSubNames 画一次页面，返回屏幕上第一个可见订阅卡片的标题行。
func visibleSubNames(t *testing.T, page tview.Primitive, w, h int) []string {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(w, h)
	page.SetRect(0, 0, w, h)
	page.Draw(screen)
	screen.Show()
	cells, ww, hh := screen.GetContents()
	var names []string
	for y := 0; y < hh; y++ {
		var sb strings.Builder
		for x := 0; x < ww; x++ {
			cell := cells[y*ww+x]
			if len(cell.Runes) == 0 {
				continue
			}
			sb.WriteString(string(cell.Runes))
		}
		line := sb.String()
		if strings.Contains(line, "订阅节点") {
			names = append(names, line)
		}
	}
	return names
}

// 鼠标滚轮必须真的翻动列表：这是本页从分页改成连续滚动的核心诉求。
func TestSubscriptionWheelScrolls(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()
	seedSubscriptions(t, 10)

	page := NewSubscriptionPage(tview.NewApplication())
	before := visibleSubNames(t, page, 100, 30)
	if len(before) == 0 {
		t.Fatal("未渲染出订阅卡片")
	}

	for i := 0; i < 6; i++ {
		page.MouseHandler()(tview.MouseScrollDown,
			tcell.NewEventMouse(50, 15, tcell.WheelDown, 0), func(tview.Primitive) {})
	}
	after := visibleSubNames(t, page, 100, 30)
	if len(after) == 0 {
		t.Fatal("滚动后未渲染出订阅卡片")
	}
	if before[0] == after[0] {
		t.Fatalf("滚轮未改变首张卡片:\nbefore=%q\nafter=%q", before[0], after[0])
	}
}

// 向上滚回顶部时不能越过第一条，也不能把视口留在负数位置。
func TestSubscriptionWheelUpStopsAtTop(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()
	seedSubscriptions(t, 6)

	page := NewSubscriptionPage(tview.NewApplication())
	for i := 0; i < 20; i++ {
		page.MouseHandler()(tview.MouseScrollUp,
			tcell.NewEventMouse(50, 15, tcell.WheelUp, 0), func(tview.Primitive) {})
	}
	rows := visibleSubNames(t, page, 100, 30)
	if len(rows) == 0 {
		t.Fatal("未渲染出订阅卡片")
	}
	if !strings.Contains(rows[0], "订阅节点 A") {
		t.Fatalf("已滚到顶部，首张卡片应为 A，实际 %q", rows[0])
	}
}

// 滚轮事件必须被消费，否则会漏给内层控件造成二次滚动。
func TestSubscriptionWheelConsumed(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()
	seedSubscriptions(t, 5)

	page := NewSubscriptionPage(tview.NewApplication())
	// 先绘制一次：可视行数由绘制函数按终端尺寸算出，
	// 未绘制时焦点移动可能因为没有可视区而提前返回。
	if rows := visibleSubNames(t, page, 100, 30); len(rows) == 0 {
		t.Fatal("未渲染出订阅卡片")
	}

	consumed, _ := page.MouseHandler()(tview.MouseScrollDown,
		tcell.NewEventMouse(50, 15, tcell.WheelDown, 0), func(tview.Primitive) {})
	if !consumed {
		t.Fatal("滚轮事件应被消费")
	}
}
