package widget

import (
	"sync"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/rivo/uniseg"
	"mihomotui/mihomotui/ui/kit"
)

// Button 是本项目统一的按钮控件，替代 tview.Button。
//
// 为什么不用 tview.Button：
//   - 它的焦点态是"反色"——背景变成主文字色（近白的 #c0caf5），在深色界面上
//     会出现一整块刺眼的白条，和低饱和的整体风格冲突；
//   - 它总是填满给定的整个矩形，在 Flex 里用比例分配宽度时会被拉成一整条
//     长色块，而不是一个"胶囊"；
//   - 没有悬停反馈，鼠标移上去毫无反应；
//   - 它的文字会按 tview 标签解析，i18n 文案里出现 `[...]` 就会被吞掉。
//
// 本实现把"形状"和"配色"分开：矩形里只画一个按文字宽度算出的胶囊（chip），
// 四周留白；状态只用背景/前景色表达，且始终落在调色板内。
//
// 两种布局：
//   - 默认（chip）：胶囊按文字宽度居中，适合工具条上的独立按钮；
//   - SetFill(true)：铺满整个矩形，适合 Tab 栏这类"分段控件"。
//
// 状态优先级：禁用 > 按下 > 焦点 > 选中 > 悬停 > 常态。
type Button struct {
	*tview.Box

	text     string
	disabled bool
	// selected 表示"当前选中项"，仅用于 Tab 这类需要长期标识选中状态的按钮。
	// 普通按钮不设置，避免把"焦点"和"已选中"混为一谈。
	selected bool
	// fill 为 true 时胶囊铺满矩形（Tab 栏），否则按文字宽度居中（普通按钮）。
	fill bool

	// hovered 鼠标悬停，由全局悬停跟踪维护（见 captureHover）。
	hovered bool
	// pressed 左键按下未松开，只用于即时反馈。
	pressed bool
	// busy 表示这个按钮触发的操作正在执行：文字前会画一个转圈指示器，
	// 且不再接受新的点击（避免重复提交）。
	//
	// 用按钮自身的忙碌态而不是页面级状态栏，是因为用户点的是这个按钮，
	// 反馈就该出现在按下的地方；一屏有多个按钮时也不会互相串。
	busyMu          sync.Mutex
	busy            bool
	cancelAnimation func()

	selectedFn func()
	exit       func(tcell.Key)
}

// buttonColors 一次绘制的配色。
type buttonColors struct {
	bg, fg tcell.Color
	bold   bool
}

// NewButton 创建按钮。label 首尾空白会被裁掉：胶囊的内边距由组件自己负责，
// 调用方不需要（也不应该）用空格拼出左右留白。
func NewButton(label string) *Button {
	text := normalizeButtonLabel(label)
	b := &Button{Box: tview.NewBox(), text: text}
	// 与 tview.Button 一致地给一个初始矩形：容器尚未完成布局时（例如测试
	// 里直接派发鼠标事件），按钮也必须有一个合理的命中区域，否则会
	// 落到 (0,0,0,0) 上，导致"点不到"。真实布局后容器会覆盖它。
	b.SetRect(0, 0, b.MinWidth(), 1)
	// 按钮自身底色跟页面一致，这样矩形里除胶囊外的格子不会留下色差。
	b.SetBackgroundColor(tview.Styles.PrimitiveBackgroundColor)
	b.Box.Primitive = b
	// 悬停需要拦截 MouseMove。tview 只要认为事件被消费就会整屏重绘，
	// 若逐个移动事件都重绘会明显卡顿（代理页踩过这个坑）；这里只在悬停
	// 状态真正翻转时消费一次事件，其余移动原样放行。
	b.SetMouseCapture(b.captureHover)
	return b
}

// normalizeButtonLabel 去掉首尾空白，保持内部空白不变。
func normalizeButtonLabel(label string) string {
	start, end := 0, len(label)
	for start < end && (label[start] == ' ' || label[start] == '\t') {
		start++
	}
	for end > start && (label[end-1] == ' ' || label[end-1] == '\t') {
		end--
	}
	return label[start:end]
}

// SetLabel 设置按钮文字。
func (b *Button) SetLabel(label string) *Button {
	b.text = normalizeButtonLabel(label)
	return b
}

// GetLabel 返回按钮文字。
func (b *Button) GetLabel() string { return b.text }

