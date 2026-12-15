package kit

import (
	"math"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/core"
)

// ansiPalette 构造 n 色终端里 tcell 实际会用的调色板，用于复现降级行为。
func ansiPalette(n int) []tcell.Color {
	pal := make([]tcell.Color, n)
	for i := 0; i < n; i++ {
		pal[i] = tcell.Color(i) | tcell.ColorValid
	}
	return pal
}

// 8/16 色终端下，边框色必须与背景色可区分。
//
// 这是 Web 终端外观异常的直接原因：真彩色调色板里的
// #2d3646（边框）与 #161a23（背景）在 8 色终端下都被塞进 black 槽位，
// 于是所有卡片轮廓、分隔线一起消失，界面只剩文字散落在黑底上。
func TestLowColorKeepsBorderVisible(t *testing.T) {
	restore := snapshotPalette()
	t.Cleanup(restore)

	for _, colors := range []int{8, 16} {
		ApplyThemeForColors(colors)
		pal := ansiPalette(colors)
		bg := tcell.FindColor(ColorSurface, pal)
		border := tcell.FindColor(ColorBorder, pal)
		if bg == border {
			t.Errorf("%d 色：边框与背景降级成同一色 %v，边框会完全消失", colors, bg)
		}
	}
}

// 低色深下正文与背景也必须可区分，否则文字读不出来。
func TestLowColorKeepsTextVisible(t *testing.T) {
	restore := snapshotPalette()
	t.Cleanup(restore)

	for _, colors := range []int{8, 16} {
		ApplyThemeForColors(colors)
		pal := ansiPalette(colors)
		if tcell.FindColor(ColorText, pal) == tcell.FindColor(ColorSurface, pal) {
			t.Errorf("%d 色：正文与背景同色", colors)
		}
	}
}

// 焦点按钮是"强调色底 + 反色字"，两者降级后不能撞在一起，
// 否则按钮会变成一块没有文字的色块。
func TestLowColorFocusButtonTextReadable(t *testing.T) {
	restore := snapshotPalette()
	t.Cleanup(restore)

	for _, colors := range []int{8, 16} {
		ApplyThemeForColors(colors)
		pal := ansiPalette(colors)
		fg := tcell.FindColor(inverseTextColor(), pal)
		bg := tcell.FindColor(ColorAccent, pal)
		if fg == bg {
			t.Errorf("%d 色：焦点按钮的文字与底色同为 %v，按钮文字不可见", colors, fg)
		}
	}
}

// 状态色必须彼此可区分：正常/警告/错误三项撞色的话，用户无法从颜色
// 判断状态（8 色里没有亮红/亮黄，需要显式选各不相同的槽位）。
func TestLowColorStatusColorsDistinct(t *testing.T) {
	restore := snapshotPalette()
	t.Cleanup(restore)

	for _, colors := range []int{8, 16} {
		ApplyThemeForColors(colors)
		pal := ansiPalette(colors)
		ok := tcell.FindColor(ColorOK, pal)
		warn := tcell.FindColor(ColorWarn, pal)
		bad := tcell.FindColor(ColorBad, pal)
		if ok == warn {
			t.Errorf("%d 色：正常色与警告色相同 %v", colors, ok)
		}
		if bad == ok || bad == warn {
			t.Errorf("%d 色：错误色与其它状态色相同 %v", colors, bad)
		}
	}
}

// 真彩色档位必须回到十六进制调色板（不能残留上一档的 ANSI 值）。
func TestTrueColorPaletteRestoresHexColors(t *testing.T) {
	restore := snapshotPalette()
	t.Cleanup(restore)

	ApplyThemeForColors(8)
	ApplyThemeForColors(1 << 24)

	if ColorBorder.Hex() != tcell.GetColor(core.PaletteBorder).Hex() {
		t.Fatalf("真彩色档位未恢复 hex 边框色: %06x", ColorBorder.Hex())
	}
	if ColorAccent.Hex() != tcell.GetColor(core.PaletteAccent).Hex() {
		t.Fatalf("真彩色档位未恢复 hex 强调色: %06x", ColorAccent.Hex())
	}
}

