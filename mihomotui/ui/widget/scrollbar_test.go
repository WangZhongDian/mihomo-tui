package widget

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// dragScrollBar 构造一个可记录跳转的滑动条，总 10 行、可视 4 行。
func dragScrollBar(calls *[]int) *scrollBar {
	sb := NewScrollBar(
		func() (total, top, height int) { return 10, 0, 4 },
		func(top int) { *calls = append(*calls, top) },
	)
	sb.SetRect(0, 0, 1, 4)
	return sb
}

func fireMouse(sb *scrollBar, action tview.MouseAction, x, y int, buttons tcell.ButtonMask) (bool, tview.Primitive) {
	return sb.MouseHandler()(action, tcell.NewEventMouse(x, y, buttons, 0), func(tview.Primitive) {})
}

// 按住拖动 → 松开后必须立刻停止跟随。
// 这是用户报告的缺陷：松开鼠标后移动指针仍在滚动。
func TestScrollBarDragStopsOnRelease(t *testing.T) {
	var calls []int
	sb := dragScrollBar(&calls)

	// 按下开始拖动。
	consumed, capture := fireMouse(sb, tview.MouseLeftDown, 0, 1, tcell.ButtonPrimary)
	if !consumed || capture == nil {
		t.Fatal("按下应开始拖动并捕获事件")
	}
	if !sb.dragging {
		t.Fatal("按下后应处于拖动状态")
	}

	// 拖动到别的位置。
	fireMouse(sb, tview.MouseMove, 0, 2, tcell.ButtonPrimary)
	if len(calls) == 0 {
		t.Fatal("拖动过程中应触发滚动")
	}

	// 松开（在滑动条内）。
	consumed, capture = fireMouse(sb, tview.MouseLeftUp, 0, 2, tcell.ButtonNone)
	if !consumed || capture != nil {
		t.Fatal("松开应被消费并释放捕获")
	}
	if sb.dragging {
		t.Fatal("松开后不应仍处于拖动状态")
	}

	// 松开后继续移动指针：不能再滚动。
	before := len(calls)
	fireMouse(sb, tview.MouseMove, 0, 3, tcell.ButtonNone)
	if len(calls) != before {
		t.Fatalf("松开后移动指针不应继续滚动，实际又触发了 %d 次", len(calls)-before)
	}
}

// 松手发生在滑动条之外（甚至窗口外）时，拖动也必须结束。
// 这是原缺陷的直接成因：InRect 提前返回，dragging 永远清不掉。
func TestScrollBarReleaseOutsideStopsDrag(t *testing.T) {
	var calls []int
	sb := dragScrollBar(&calls)

	fireMouse(sb, tview.MouseLeftDown, 0, 1, tcell.ButtonPrimary)

	// 指针拖到滑动条外（x=20 远超 1 列宽）后松开。
	fireMouse(sb, tview.MouseLeftUp, 20, 30, tcell.ButtonNone)
	if sb.dragging {
		t.Fatal("在滑动条外松开也必须结束拖动")
	}

	before := len(calls)
	fireMouse(sb, tview.MouseMove, 20, 30, tcell.ButtonNone)
	if len(calls) != before {
		t.Fatal("滑动条外松开后不应继续滚动")
	}
}

// 松开事件完全丢失时（松在窗口外），靠「左键已不按下」兜底结束拖动。
func TestScrollBarLostReleaseRecovers(t *testing.T) {
	var calls []int
	sb := dragScrollBar(&calls)

	fireMouse(sb, tview.MouseLeftDown, 0, 1, tcell.ButtonPrimary)
	if !sb.dragging {
		t.Fatal("按下后应处于拖动状态")
	}

	// 模拟松开事件丢失：直接来一个「没有按键按下」的移动事件。
	fireMouse(sb, tview.MouseMove, 0, 3, tcell.ButtonNone)
	if sb.dragging {
		t.Fatal("左键已松开时移动事件应结束拖动")
	}

	before := len(calls)
	fireMouse(sb, tview.MouseMove, 0, 3, tcell.ButtonNone)
	if len(calls) != before {
		t.Fatal("拖动结束后不应继续滚动")
	}
}

// 未按下的移动不应滚动（普通悬停）。
func TestScrollBarHoverDoesNotScroll(t *testing.T) {
	var calls []int
	sb := dragScrollBar(&calls)

	fireMouse(sb, tview.MouseMove, 0, 2, tcell.ButtonNone)
	if len(calls) != 0 {
		t.Fatalf("未按下时移动不应滚动，实际触发 %d 次", len(calls))
	}
}

// 单击轨道（按下即松开）应跳到对应位置并结束拖动。
func TestScrollBarClickJumpsAndReleases(t *testing.T) {
	var calls []int
	sb := dragScrollBar(&calls)

	fireMouse(sb, tview.MouseLeftDown, 0, 3, tcell.ButtonPrimary)
	if len(calls) == 0 {
		t.Fatal("按下应跳到点击位置")
	}
	if calls[0] != 6 {
		t.Fatalf("点击最底一格应跳到 6，实际 %d", calls[0])
	}

	fireMouse(sb, tview.MouseLeftUp, 0, 3, tcell.ButtonNone)
	if sb.dragging {
		t.Fatal("松开后应结束拖动")
	}
}

// 内容放得下时不响应任何鼠标操作。
func TestScrollBarIgnoresInputWhenContentFits(t *testing.T) {
	var calls []int
	sb := NewScrollBar(
		func() (total, top, height int) { return 2, 0, 4 },
		func(top int) { calls = append(calls, top) },
	)
	sb.SetRect(0, 0, 1, 4)

	fireMouse(sb, tview.MouseLeftDown, 0, 3, tcell.ButtonPrimary)
	if len(calls) != 0 {
		t.Fatal("内容放得下时不应响应点击")
	}
	if sb.dragging {
		t.Fatal("内容放得下时不应进入拖动状态")
	}
}
