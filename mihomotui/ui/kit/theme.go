package kit

import (
	"math"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/core"
)

// 主题层：把 core.Palette* 里的语义色接入 tview / tcell。
//
// 做三件事，都是"启动期一次性"的：
//  1. 绑定语义色的 tcell 值（ColorSurface 等变量）—— 必须在任何控件用它们
//     上色之前完成，否则控件的底色会停留在另一套色板上。
//  2. 覆盖 tcell.ColorNames 里的基础色名 —— tview 解析 `[green]` 这类标签时
//     查的就是这张表（见 tview/strings.go 的 tagStateNameForeground）。覆盖后
//     Go 里的 `"["+ColorOK+"]"` 拼串与 i18n YAML 里的 `[green]` 同时生效，
//     不需要逐处迁移 60+ 条文案。
//  3. 覆盖 tview.Styles 与 tview.Borders —— Styles 只在 NewBox/NewButton/...
//     构造时被读取，因此必须早于任何 Primitive 创建；Borders 是全局变量。
//
// 色深：真彩色（16M）与 256 色能用这套低饱和的十六进制调色板。但 8/16 色
// 终端下 tcell 会把 hex 按 CIE 距离塞进最近槽位，整张调色板会塌缩
// （边框与背景都变成 black，边框全消失）。因此 8/16 色换用显式的 ANSI
// 调色板，见 ApplyThemeForColors。

// 调色板在 UI 层的 tcell 表示。真彩色下由 hex 解析而来；
// 低色深下会被 ApplyThemeForColors 改写成 ANSI 具名颜色。
var (
	ColorSurface    = tcell.GetColor(core.PaletteSurface)
	ColorSurfaceAlt = tcell.GetColor(core.PaletteSurfaceAlt)
	ColorBorder     = tcell.GetColor(core.PaletteBorder)
	ColorTitle      = tcell.GetColor(core.PaletteTitle)
	ColorText       = tcell.GetColor(core.PaletteText)
	ColorTextDim    = tcell.GetColor(core.PaletteTextDim)
	ColorMuted      = tcell.GetColor(core.PaletteMuted)
	ColorOK         = tcell.GetColor(core.PaletteOK)
	ColorWarn       = tcell.GetColor(core.PaletteWarn)
	ColorBad        = tcell.GetColor(core.PaletteBad)
	ColorInfo       = tcell.GetColor(core.PaletteInfo)
	ColorAccent     = tcell.GetColor(core.PaletteAccent)
	ColorAccentAlt  = tcell.GetColor(core.PaletteAccentAlt)
	ColorSelection  = tcell.GetColor(core.PaletteSelection)
	// ColorMoreContrast 对应 tview.Styles.MoreContrastBackgroundColor，
	// 即输入框补全与下拉列表普通项的底色。低色深下它必须与 ColorText
	// 不同（tview 用 PrimaryTextColor 画下拉列表的选中项），否则选中项
	// 看不出来。真彩下它就是强调色，与 Text 天然不同。
	ColorMoreContrast = tcell.GetColor(core.PaletteAccent)
)

// ApplyTheme 应用默认（真彩色 / 256 色）主题。
// 必须在创建任何 tview 组件之前调用一次。
func ApplyTheme() {
	ApplyThemeForColors(1 << 24)
}

// ApplyThemeForColors 按终端的实际色深应用主题，并返回实际采用的档位名
// （"truecolor" / "low16" / "low8"），供日志与诊断使用。
//
// colors 直接取 tcell.Screen.Colors()：
//   - >= 256：使用低饱和十六进制调色板（256 色下调级到灰阶仍然可读）；
//   - 16    ：使用 ANSI 16 色板（有 lime/yellow/red/aqua/blue 等亮色）；
//   - <= 8  ：使用 ANSI 8 色板（只有基础 8 色，亮色不存在）。
//
// 8/16 色不能沿用十六进制的理由见 core/palette.go 里低色深色板上的注释：
// 降级会把边框与背景压成同一个 black，整个界面失去所有轮廓。
func ApplyThemeForColors(colors int) string {
	switch {
	case colors >= 256:
		applyTrueColorPalette()
		installNamedColors()
		installStyles()
		installBorders()
		return "truecolor"
	case colors >= 16:
		applyLowPalette(16)
		installNamedColors()
		installStyles()
		installBorders()
		return "low16"
	default:
		applyLowPalette(8)
		installNamedColors()
		installStyles()
		installBorders()
		return "low8"
	}
}

