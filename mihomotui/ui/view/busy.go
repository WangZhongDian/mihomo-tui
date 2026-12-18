package view

import (
	"sync"
	"time"

	"github.com/rivo/tview"
	"github.com/rivo/uniseg"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
	"mihomotui/mihomotui/ui/widget"
)

// busyIndicator 是状态栏上的「操作进行中」提示：一个转圈 + 一句说明。
//
// 为什么需要它：刷新订阅、刷新资源列表、更新外部数据这类操作都是网络往返
// （从几百毫秒到几秒不等），此前点下去界面毫无反应。用户无法区分"正在跑"
// 和"没点上"，于是反复点击，把同一个请求发好几遍。
//
// 设计要点：
//   - 计数而不是布尔：同一页可能有多个并发操作（例如一次更新 GeoIP+GeoSite），
//     后完成的那个不能把还在跑的提示提前收掉；
//   - 所有视图写入都经 appDo 投递：Begin/End 经常在业务 goroutine 的
//     defer 里被调用，直接碰 tview 组件是数据竞争；而且 Begin 会在按钮
//     回调（事件循环内）里同步调用，用 QueueUpdateDraw 会自己等自己、
//     把界面卡死；
//   - 文字固定带前导空格并右对齐，出现/消失时不会把左侧内容顶动。
type busyIndicator struct {
	spinner *widget.Spinner
	text    *tview.TextView
	bar     *tview.Flex

	// dispatch 负责把视图更新送到 UI 线程。
	//
	// 生产环境是 appDo（非阻塞投递）；测试里替换成直接执行。
	dispatch func(func())

	mu        sync.Mutex
	active    int
	container *tview.Flex
	// startedAt 是当前这一轮忙碌的开始时间，用于补最短可见时长。
	startedAt time.Time
	// visible 表示提示条此刻是否应该在界面上占位。
	//
	// 它与 active 不等价：操作结束后还要多亮一小段时间（见 minBusyDisplay），
	// 期间 active 已归零但 visible 仍为 true。宽度与绘制都以它为准，
	// 否则收尾阶段宽度会瞬间塌成 0，转圈直接消失。
	visible bool
	// lastMessage 记住最后一个开始的操作说明，计数归零时清空。
	lastMessage string
}

// newBusyIndicator 在给定应用上创建一个忙碌提示条。
func newBusyIndicator(app *tview.Application) *busyIndicator {
	b := &busyIndicator{
		spinner: widget.NewSpinner(),
		text:    tview.NewTextView().SetDynamicColors(true).SetTextAlign(tview.AlignRight),
	}
	if app != nil {
		b.dispatch = func(f func()) { appDo(app, f) }
	} else {
		b.dispatch = func(f func()) { f() }
	}
	b.bar = tview.NewFlex().
		AddItem(b.spinner, b.spinner.Width(), 0, false).
		AddItem(b.text, 0, 1, false)
	return b
}

// Begin 标记一个操作开始，并在提示条上显示 text。
//
// 可在任意 goroutine 调用。已在进行中时再 Begin 会更新说明文字（最后一次
// 开始的操作用户更可能是正在等的那个）。
func (b *busyIndicator) Begin(text string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.active++
	b.lastMessage = text
	if b.active == 1 {
		b.startedAt = time.Now()
	}
	b.visible = true
	b.mu.Unlock()

	b.spinner.Start()
	b.update(text)
	b.syncWidth()
}

// minBusyDisplay 是忙碌提示的最短可见时长。
//
// 本地 IPC 操作常常在几十毫秒内完成。若严格按"开始就显示、结束就收起"，
// 画面会在两帧之间闪一下转圈再消失——看起来像界面抽搐，而不是"运行中"。
// 让提示至少停留这么久，用户才能确认点击被接收了。
const minBusyDisplay = 400 * time.Millisecond

