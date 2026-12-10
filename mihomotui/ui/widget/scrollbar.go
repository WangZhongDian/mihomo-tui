package widget

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/ui/kit"
)

// scrollBar 是纵向滑动条：只占一列，用背景色块绘制滑块。
//
// 为什么不用 tview 自带的滚动条：tview 没有独立的滚动条控件，
// Table/List 的滚动条绑死在各自的绘制逻辑里，而代理页是自定义的
// Flex 卡片布局。这里做一个最小实现，挂到滚动区右侧单独占一列，
// 避免往内容里挤一列影响卡片宽度计算。
//
// 它不持有数据，每次绘制都通过 visible 回调实时读取
// 「总行数 / 顶部行号 / 可视行数」，因此业务代码只需维护
// proxyViewState 的 scrollTop，不必同步第二份状态。
type scrollBar struct {
	*tview.Box

	// visible 返回当前的滚动视图数据；nil 表示没有内容可显示。
	visible func() (total, top, height int)

	// onDrag 在用户拖动滑块/点击轨道时调用，参数是目标顶部行号。
	onDrag func(top int)

	// dragging 记录是否正在拖动，拖动期间按行号跳转而不是按页。
	dragging bool
}

// NewScrollBar 创建纵向滑动条。
func NewScrollBar(visible func() (total, top, height int), onDrag func(top int)) *scrollBar {
	sb := &scrollBar{
		Box:     tview.NewBox(),
		visible: visible,
		onDrag:  onDrag,
	}
	// 滑动条本身没有边框，也不接受焦点：它只是一个视觉指示器 + 拖动目标。
	sb.SetBorder(false)
	return sb
}

// Draw 绘制滑动条。
//
// 内容不足以填满可视区域时完全不画，避免出现"满格滑块"这种噪音。
func (s *scrollBar) Draw(screen tcell.Screen) {
	s.Box.DrawForSubclass(screen, s)
	if s.visible == nil {
		return
	}
	total, top, height := s.visible()
	if height <= 0 || total <= height {
		// 全部内容都放得下，不需要滑动条。
		return
	}

	x, y, _, h := s.GetInnerRect()
	if h <= 0 {
		return
	}

	// 滑块高度 = 可视比例，至少 1 格，保证短列表也看得见。
	thumb := h * height / total
	if thumb < 1 {
		thumb = 1
	}
	if thumb > h {
		thumb = h
	}
	// 滑块位置按"还能滚多远"映射，保证滑到底时滑块贴底。
	maxTop := total - height
	thumbTop := 0
	if maxTop > 0 {
		if top > maxTop {
			top = maxTop
		}
		thumbTop = (h - thumb) * top / maxTop
	}

	trackStyle := tcell.StyleDefault.Background(kit.ColorBorder).Foreground(kit.ColorBorder)
	thumbStyle := tcell.StyleDefault.Background(kit.ColorAccent).Foreground(kit.ColorAccent)

	for row := 0; row < h; row++ {
		style := trackStyle
		if row >= thumbTop && row < thumbTop+thumb {
			style = thumbStyle
		}
		screen.SetContent(x, y+row, ' ', nil, style)
	}
}

// MouseHandler 处理点击与拖动：点轨道空白处直接跳到该位置。
//
// 事件处理顺序很讲究：松开（MouseLeftUp）必须在 InRect 判断之前处理。
// 拖动过程中鼠标可能移出滑动条，甚至移到窗口外再松开——若先按 InRect
// 提前返回，dragging 就永远清不掉，表现为"松开鼠标后仍在跟随滚动"。
func (s *scrollBar) MouseHandler() func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (consumed bool, capture tview.Primitive) {
	return s.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (consumed bool, capture tview.Primitive) {
		// 松开与左键状态判断不依赖坐标，必须在 InRect 之前。
		switch action {
		case tview.MouseLeftUp, tview.MouseLeftClick:
			if s.dragging {
				s.dragging = false
				return true, nil
			}
			return false, nil
		}

		if s.visible == nil || s.onDrag == nil || event == nil {
			return false, nil
		}
		x, y := event.Position()

		// 拖动中：即使指针已移出滑动条也要继续跟随（这才是拖动的意义）。
		// 但如果左键已经不在按下状态，说明松开事件丢失了（典型是松在窗口外），
		// 这里兜底结束拖动，否则会一直滚下去。
		if action == tview.MouseMove && s.dragging {
			if event.Buttons()&tcell.ButtonPrimary == 0 {
				s.dragging = false
				return true, nil
			}
			s.jumpTo(y)
			return true, s
		}

		if !s.InRect(x, y) {
			return false, nil
		}
		total, _, height := s.visible()
		if height <= 0 || total <= height {
			return false, nil
		}

		if action == tview.MouseLeftDown {
			s.dragging = true
			s.jumpTo(y)
			return true, s
		}
		return false, nil
	})
}

// jumpTo 把鼠标的 y 坐标换算成顶部行号并回调。
func (s *scrollBar) jumpTo(mouseY int) {
	_, y, _, h := s.GetInnerRect()
	total, _, height := s.visible()
	maxTop := total - height
	if h <= 1 || maxTop <= 0 {
		return
	}
	rel := mouseY - y
	if rel < 0 {
		rel = 0
	}
	if rel > h-1 {
		rel = h - 1
	}
	top := maxTop * rel / (h - 1)
	// 点击轨道下半部分时容易差一行，这里直接夹取一次，交给业务侧再收敛。
	if top < 0 {
		top = 0
	}
	if top > maxTop {
		top = maxTop
	}
	s.onDrag(top)
}