// 档位名要能反映实际分支，便于日志排查。
func TestApplyThemeForColorsReportsTier(t *testing.T) {
	restore := snapshotPalette()
	t.Cleanup(restore)

	cases := []struct {
		colors int
		want   string
	}{
		{8, "low8"},
		{16, "low16"},
		{256, "truecolor"},
		{1 << 24, "truecolor"},
	}
	for _, c := range cases {
		if got := ApplyThemeForColors(c.colors); got != c.want {
			t.Errorf("colors=%d 档位=%q want %q", c.colors, got, c.want)
		}
	}
}

// snapshotPalette 保存并在稍后恢复全局调色板与 tview 样式，
// 避免按色深应用主题的测试污染后续测试。
func snapshotPalette() func() {
	prev := struct {
		surface, surfaceAlt, border, title, text, textDim tcell.Color
		muted, ok, warn, bad, info, accent, accentAlt     tcell.Color
		selection                                         tcell.Color

		named map[string]tcell.Color

		bg, contrast, moreContrast, inverse tcell.Color
	}{
		surface: ColorSurface, surfaceAlt: ColorSurfaceAlt, border: ColorBorder,
		title: ColorTitle, text: ColorText, textDim: ColorTextDim,
		muted: ColorMuted, ok: ColorOK, warn: ColorWarn, bad: ColorBad,
		info: ColorInfo, accent: ColorAccent, accentAlt: ColorAccentAlt,
		selection: ColorSelection, moreContrast: ColorMoreContrast, named: map[string]tcell.Color{},
	}
	for _, name := range []string{"green", "yellow", "red", "gray", "blue", "white", "black",
		"ok", "warn", "bad", "muted", "info", "accent", "accentalt", "surface", "surfacealt", "border", "textdim"} {
		prev.named[name] = tcell.ColorNames[name]
	}
	// tview.Styles 的字段无法整体快照（是结构体），逐个存关键项。
	prev.bg = tview.Styles.PrimitiveBackgroundColor
	prev.contrast = tview.Styles.ContrastBackgroundColor
	prev.moreContrast = tview.Styles.MoreContrastBackgroundColor
	prev.inverse = tview.Styles.InverseTextColor

	return func() {
		ColorSurface, ColorSurfaceAlt, ColorBorder = prev.surface, prev.surfaceAlt, prev.border
		ColorTitle, ColorText, ColorTextDim = prev.title, prev.text, prev.textDim
		ColorMuted, ColorOK, ColorWarn, ColorBad = prev.muted, prev.ok, prev.warn, prev.bad
		ColorInfo, ColorAccent, ColorAccentAlt = prev.info, prev.accent, prev.accentAlt
		ColorSelection = prev.selection
		ColorMoreContrast = prev.moreContrast
		for name, color := range prev.named {
			tcell.ColorNames[name] = color
		}
		tview.Styles.PrimitiveBackgroundColor = prev.bg
		tview.Styles.ContrastBackgroundColor = prev.contrast
		tview.Styles.MoreContrastBackgroundColor = prev.moreContrast
		tview.Styles.InverseTextColor = prev.inverse
	}
}