// End 标记一个操作结束；计数归零时才收起提示。
// 可在任意 goroutine 调用（通常写成 defer）。
func (b *busyIndicator) End() {
	if b == nil {
		return
	}
	b.mu.Lock()
	if b.active > 0 {
		b.active--
	}
	remaining := b.active
	startedAt := b.startedAt
	b.mu.Unlock()

	if remaining > 0 {
		return
	}

	// 很快完成的操作也至少亮一下，否则画面会闪过一帧，看起来像抽搐。
	// 延时期间若又开始了新操作（计数 > 0），这次收尾自然失效。
	wait := time.Duration(0)
	if !startedAt.IsZero() {
		if elapsed := time.Since(startedAt); elapsed < minBusyDisplay {
			wait = minBusyDisplay - elapsed
		}
	}
	if wait == 0 {
		b.hide()
		return
	}
	// 先让它继续转完这段时间，再收起——不能立刻 Stop，否则延时期间是空的。
	time.AfterFunc(wait, func() {
		b.mu.Lock()
		stillIdle := b.active == 0
		b.mu.Unlock()
		if !stillIdle {
			return // 期间又忙起来了，交给新的那轮收尾
		}
		b.hide()
	})
}

// hide 收起提示条：停掉转圈、清空文字、把宽度还回去。
func (b *busyIndicator) hide() {
	b.mu.Lock()
	b.visible = false
	b.startedAt = time.Time{}
	b.mu.Unlock()

	b.spinner.Stop()
	b.update("")
	b.syncWidth()
}

// Active 返回当前正在进行的操作数，供测试断言。
func (b *busyIndicator) Active() int {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.active
}

// Width 返回提示条当前需要的列数。
//
// 布局侧必须用它决定占位宽度：tview 的 Flex 里 fixedSize=0 且 proportion=0
// 的项宽度就是 0，转圈永远画不出来（初版就是这个缺陷，测试才暴露出来）。
// 空闲时返回 0，把右侧空间完全让给状态文本。
func (b *busyIndicator) Width() int {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	visible, message := b.visible, b.lastMessage
	b.mu.Unlock()
	if !visible || message == "" {
		return 0
	}
	// 1 格转圈 + 左右各 1 格留白 + 文字宽度 + 尾部 1 格。
	return 1 + 2 + uniseg.StringWidth(message) + 1
}

// Attach 把提示条挂进一个水平布局，并记住它的位置。
//
// 提示条宽度随忙碌状态在 0 和「转圈+文字」之间变化，而 tview 的 Flex
// 不会按内容自适应（fixedSize=0 且 proportion=0 的项宽度恒为 0）。
// 因此每次状态变化都要显式 ResizeItem。用 Attach 而不是让页面自己
// 记索引，是为了避免"忘了同步宽度"这类错误在四个页面各犯一次。
//
// 这里直接设置宽度而不走 dispatch：Attach 一定在页面构造期（UI 线程）调用，
// 此刻页面的样式还没参与绘制，直接改布局最省事。
func (b *busyIndicator) Attach(container *tview.Flex) *tview.Flex {
	if b == nil {
		return container
	}
	b.mu.Lock()
	b.container = container
	b.mu.Unlock()
	container.AddItem(b.bar, b.Width(), 0, false)
	return container
}

// syncWidth 把当前宽度写回外层布局。
func (b *busyIndicator) syncWidth() {
	b.mu.Lock()
	container := b.container
	b.mu.Unlock()
	if container == nil {
		return
	}
	width := b.Width()
	// ResizeItem 会改 Flex 的子项表，必须与绘制串行。
	// Begin/End 大量出现在 goroutine 的 defer 里，所以这里统一走 dispatch。
	b.dispatchUI(func() {
		container.ResizeItem(b.bar, width, 0)
	})
}

// dispatchUI 把一次视图写入送到 UI 线程。
func (b *busyIndicator) dispatchUI(f func()) {
	dispatch := b.dispatch
	if dispatch == nil {
		f()
		return
	}
	dispatch(f)
}

// update 把说明文字写进视图，必要时切回 UI 线程。
func (b *busyIndicator) update(text string) {
	if text == "" {
		b.applyText("")
		return
	}
	// 外部传入的文案可能含方括号（例如资源名），先归一化再拼样式标签，
	// 否则会被 tview 当成颜色/区域标签吞掉。
	b.applyText(" [" + core.ColorAccent + "]" + kit.SanitizeDisplayText(text) + "[-] ")
}

// applyText 把说明文字写进视图，必要时切回 UI 线程。
func (b *busyIndicator) applyText(text string) {
	b.dispatchUI(func() {
		b.text.SetText(text)
	})
}