// padding 返回胶囊左右各需的空白列数。
//
// 单字/单符号按钮（测、↻、✕、↑、↓、<、>）用 2 格内边距会占掉 4 格以上，
// 在卡片这类紧凑布局里会挤掉相邻信息；这类按钮 1 格已足够，多字文本才用 2 格。
func (b *Button) padding() int {
	if uniseg.StringWidth(b.text) <= 2 {
		return 1
	}
	return 2
}

// MinWidth 返回胶囊所需的最小列数（文字 + 左右内边距）。
// 容器用固定宽度布局时应该用它算宽度，而不是硬编码数字。
//
// 忙碌指示器画在胶囊的左侧内边距里（见 drawChip），不额外占列，
// 因此这里的宽度在整个生命周期内保持稳定——按钮不会在忙碌态出现时变宽、
// 把同一行的其它按钮挤动一格。
func (b *Button) MinWidth() int {
	return uniseg.StringWidth(b.text) + 2*b.padding()
}

// SetSelectedFunc 设置点击/回车时的回调。
func (b *Button) SetSelectedFunc(handler func()) *Button {
	b.selectedFn = handler
	return b
}

// SetExitFunc 设置离开按钮的回调（Tab / Backtab / Esc）。
// 与 tview.Button 保持一致，供表单类容器转发焦点使用。
func (b *Button) SetExitFunc(handler func(tcell.Key)) *Button {
	b.exit = handler
	return b
}

// SetDisabled 设置是否禁用。禁用后不响应鼠标与键盘。
func (b *Button) SetDisabled(disabled bool) *Button {
	b.disabled = disabled
	if disabled {
		b.setHovered(false)
		b.pressed = false
	}
	return b
}

// GetDisabled 返回是否禁用。
func (b *Button) GetDisabled() bool { return b.disabled }

// IsDisabled 是 GetDisabled 的别名（与 tview.Button 兼容）。
func (b *Button) IsDisabled() bool { return b.disabled }

// SetBusy 设置"操作进行中"外观。
//
// 忙碌时按钮文字前会出现一个转圈指示器，并在胶囊配色上保持"进行中"的
// 强调感；同时不再接受点击，避免用户连点造成重复提交（导入订阅、刷新
// 版本列表这类操作重复触发会真的发两次请求）。
//
// on/off 都必须在 UI goroutine 里调用（通常是在回调开头 / QueueUpdateDraw
// 里），组件内部只存状态，不自己起 goroutine。
func (b *Button) SetBusy(busy bool) *Button {
	b.busyMu.Lock()
	if b.busy == busy {
		b.busyMu.Unlock()
		return b
	}
	b.busy = busy
	var cancel func()
	if busy {
		b.pressed = false
		cancel = startAnimation()
		b.cancelAnimation = cancel
	} else {
		cancel = b.cancelAnimation
		b.cancelAnimation = nil
	}
	b.busyMu.Unlock()

	if !busy && cancel != nil {
		cancel()
	}
	// 组件状态已更新，必须触发一次重绘才能看到转圈开始/停止。
	// 若当前不在 UI goroutine 里，requestButtonRedraw 会经 QueueUpdateDraw
	// 回到事件循环，因此这里对 SetBusy 的调用者没有线程限制。
	requestButtonRedraw()
	return b
}

// GetBusy 返回是否处于忙碌态。
func (b *Button) GetBusy() bool {
	b.busyMu.Lock()
	defer b.busyMu.Unlock()
	return b.busy
}

// BusyFunc 把一次异步操作用忙碌态包起来，供按钮回调直接使用。
//
// 用法：
//
//	btn.SetSelectedFunc(func() { widget.BusyFunc(btn, work) })
//
// 调用前若按钮已在忙碌，直接返回——这是防连点的第一道闸（第二道在
// Activate 里）。work 在 goroutine 里执行，结束后无论成功失败都会收起
// 忙碌态；work 内部负责把 UI 更新经 QueueUpdateDraw 送回来。
func BusyFunc(b *Button, work func()) {
	if b == nil || work == nil || b.GetBusy() {
		return
	}
	b.SetBusy(true)
	go func() {
		defer b.SetBusy(false)
		work()
	}()
}

// SetSelected 设置"选中"外观，用于 Tab 栏。
func (b *Button) SetSelected(selected bool) *Button {
	b.selected = selected
	return b
}

// GetSelected 返回是否处于选中外观。
func (b *Button) GetSelected() bool { return b.selected }

