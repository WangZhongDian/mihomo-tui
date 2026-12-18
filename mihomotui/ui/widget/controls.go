package widget

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/ui/kit"
)

// NewForm 创建一个按钮配色与 Button 一致的表单。
//
// tview.Form 的按钮由框架内部创建并绘制，无法替换成自定义控件。为了不让
// 弹窗/表单里出现"两套按钮"，这里统一把三种状态的样式对齐到 Button 的配色：
// 常态是低对比胶囊底，焦点用强调色填充，禁用则退化为弱化色。
//
// 返回值仍是 *tview.Form，方便继续链式调用 AddInputField 等方法。
func NewForm() *tview.Form {
	form := tview.NewForm()
	StyleForm(form)
	return form
}

// NewModal 创建一个按钮配色与 Button 一致的模态弹窗。
//
// 与 NewForm 同理：Modal 的按钮由内部 Form 绘制，只能对齐样式。
func NewModal() *tview.Modal {
	modal := tview.NewModal()
	StyleModal(modal)
	return modal
}

// StyleButton 把外部创建的 tview.Button 调成自定义按钮的观感。
//
// 仅用于无法替换成 widget.Button 的场景（例如 tview.Form 内部按钮、
// 或需要保持 *tview.Button 类型的既有代码）。
func StyleButton(btn *tview.Button) *tview.Button {
	btn.SetStyle(tcell.StyleDefault.Background(kit.ColorSurfaceAlt).Foreground(kit.ColorTextDim))
	btn.SetActivatedStyle(tcell.StyleDefault.Background(kit.ColorAccent).Foreground(kit.OnColor(kit.ColorAccent)).Bold(true))
	btn.SetDisabledStyle(tcell.StyleDefault.Background(kit.ColorSurface).Foreground(kit.ColorMuted))
	return btn
}