// applyTrueColorPalette 绑定十六进制调色板。
func applyTrueColorPalette() {
	ColorSurface = tcell.GetColor(core.PaletteSurface)
	ColorSurfaceAlt = tcell.GetColor(core.PaletteSurfaceAlt)
	ColorBorder = tcell.GetColor(core.PaletteBorder)
	ColorTitle = tcell.GetColor(core.PaletteTitle)
	ColorText = tcell.GetColor(core.PaletteText)
	ColorTextDim = tcell.GetColor(core.PaletteTextDim)
	ColorMuted = tcell.GetColor(core.PaletteMuted)
	ColorOK = tcell.GetColor(core.PaletteOK)
	ColorWarn = tcell.GetColor(core.PaletteWarn)
	ColorBad = tcell.GetColor(core.PaletteBad)
	ColorInfo = tcell.GetColor(core.PaletteInfo)
	ColorAccent = tcell.GetColor(core.PaletteAccent)
	ColorAccentAlt = tcell.GetColor(core.PaletteAccentAlt)
	ColorSelection = tcell.GetColor(core.PaletteSelection)
	ColorMoreContrast = tcell.GetColor(core.PaletteAccent)
}

// ansiColor 把 core.PaletteLow* 里的 ANSI 色名映射成 tcell 的 ANSI 常量。
//
// 不能用 tcell.GetColor(name)：它查的是可变的 tcell.ColorNames 表，而
// installNamedColors() 已经把 "gray"/"blue"/"yellow" 这些名字覆盖成了
// 调色板的十六进制值。真实启动顺序是「先 ApplyTheme() 兜底、再按色深
// 切换」，二次查表会拿到上一轮的 hex，使低色深档位完全失效（Border 仍
// 是 #565f89 而不是 ANSI gray）。这里直接走 tcell 的常量表，与
// ColorNames 的覆盖完全无关。
func ansiColor(name string) tcell.Color {
	switch name {
	case "black":
		return tcell.ColorBlack
	case "maroon":
		return tcell.ColorMaroon
	case "green":
		return tcell.ColorGreen
	case "olive":
		return tcell.ColorOlive
	case "navy":
		return tcell.ColorNavy
	case "purple":
		return tcell.ColorPurple
	case "teal":
		return tcell.ColorTeal
	case "silver":
		return tcell.ColorSilver
	case "gray":
		return tcell.ColorGray
	case "red":
		return tcell.ColorRed
	case "lime":
		return tcell.ColorLime
	case "yellow":
		return tcell.ColorYellow
	case "blue":
		return tcell.ColorBlue
	case "fuchsia":
		return tcell.ColorFuchsia
	case "aqua":
		return tcell.ColorAqua
	case "white":
		return tcell.ColorWhite
	}
	return tcell.ColorDefault
}

// applyLowPalette 绑定 8 或 16 色的 ANSI 调色板。
func applyLowPalette(colors int) {
	pick := func(low16, low8 string) tcell.Color {
		if colors >= 16 {
			return ansiColor(low16)
		}
		return ansiColor(low8)
	}
	ColorSurface = pick(core.PaletteLow16Surface, core.PaletteLow8Surface)
	ColorSurfaceAlt = pick(core.PaletteLow16SurfaceAlt, core.PaletteLow8SurfaceAlt)
	ColorBorder = pick(core.PaletteLow16Border, core.PaletteLow8Border)
	// 标题与正文同色：低色深下没有足够的层次感，标题靠加粗区分。
	ColorTitle = pick(core.PaletteLow16Text, core.PaletteLow8Text)
	ColorText = pick(core.PaletteLow16Text, core.PaletteLow8Text)
	ColorTextDim = pick(core.PaletteLow16TextDim, core.PaletteLow8TextDim)
	ColorMuted = pick(core.PaletteLow16Muted, core.PaletteLow8Muted)
	ColorOK = pick(core.PaletteLow16OK, core.PaletteLow8OK)
	ColorWarn = pick(core.PaletteLow16Warn, core.PaletteLow8Warn)
	ColorBad = pick(core.PaletteLow16Bad, core.PaletteLow8Bad)
	ColorInfo = pick(core.PaletteLow16Info, core.PaletteLow8Info)
	ColorAccent = pick(core.PaletteLow16Accent, core.PaletteLow8Accent)
	ColorAccentAlt = pick(core.PaletteLow16AccentAlt, core.PaletteLow8AccentAlt)
	ColorSelection = pick(core.PaletteLow16Selection, core.PaletteLow8Selection)
	ColorMoreContrast = pick(core.PaletteLow16MoreContrast, core.PaletteLow8MoreContrast)
}

// installNamedColors 把基础色名重定向到调色板。
//
// 只覆盖实际被用到的名字：green/yellow/red/gray/blue/white/black。
// 其余 W3C 色名保持 tcell 原值，避免影响本程序之外的语义。
// 额外注册语义别名（ok/warn/bad/muted/info/accent/surface/border），
// 供新代码直接使用 `[accent]` 而不是记具体色名。
func installNamedColors() {
	tcell.ColorNames["green"] = ColorOK
	tcell.ColorNames["yellow"] = ColorWarn
	tcell.ColorNames["red"] = ColorBad
	tcell.ColorNames["gray"] = ColorMuted
	// blue 同时承担"信息数值"和"选中/焦点强调"两种语义，
	// 这里取强调色：选中态比流量数字更显眼，且强调色本身也是可读的蓝。
	tcell.ColorNames["blue"] = ColorAccent
	tcell.ColorNames["white"] = ColorTitle
	tcell.ColorNames["black"] = ColorSurface

	// 语义别名。
	tcell.ColorNames["ok"] = ColorOK
	tcell.ColorNames["warn"] = ColorWarn
	tcell.ColorNames["bad"] = ColorBad
	tcell.ColorNames["muted"] = ColorMuted
	tcell.ColorNames["info"] = ColorInfo
	tcell.ColorNames["accent"] = ColorAccent
	tcell.ColorNames["accentalt"] = ColorAccentAlt
	tcell.ColorNames["surface"] = ColorSurface
	tcell.ColorNames["surfacealt"] = ColorSurfaceAlt
	tcell.ColorNames["border"] = ColorBorder
	tcell.ColorNames["textdim"] = ColorTextDim
}