// 真实启动顺序：Run() 先 ApplyTheme() 兜底，再按探测到的色深切换。
//
// 这会踩一个隐蔽的坑：installNamedColors() 把 tcell.ColorNames 里的
// "gray"/"blue"/"yellow" 等覆盖成了调色板 hex，之后若用
// tcell.GetColor("gray") 取 ANSI 色，拿到的是上一轮的 hex 而不是 ANSI 槽位，
// 低色深档位整个失效（16 色下 Border 仍是 #565f89）。
// 因此低色深必须走 tcell 的 ANSI 常量（ansiColor），不能查 ColorNames。
func TestLowPaletteSurvivesApplyThemeFirst(t *testing.T) {
	restore := snapshotPalette()
	t.Cleanup(restore)

	ApplyTheme() // 第一步：真彩兜底
	ApplyThemeForColors(16)
	if ColorBorder != tcell.ColorGray {
		t.Errorf("16 色 Border = %v，应为 ANSI gray（说明二次查表拿到了 hex）", ColorBorder)
	}
	// 16 色 Accent 取 aqua 而不是 blue：ANSI blue(#0000ff) 太暗，
	// 黑字压在上面只有 2.4:1、蓝字压在 navy 选中底上只有 1.9:1。
	if ColorAccent != tcell.ColorAqua {
		t.Errorf("16 色 Accent = %v，应为 ANSI aqua", ColorAccent)
	}
	if ColorInfo != tcell.ColorTeal {
		t.Errorf("16 色 Info = %v，应为 ANSI teal（避免与 Accent 撞色）", ColorInfo)
	}
	if ColorWarn != tcell.ColorYellow {
		t.Errorf("16 色 Warn = %v，应为 ANSI yellow", ColorWarn)
	}

	ApplyTheme() // 再兜底一次
	ApplyThemeForColors(8)
	if ColorBorder != tcell.ColorTeal {
		t.Errorf("8 色 Border = %v，应为 ANSI teal", ColorBorder)
	}
	if ColorAccent != tcell.ColorSilver {
		t.Errorf("8 色 Accent = %v，应为 ANSI silver", ColorAccent)
	}
}

// 8 色下 Border 与 Accent 不能撞色。
//
// 这两个颜色有实际冲突的用途：
//   - 滚动条轨道用 ColorBorder、滑块用 ColorAccent —— 同色则滑块消失；
//   - 普通边框用 ColorBorder、焦点边框用 ColorAccent —— 同色则焦点不可见。
func TestLow8BorderDistinctFromAccent(t *testing.T) {
	restore := snapshotPalette()
	t.Cleanup(restore)

	ApplyThemeForColors(8)
	if ColorBorder == ColorAccent {
		t.Fatalf("8 色 Border 与 Accent 同为 %v：滚动条滑块与焦点边框都会消失", ColorBorder)
	}
}

// 8 色下焦点按钮（强调底 + 反色字）的文字必须可见。
func TestLow8FocusButtonContrast(t *testing.T) {
	restore := snapshotPalette()
	t.Cleanup(restore)

	ApplyThemeForColors(8)
	if inverseTextColor() == ColorAccent {
		t.Fatalf("8 色下反色字与强调底色相同 (%v)，焦点按钮变成无字色块", ColorAccent)
	}
}

// tview 内置控件实际会用的「前景/背景」配对，逐一在 8/16 色下验证可区分。
//
// 这些颜色不经过我们的 widget 层，而是由 tview.Styles 直接决定，
// 单靠"边框可见"的检查覆盖不到（例如下拉框展开列表的选中项）。
func TestTviewStylePairsAtLowColors(t *testing.T) {
	restore := snapshotPalette()
	t.Cleanup(restore)

	for _, colors := range []int{8, 16} {
		ApplyThemeForColors(colors)
		pal := ansiPalette(colors)
		s := tview.Styles
		pairs := []struct {
			name   string
			fg, bg tcell.Color
		}{
			{"正文/Primitive", s.PrimaryTextColor, s.PrimitiveBackgroundColor},
			{"占位符/Primitive(TextArea)", s.TertiaryTextColor, s.PrimitiveBackgroundColor},
			{"快捷键/Primitive(List)", s.SecondaryTextColor, s.PrimitiveBackgroundColor},
			{"边框/Primitive", s.BorderColor, s.PrimitiveBackgroundColor},
			{"标题/Primitive", s.TitleColor, s.PrimitiveBackgroundColor},
			{"输入文字/Contrast", s.PrimaryTextColor, s.ContrastBackgroundColor},
			{"占位符/Contrast(InputField)", s.ContrastSecondaryTextColor, s.ContrastBackgroundColor},
			{"补全主项/MoreContrast", s.PrimitiveBackgroundColor, s.MoreContrastBackgroundColor},
			{"下拉普通项/MoreContrast", s.PrimitiveBackgroundColor, s.MoreContrastBackgroundColor},
			{"焦点输入/反色", s.ContrastBackgroundColor, s.PrimaryTextColor},
			{"按钮激活/Inverse", s.InverseTextColor, s.PrimaryTextColor},
			{"List选中/Primary", s.PrimitiveBackgroundColor, s.PrimaryTextColor},
			{"禁用按钮/Contrast", s.ContrastSecondaryTextColor, s.ContrastBackgroundColor},
		}
		for _, p := range pairs {
			fg := tcell.FindColor(p.fg, pal)
			bg := tcell.FindColor(p.bg, pal)
			if fg == bg {
				t.Errorf("%d 色: %s 前景与背景同色 (%v)", colors, p.name, fg)
			}
		}
		// 选中 vs 普通：List / 下拉列表
		if tcell.FindColor(s.PrimaryTextColor, pal) == tcell.FindColor(s.PrimitiveBackgroundColor, pal) {
			t.Errorf("%d 色: List 选中项底色与普通项底色相同", colors)
		}
		if tcell.FindColor(s.PrimaryTextColor, pal) == tcell.FindColor(s.MoreContrastBackgroundColor, pal) {
			t.Errorf("%d 色: 下拉列表选中项与普通项底色相同", colors)
		}
	}
}