// SetFill 设置是否铺满整个矩形。Tab 栏这类分段控件需要 true，
// 独立按钮保持默认 false，这样胶囊按文字宽度收缩。
func (b *Button) SetFill(fill bool) *Button {
	b.fill = fill
	return b
}

// Activate 触发一次点击回调（供测试与快捷键复用）。
func (b *Button) Activate() {
	if b.disabled || b.selectedFn == nil || b.GetBusy() {
		return
	}
	b.selectedFn()
}

// colors 计算当前状态配色。
//
// 按下排在焦点之前，否则点击时永远是焦点配色，看不到按下反馈。
// 焦点用强调色填充，是全界面统一的"键盘/鼠标当前落点"信号。
func (b *Button) colors() buttonColors {
	switch {
	case b.disabled:
		return buttonColors{bg: kit.ColorSurface, fg: kit.ColorMuted}
	case b.pressed:
		return buttonColors{bg: kit.ColorAccentAlt, fg: kit.OnColor(kit.ColorAccentAlt), bold: true}
	case b.HasFocus():
		return buttonColors{bg: kit.ColorAccent, fg: kit.OnColor(kit.ColorAccent), bold: true}
	case b.GetBusy():
		// 忙碌但已失焦：用略亮的底 + 强调色文字，表达"还在跑，别走"。
		return buttonColors{bg: kit.ColorSurfaceAlt, fg: kit.ColorAccent, bold: true}
	case b.selected:
		return buttonColors{bg: kit.ColorSelection, fg: kit.ColorAccent, bold: true}
	case b.isHovered():
		return buttonColors{bg: kit.ColorSelection, fg: kit.ColorText}
	default:
		return buttonColors{bg: kit.ColorSurfaceAlt, fg: kit.ColorTextDim}
	}
}

// Draw 绘制按钮。
func (b *Button) Draw(screen tcell.Screen) {
	b.Box.DrawForSubclass(screen, b)

	x, y, width, height := b.GetInnerRect()
	if width <= 0 || height <= 0 {
		return
	}
	// 单行控件：高度大于 1 时纵向居中，避免在弹性布局里贴顶。
	row := y + height/2

	chipWidth, chipX := width, x
	if !b.fill {
		// 胶囊宽度 = 文字宽度 + 左右各 2 格内边距；放不下时退化为铺满，
		// 让文字至少还有机会被截断显示，而不是整块消失。
		if needed := b.MinWidth(); needed < width {
			chipWidth = needed
			chipX = x + (width-needed)/2
		}
	}
	b.drawChip(screen, chipX, row, chipWidth)
}

// drawChip 用背景色铺一条 chipWidth 宽的底，再居中画文字。
func (b *Button) drawChip(screen tcell.Screen, x, y, width int) {
	if width <= 0 {
		return
	}
	c := b.colors()
	style := tcell.StyleDefault.Background(c.bg).Foreground(c.fg)
	if c.bold {
		style = style.Bold(true)
	}
	for i := 0; i < width; i++ {
		screen.SetContent(x+i, y, ' ', nil, style)
	}
	// 左右内边距由 padding 决定：单字符按钮只用 1 格，避免在紧凑布局里
	// 占掉本来属于相邻信息的列。
	inner := max(width-2*b.padding(), 1)

	if b.GetBusy() {
		// 忙碌指示器占用左侧内边距的第一格：按钮宽度不变，文字位置也不变，
		// 只是把空白换成转圈。用户点击后视线正好落在那里，不会 misses。
		if left := b.padding(); left > 0 && x+left < x+width {
			glyph := spinnerFrames[currentFrameIndex()]
			// 强调色底（焦点/按下）上必须换成对比色，否则转圈糊在背景里看不见。
			spinnerFG := kit.ColorAccent
			if c.bg == kit.ColorAccent || c.bg == kit.ColorAccentAlt {
				spinnerFG = kit.OnColor(c.bg)
			}
			spinnerStyle := style.Foreground(spinnerFG).Bold(true)
			screen.SetContent(x+left-1, y, glyph, nil, spinnerStyle)
		}
	}
	drawCentered(screen, kit.TruncateDisplay(b.text, inner), x, y, width, style)
}