// installStyles 覆盖 tview 的全局主题。
func installStyles() {
	tview.Styles.PrimitiveBackgroundColor = ColorSurface
	// 按钮/输入框/下拉框的背景。刻意用低对比的选中底色，
	// 而不是默认的高饱和蓝，让控件"融进"深色界面。
	tview.Styles.ContrastBackgroundColor = ColorSelection
	// MoreContrastBackgroundColor 有两个用途：
	//   - 输入框自动补全的选中项底色（前景取 PrimitiveBackgroundColor）；
	//   - 下拉框展开列表的普通项底色（选中项底色取 PrimaryTextColor）。
	// 第二项要求它与 PrimaryTextColor 必须不同，否则下拉框里"选中项"和
	// "普通项"看起来一模一样；同时它上面画的是 PrimitiveBackgroundColor
	// （黑），所以也不能太暗。低色深下用独立槽位 ColorMoreContrast。
	tview.Styles.MoreContrastBackgroundColor = ColorMoreContrast
	tview.Styles.BorderColor = ColorBorder
	tview.Styles.TitleColor = ColorTitle
	tview.Styles.GraphicsColor = ColorAccentAlt
	tview.Styles.PrimaryTextColor = ColorText
	tview.Styles.SecondaryTextColor = ColorTextDim
	tview.Styles.TertiaryTextColor = ColorMuted
	// InverseTextColor 是"画在 PrimaryTextColor 背景上的文字"，
	// 即获得焦点时按钮的高亮反色。
	//
	// 真彩色下取背景色（深底 + 亮字反色）。低色深下背景与文字都是 black，
	// 再取 ColorSurface 会让"焦点按钮的文字"与背景同色而不可见，
	// 因此低色深改用 ColorText 作为反色。
	tview.Styles.InverseTextColor = inverseTextColor()
	tview.Styles.ContrastSecondaryTextColor = ColorMuted
}

// OnColor 返回画在给定背景色上的文字颜色。
//
// 真彩色下调色板整体偏暗，强调色背景（蓝/紫）上压深色字（ColorSurface）
// 是原设计。但低色深（尤其 8 色）里 AccentAlt 是 ANSI purple（#800080），
// 黑字压在上面只有 2.2:1——能看见却难读。这里按背景亮度挑一个更清楚的前景：
// 背景够亮就用深色字，背景偏暗就换成白色。
func OnColor(bg tcell.Color) tcell.Color {
	if isBright(bg) {
		return ColorSurface
	}
	return ColorText
}

// isBright 用感知亮度判断一个颜色是否适合配深色文字。
//
// 阈值取在 sRGB 相对亮度 0.25 附近：ANSI silver(0.50) / aqua(0.79) /
// lime(0.71) / yellow(0.93) 都算亮；purple(0.07) / blue(0.07) /
// navy(0.02) 算暗。真彩的 #7aa2f7(0.38) 与 #bb9af7(0.40) 也算亮，
// 因此真彩色下行为与原来一致（仍用 ColorSurface 深色字）。
func isBright(c tcell.Color) bool {
	r, g, b := c.RGB()
	lin := func(v int32) float64 {
		x := float64(v) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	lum := 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
	return lum >= 0.25
}

// inverseTextColor 返回"画在强调色背景上的文字"颜色。
//
// 真彩色下取背景色（深底 + 亮字反色）。低色深下调色板可能让背景与正文
// 同色（8 色时 Accent 与 Text 都是 silver），此时再用 ColorSurface 画字，
// 会与强调色背景融为一体；因此当 Surface 与 Accent 已经非常接近时，
// 改用 ColorText 保证可见。
func inverseTextColor() tcell.Color {
	if closeColor(ColorSurface, ColorAccent) {
		return ColorText
	}
	return ColorSurface
}

// closeColor 判断两个颜色在降级后是否几乎无法区分（同槽位或 RGB 距离很小）。
func closeColor(a, b tcell.Color) bool {
	if a == b {
		return true
	}
	ar, ag, ab := a.RGB()
	br, bg, bb := b.RGB()
	dr, dg, db := int(ar)-int(br), int(ag)-int(bg), int(ab)-int(bb)
	return dr*dr+dg*dg+db*db < 64*64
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