// contrastRatio 计算 WCAG 相对亮度对比度。
func contrastRatio(a, b tcell.Color) float64 {
	lum := func(c tcell.Color) float64 {
		r, g, bl := c.RGB()
		lin := func(v int32) float64 {
			x := float64(v) / 255
			if x <= 0.03928 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(bl)
	}
	la, lb := lum(a), lum(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// 强调色底上的文字必须够亮/够暗到能读。
//
// 起因：16 色下 Accent 曾用 ANSI blue(#0000ff)，黑字压在上面只有 2.4:1、
// 蓝字压在 navy 选中底上只有 1.9:1，按钮与 Tab 的选中态几乎读不出来；
// 8 色下按下态是 ANSI purple(#800080) 配黑字，只有 2.2:1。
//
// 两道防线：
//  1. 16 色 Accent 改用 aqua（16 色里最亮的蓝系）；
//  2. 文字颜色统一走 kit.OnColor(bg) 按亮度挑选，而不是无脑用深色。
func TestAccentBackgroundTextContrastAtLowColors(t *testing.T) {
	restore := snapshotPalette()
	t.Cleanup(restore)

	for _, colors := range []int{8, 16} {
		ApplyThemeForColors(colors)
		pal := ansiPalette(colors)
		backgrounds := []struct {
			name string
			bg   tcell.Color
		}{
			{"Accent(焦点/导航选中)", ColorAccent},
			{"AccentAlt(按下态)", ColorAccentAlt},
			{"Selection(选中/弹窗底)", ColorSelection},
		}
		for _, b := range backgrounds {
			fg := tcell.FindColor(OnColor(b.bg), pal)
			bg := tcell.FindColor(b.bg, pal)
			if r := contrastRatio(fg, bg); r < 3.0 {
				t.Errorf("%d 色: %s 上文字对比度 %.2f < 3.0（fg=%v bg=%v）",
					colors, b.name, r, fg, bg)
			}
		}
		// 选中按钮（Accent 字 on Selection 底）同样要够读。
		if r := contrastRatio(tcell.FindColor(ColorAccent, pal), tcell.FindColor(ColorSelection, pal)); r < 3.0 {
			t.Errorf("%d 色: 选中按钮文字对比度 %.2f < 3.0", colors, r)
		}
	}

	// 真彩色下 OnColor 行为不变：强调色够亮，仍配深色字。
	ApplyThemeForColors(1 << 24)
	if OnColor(ColorAccent) != ColorSurface {
		t.Errorf("真彩下 OnColor(Accent) 应为 ColorSurface，实际 %v", OnColor(ColorAccent))
	}
	if OnColor(ColorAccentAlt) != ColorSurface {
		t.Errorf("真彩下 OnColor(AccentAlt) 应为 ColorSurface，实际 %v", OnColor(ColorAccentAlt))
	}
}