// drawCentered 在给定宽度内居中绘制纯文本。
//
// 不用 tview.Print：它只能接收前景色，无法加粗；而且按钮文字来自 i18n，
// 含 `[...]` 时会被当成样式标签吞掉，这里必须按字面量逐个字符画。
func drawCentered(screen tcell.Screen, text string, x, y, width int, style tcell.Style) {
	if width <= 0 || text == "" {
		return
	}
	textWidth := uniseg.StringWidth(text)
	if textWidth > width {
		text = kit.TruncateDisplay(text, width)
		textWidth = uniseg.StringWidth(text)
	}
	cx := x + (width-textWidth)/2
	g := uniseg.NewGraphemes(text)
	for g.Next() {
		runes := g.Runes()
		if len(runes) == 0 {
			continue
		}
		screen.SetContent(cx, y, runes[0], runes[1:], style)
		cx += g.Width()
	}
}

// InputHandler 处理键盘：Enter / 空格触发，Tab / Backtab / Esc 交给 exit。
func (b *Button) InputHandler() func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	return b.WrapInputHandler(func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
		if b.disabled || event == nil {
			return
		}
		switch event.Key() {
		case tcell.KeyEnter:
			b.Activate()
		case tcell.KeyTab, tcell.KeyBacktab, tcell.KeyEscape:
			if b.exit != nil {
				b.exit(event.Key())
			}
		case tcell.KeyRune:
			if event.Rune() == ' ' {
				b.Activate()
			}
		}
	})
}

// MouseHandler 处理鼠标：按下给焦点与按下态，点击触发回调。
//
// 松开必须先于 InRect 处理：拖动或移出后松手时指针可能已在按钮之外，
// 若按坐标提前返回，pressed 会永久留在按下配色上（滑动条踩过同样的坑）。
func (b *Button) MouseHandler() func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (consumed bool, capture tview.Primitive) {
	return b.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (consumed bool, capture tview.Primitive) {
		if b.disabled {
			return false, nil
		}
		switch action {
		case tview.MouseLeftUp:
			if b.pressed {
				b.pressed = false
				return true, nil
			}
			return false, nil
		case tview.MouseLeftClick:
			inside := event != nil && b.InRect(event.Position())
			wasPressed := b.pressed
			b.pressed = false
			if inside {
				b.Activate()
				return true, nil
			}
			return wasPressed, nil
		}
		if event == nil || !b.InRect(event.Position()) {
			return false, nil
		}
		switch action {
		case tview.MouseLeftDown:
			setFocus(b)
			b.pressed = true
			return true, nil
		case tview.MouseMove:
			// 悬停由 captureHover 统一处理，这里不消费，避免父容器被截断。
			return false, nil
		}
		return false, nil
	})
}

// 重绘请求：按钮自己拿不到 *tview.Application（由 view 层创建），
// 悬停又必须触发一次绘制，所以由应用启动时注入一个"请求重绘"回调。
// 未注入时（测试、非 GUI 场景）静默跳过。
//
// 注入的回调**必须非阻塞**：它会在事件循环内部被调用（按钮点击回调里
// SetBusy → 重绘请求），而 tview 的 QueueUpdateDraw 会阻塞等待事件循环
// 执行——从事件循环里调用它就是自己等自己，界面永久卡死。
// 见 view.run 里注入的 uiQueue。
var (
	buttonRedrawMu sync.Mutex
	buttonRedraw   func()
)

// SetRedrawRequest 注册全局重绘请求回调。由 TUI 启动时调用一次。
func SetRedrawRequest(request func()) {
	buttonRedrawMu.Lock()
	buttonRedraw = request
	buttonRedrawMu.Unlock()
}

// requestButtonRedraw 请求一次界面重绘。
func requestButtonRedraw() {
	buttonRedrawMu.Lock()
	request := buttonRedraw
	buttonRedrawMu.Unlock()
	if request != nil {
		request()
	}
}

// 悬停跟踪：整个进程只有一个按钮处于悬停态。
//
// 为什么需要全局记录而不是按钮自己的布尔量：鼠标移出按钮后，事件通常
// 不再经过这个按钮（父容器按 InRect 过滤），留在这里的 hovered 就永远
// 清不掉，表现为"鼠标走了高亮还在"。用 hoverOwner 记录最后进入的按钮，
// 谁被进入就把上一个清掉，再配合 InstallHoverTracking 兜底清理越界情况。
var (
	hoverMu    sync.Mutex
	hoverOwner *Button
)

// isHovered 返回悬停态。
func (b *Button) isHovered() bool {
	hoverMu.Lock()
	defer hoverMu.Unlock()
	return b.hovered
}

// setHovered 设置悬停态并返回是否发生变化。
func (b *Button) setHovered(v bool) bool {
	hoverMu.Lock()
	defer hoverMu.Unlock()
	if b.hovered == v {
		return false
	}
	b.hovered = v
	return true
}

