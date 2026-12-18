package widget

import (
	"strings"
	"sync"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/rivo/uniseg"
	"mihomotui/mihomotui/ui/kit"
)

// ToastLevel 决定提示条的语气色。
type ToastLevel int

const (
	ToastLevelInfo ToastLevel = iota
	ToastLevelSuccess
	ToastLevelWarn
	ToastLevelError
)

// toastDuration 返回该级别提示的停留时长。
//
// 成功/信息类一闪而过会让用户来不及确认，但停留过久又挡住内容；
// 错误往往需要看清，给更长的时间。没有"手动关闭"——需要用户确认的
// 场景本来就不该用提示条（见 ShowNotice）。
func toastDuration(level ToastLevel) time.Duration {
	switch level {
	case ToastLevelError:
		return 5 * time.Second
	case ToastLevelWarn:
		return 4 * time.Second
	default:
		return 3 * time.Second
	}
}

// toastState 是全局唯一的活动提示。
//
// 为什么是全局单例而不是每个页面一个：提示条画在屏幕右下角，是应用级
// 的覆盖层，不是页面内容。页面切换时提示理应继续存在；若每页各持一份，
// 切页后旧提示会连同页面一起消失，或者两个提示叠在一起。
type toastState struct {
	mu      sync.Mutex
	message string
	level   ToastLevel
	// shownAt 用于测试断言"当前确实在显示"。
	shownAt time.Time
	timer   *time.Timer
}

var globalToast = &toastState{}

// InstallToast 把提示条挂到应用的绘制后回调上。
//
// 用 SetAfterDrawFunc 而不是加一个 Pages 覆盖层：覆盖层会吃掉键盘与
// 鼠标事件，提示条不该抢焦点，也不能阻止用户继续操作——它只是一层
// 装饰，画在所有控件之上即可。
//
// 调用一次即可（与 SetRedrawRequest 同一时机）。它会覆盖已有的
// AfterDrawFunc，本项目没有其它使用者。
func InstallToast(app *tview.Application) {
	if app == nil {
		return
	}
	app.SetAfterDrawFunc(func(screen tcell.Screen) {
		globalToast.draw(screen)
	})
}

// ShowToast 显示一条提示，duration 由级别决定。可在任意 goroutine 调用。
//
// 后到的提示直接覆盖前一条：提示条只有一行，排队展示会让用户看到
// 已经过时的信息（例如连续刷新三次，最后显示的应该是最后一次的结果）。
func ShowToast(level ToastLevel, message string) {
	globalToast.show(level, message)
}

// ToastSuccess / ToastWarn / ToastError 是 ShowToast 的便捷入口。
func ToastSuccess(message string) { ShowToast(ToastLevelSuccess, message) }
func ToastWarn(message string)    { ShowToast(ToastLevelWarn, message) }
func ToastError(message string)   { ShowToast(ToastLevelError, message) }

func (t *toastState) show(level ToastLevel, message string) {
	// 提示条是单行：多行文案（换行、制表符）在条内无法阅读，
	// 折成单行既保留信息又不撑破布局。
	message = singleLine(message)
	if message == "" {
		return
	}

	t.mu.Lock()
	t.message = message
	t.level = level
	t.shownAt = time.Now()
	if t.timer != nil {
		t.timer.Stop()
	}
	t.timer = time.AfterFunc(toastDuration(level), func() {
		t.mu.Lock()
		expired := t.message == message
		if expired {
			t.message = ""
		}
		t.mu.Unlock()
		if expired {
			requestButtonRedraw()
		}
	})
	t.mu.Unlock()

	requestButtonRedraw()
}

// singleLine 把多行文本折成单行，并归一化显示宽度。
//
// 这里刻意不做 tview 标签转义：提示条是自绘控件，逐字符写屏幕，
// 不经过 tview 的标签解析器。若调用 SanitizeDisplayText，`[` 会被
// 转义成 `[[]` 并原样画出来（实测会显示成 "[red[]节点[-[]"）。
func singleLine(text string) string {
	fields := strings.Fields(strings.ReplaceAll(text, "\n", " "))
	return kit.CleanDisplayText(strings.Join(fields, " "))
}

