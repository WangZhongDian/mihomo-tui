package ui

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui"
)

// 主题层：把 mihomotui.Palette* 里的语义色接入 tview / tcell。
//
// 只做三件事，且都必须是"启动期一次性"的：
//  1. 覆盖 tcell.ColorNames 里的基础色名 —— tview 解析 `[green]` 这类标签时
//     查的就是这张表（见 tview/strings.go 的 tagStateNameForeground）。覆盖后
//     Go 里的 `"["+ColorOK+"]"` 拼串与 i18n YAML 里的 `[green]` 同时生效，
//     不需要逐处迁移 60+ 条文案。
//  2. 覆盖 tview.Styles —— 只在 NewBox/NewButton/... 构造时被读取，
//     因此必须早于任何 Primitive 创建。
//  3. 覆盖 tview.Borders 的四角为圆角 —— 这是全局生效的包级变量。
//
// 注意：tcell 会把 hex 颜色自动降级到终端支持的色深（256/16 色），
// 所以不需要自己写降级分支。

// 调色板在 UI 层的 tcell 表示。用 hex 字符串经 tcell.GetColor 解析，
// 避免与 mihomotui 包产生反向依赖。
var (
	colorSurface    = tcell.GetColor(mihomotui.PaletteSurface)
	colorSurfaceAlt = tcell.GetColor(mihomotui.PaletteSurfaceAlt)
	colorBorder     = tcell.GetColor(mihomotui.PaletteBorder)
	colorTitle      = tcell.GetColor(mihomotui.PaletteTitle)
	colorText       = tcell.GetColor(mihomotui.PaletteText)
	colorTextDim    = tcell.GetColor(mihomotui.PaletteTextDim)
	colorMuted      = tcell.GetColor(mihomotui.PaletteMuted)
	colorOK         = tcell.GetColor(mihomotui.PaletteOK)
	colorWarn       = tcell.GetColor(mihomotui.PaletteWarn)
	colorBad        = tcell.GetColor(mihomotui.PaletteBad)
	colorInfo       = tcell.GetColor(mihomotui.PaletteInfo)
	colorAccent     = tcell.GetColor(mihomotui.PaletteAccent)
	colorAccentAlt  = tcell.GetColor(mihomotui.PaletteAccentAlt)
	colorSelection  = tcell.GetColor(mihomotui.PaletteSelection)
)

// applyTheme 应用主题。必须在创建任何 tview 组件之前调用一次。
func applyTheme() {
	installNamedColors()
	installStyles()
	installBorders()
}

// installNamedColors 把基础色名重定向到调色板。
//
// 只覆盖实际被用到的名字：green/yellow/red/gray/blue/white/black。
// 其余 W3C 色名保持 tcell 原值，避免影响本程序之外的语义。
// 额外注册语义别名（ok/warn/bad/muted/info/accent/surface/border），
// 供新代码直接使用 `[accent]` 而不是记具体色名。
func installNamedColors() {
	tcell.ColorNames["green"] = colorOK
	tcell.ColorNames["yellow"] = colorWarn
	tcell.ColorNames["red"] = colorBad
	tcell.ColorNames["gray"] = colorMuted
	// blue 同时承担"信息数值"和"选中/焦点强调"两种语义，
	// 这里取强调色：选中态比流量数字更显眼，且强调色本身也是可读的蓝。
	tcell.ColorNames["blue"] = colorAccent
	tcell.ColorNames["white"] = colorTitle
	tcell.ColorNames["black"] = colorSurface

	// 语义别名。
	tcell.ColorNames["ok"] = colorOK
	tcell.ColorNames["warn"] = colorWarn
	tcell.ColorNames["bad"] = colorBad
	tcell.ColorNames["muted"] = colorMuted
	tcell.ColorNames["info"] = colorInfo
	tcell.ColorNames["accent"] = colorAccent
	tcell.ColorNames["accentalt"] = colorAccentAlt
	tcell.ColorNames["surface"] = colorSurface
	tcell.ColorNames["surfacealt"] = colorSurfaceAlt
	tcell.ColorNames["border"] = colorBorder
	tcell.ColorNames["textdim"] = colorTextDim
}

// installStyles 覆盖 tview 的全局主题。
func installStyles() {
	tview.Styles.PrimitiveBackgroundColor = colorSurface
	// 按钮/输入框/下拉框的背景。刻意用低对比的选中底色，
	// 而不是默认的高饱和蓝，让控件"融进"深色界面。
	tview.Styles.ContrastBackgroundColor = colorSelection
	tview.Styles.MoreContrastBackgroundColor = colorAccent
	tview.Styles.BorderColor = colorBorder
	tview.Styles.TitleColor = colorTitle
	tview.Styles.GraphicsColor = colorAccentAlt
	tview.Styles.PrimaryTextColor = colorText
	tview.Styles.SecondaryTextColor = colorTextDim
	tview.Styles.TertiaryTextColor = colorMuted
	// InverseTextColor 是"画在 PrimaryTextColor 背景上的文字"，
	// 即获得焦点时按钮的高亮反色。
	tview.Styles.InverseTextColor = colorSurface
	tview.Styles.ContrastSecondaryTextColor = colorMuted
}

// installBorders 把非焦点边框换成圆角。
//
// 焦点边框保持 tview 默认的双线：tview 的 Box 只用"边框字符"区分焦点，
// 若把焦点字符也改成同一套圆角，界面上就完全看不出焦点在哪。
// 圆角 + 双线焦点虽然形状不同，但保留了原有的焦点可见性。
func installBorders() {
	tview.Borders.Horizontal = tview.BoxDrawingsLightHorizontal
	tview.Borders.Vertical = tview.BoxDrawingsLightVertical
	tview.Borders.TopLeft = tview.BoxDrawingsLightArcDownAndRight
	tview.Borders.TopRight = tview.BoxDrawingsLightArcDownAndLeft
	tview.Borders.BottomLeft = tview.BoxDrawingsLightArcUpAndRight
	tview.Borders.BottomRight = tview.BoxDrawingsLightArcUpAndLeft
}