// captureHover 维护悬停态。
//
// 返回 nil 事件 + MouseConsumed：Box.WrapMouseHandler 只在 action 为
// MouseConsumed 且事件为 nil 时标记 consumed=true，tview 仅在这个布尔为真时
// 整屏重绘。于是只有"悬停状态翻转"这一次会触发重绘，鼠标移动本身不重绘。
func (b *Button) captureHover(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
	if action != tview.MouseMove || event == nil {
		return action, event
	}
	inside := !b.disabled && b.InRect(event.Position())
	if !inside {
		// 自己是当前悬停者但指针已离开：清掉，并请求一次重绘。
		hoverMu.Lock()
		if hoverOwner == b {
			hoverOwner = nil
			changed := b.hovered
			b.hovered = false
			hoverMu.Unlock()
			if changed {
				return tview.MouseConsumed, nil
			}
			return action, event
		}
		hoverMu.Unlock()
		return action, event
	}

	hoverMu.Lock()
	prev := hoverOwner
	if prev == b {
		hoverMu.Unlock()
		return action, event
	}
	hoverOwner = b
	b.hovered = true
	hoverMu.Unlock()

	if prev != nil {
		prev.setHovered(false)
	}
	// 消费这一次移动：既触发重绘，也避免同一事件继续传给同层的其它按钮
	// 造成"多个按钮同时高亮"。下一个移动事件自然会落到新的目标上。
	return tview.MouseConsumed, nil
}

// clearHoverOutside 在指针位于 owner 之外时清理悬停态，返回是否发生变化。
func clearHoverOutside(x, y int) bool {
	hoverMu.Lock()
	defer hoverMu.Unlock()
	owner := hoverOwner
	if owner == nil {
		return false
	}
	if owner.InRect(x, y) {
		return false
	}
	owner.hovered = false
	hoverOwner = nil
	return true
}

// InstallHoverTracking 在应用层安装悬停兜底清理。
//
// 按钮自身的 captureHover 只在事件被派发到它所在的容器时才看得到指针移动。
// 指针从按钮直接移到另一个布局区域（例如表格）时，事件不再经过原容器，
// 悬停高亮会留在原地。这里在应用层拦截每一次移动，把已越界的悬停者清掉。
func InstallHoverTracking(app *tview.Application) {
	prev := app.GetMouseCapture()
	app.SetMouseCapture(func(event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction) {
		if prev != nil {
			var outEvent *tcell.EventMouse
			var outAction tview.MouseAction
			outEvent, outAction = prev(event, action)
			if outEvent == nil {
				// 上游（如代理页的 60ms 节流）已经决定吞掉这次事件，
				// 但悬停状态仍要按真实指针位置更新。
				if action == tview.MouseMove && event != nil {
					x, y := event.Position()
					clearHoverOutside(x, y)
				}
				return nil, outAction
			}
			event, action = outEvent, outAction
		}
		if action == tview.MouseMove && event != nil {
			x, y := event.Position()
			if clearHoverOutside(x, y) {
				return nil, tview.MouseConsumed
			}
		}
		return event, action
	})
}

// StyleForm 把 tview.Form 的按钮配色对齐到自定义按钮。
//
// 表单/弹窗的按钮由 tview.Form 内部创建并绘制，无法替换成自定义控件，
// 只能把三种状态的样式调成与 Button 一致，避免两套观感并存。
func StyleForm(form *tview.Form) {
	form.SetButtonStyle(tcell.StyleDefault.Background(kit.ColorSurfaceAlt).Foreground(kit.ColorTextDim))
	form.SetButtonActivatedStyle(tcell.StyleDefault.Background(kit.ColorAccent).Foreground(kit.OnColor(kit.ColorAccent)).Bold(true))
	form.SetButtonDisabledStyle(tcell.StyleDefault.Background(kit.ColorSurface).Foreground(kit.ColorMuted))
}

// StyleModal 把 tview.Modal 的按钮配色对齐到自定义按钮。
func StyleModal(modal *tview.Modal) {
	modal.SetButtonStyle(tcell.StyleDefault.Background(kit.ColorSurfaceAlt).Foreground(kit.ColorTextDim))
	modal.SetButtonActivatedStyle(tcell.StyleDefault.Background(kit.ColorAccent).Foreground(kit.OnColor(kit.ColorAccent)).Bold(true))
}