// active 返回当前应显示的提示（空串表示没有）。
func (t *toastState) active() (string, ToastLevel) {
	if t == nil {
		return "", ToastLevelInfo
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.message, t.level
}

// ToastActive 返回当前提示文案，供测试断言。
func ToastActive() (string, bool) {
	message, _ := globalToast.active()
	return message, message != ""
}

// ClearToast 立即清除提示（测试与退出时使用）。
func ClearToast() {
	globalToast.mu.Lock()
	if globalToast.timer != nil {
		globalToast.timer.Stop()
		globalToast.timer = nil
	}
	globalToast.message = ""
	globalToast.mu.Unlock()
	requestButtonRedraw()
}

// levelColor 返回该级别的背景色。
//
// 8 色下 OK/Warn/Bad 分别是 green/olive/maroon 三个不同槽位，
// 文字统一走 OnColor（暗底配亮字、亮底配深字），因此低色深也读得清。
func levelColor(level ToastLevel) tcell.Color {
	switch level {
	case ToastLevelSuccess:
		return kit.ColorOK
	case ToastLevelWarn:
		return kit.ColorWarn
	case ToastLevelError:
		return kit.ColorBad
	default:
		return kit.ColorAccent
	}
}

// levelGlyph 返回该级别的前导符号：不依赖颜色也能分辨语气。
func levelGlyph(level ToastLevel) rune {
	switch level {
	case ToastLevelSuccess:
		return '✓'
	case ToastLevelWarn:
		return '!'
	case ToastLevelError:
		return '×'
	default:
		return 'i'
	}
}

// draw 在屏幕右下角画提示条。
//
// 画成实心色块而不是带边框的卡片：一行高的卡片放不下边框标题，
// 色块在 8 色终端里也更容易和背景区分（边框会与背景同色）。
func (t *toastState) draw(screen tcell.Screen) {
	if screen == nil {
		return
	}
	message, level := t.active()
	if message == "" {
		return
	}

	screenW, screenH := screen.Size()
	if screenW <= 0 || screenH <= 0 {
		return
	}

	// 左右各留 1 列、底部留 1 行，避免贴边（多数终端贴边容易被遮挡）。
	maxWidth := screenW - 2
	if maxWidth < 8 {
		return
	}

	glyph := levelGlyph(level)
	// 文案 + 前导符号 + 符号后空格 + 左右各 1 格内边距。
	needed := 1 + 1 + uniseg.StringWidth(message) + 2
	width := min(needed, maxWidth)

	text := string(glyph) + " " + message
	text = kit.TruncateDisplay(text, width-2)

	x := screenW - width - 1
	y := screenH - 2

	bg := levelColor(level)
	style := tcell.StyleDefault.Background(bg).Foreground(kit.OnColor(bg)).Bold(true)

	for i := 0; i < width; i++ {
		screen.SetContent(x+i, y, ' ', nil, style)
	}
	// 逐字符画，避免依赖 tview 标签解析（文案已转义，仍需按显示宽度定位）。
	col := x + 1
	for _, r := range text {
		if col >= x+width-1 {
			break
		}
		screen.SetContent(col, y, r, nil, style)
		col += uniseg.StringWidth(string(r))
	}
}

// ShowNotice 显示一条**不需要用户决策**的结果提示。
//
// 短文案走右下角提示条（不打断操作）；长文案仍用弹窗——例如开启系统
// 代理后的操作指引有好几行命令，塞进一行提示条会被截断成残缺指令。
// 判定用"无换行且宽度放得下"，而不是让 20 多个调用点各自判断。
//
// 需要用户选择的场景（确认删除、端口未监听是否仍要开启）不能走这里。
func ShowNotice(app *tview.Application, pages *tview.Pages, title, message string) {
	ShowNoticeWithLevel(ToastLevelInfo, app, pages, title, message)
}

// ShowNoticeSuccess / ShowNoticeError 是带级别的便捷入口。
func ShowNoticeSuccess(app *tview.Application, pages *tview.Pages, title, message string) {
	ShowNoticeWithLevel(ToastLevelSuccess, app, pages, title, message)
}

func ShowNoticeError(app *tview.Application, pages *tview.Pages, title, message string) {
	ShowNoticeWithLevel(ToastLevelError, app, pages, title, message)
}

// maxToastWidth 是提示条能容纳的文案宽度上限。
//
// 超过这个宽度说明内容不是"一句结论"（多半是操作指引或堆叠的错误链），
// 那种内容必须完整可读，退回弹窗。
const maxToastWidth = 72

// ShowNoticeWithLevel 按文案长度选择提示条或弹窗。
func ShowNoticeWithLevel(level ToastLevel, app *tview.Application, pages *tview.Pages, title, message string) {
	oneLine := message != "" && !strings.ContainsAny(message, "\n\r")
	if message == "" {
		oneLine = true
	}
	if oneLine && uniseg.StringWidth(title)+2+uniseg.StringWidth(message) <= maxToastWidth {
		text := title
		if message != "" {
			text = title + ": " + message
		}
		ShowToast(level, text)
		return
	}
	ShowAlertModal(app, pages, title, message)
}
