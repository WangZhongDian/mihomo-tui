package ui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui"
)

// 主题必须在启动时把基础色名重定向到语义色板：
// 否则 Go 里的 `[green]` 拼串和 i18n YAML 里的 `[green]` 会各自显示成
// 终端自带的 16 色，配色无法统一。
func TestApplyThemeRemapsNamedColors(t *testing.T) {
	original := map[string]tcell.Color{}
	for _, name := range []string{"green", "yellow", "red", "gray", "blue", "white", "black"} {
		original[name] = tcell.ColorNames[name]
	}
	t.Cleanup(func() {
		for name, color := range original {
			tcell.ColorNames[name] = color
		}
	})

	applyTheme()

	cases := map[string]string{
		"green":  mihomotui.PaletteOK,
		"yellow": mihomotui.PaletteWarn,
		"red":    mihomotui.PaletteBad,
		"gray":   mihomotui.PaletteMuted,
		"blue":   mihomotui.PaletteAccent,
		"white":  mihomotui.PaletteTitle,
		"black":  mihomotui.PaletteSurface,
	}
	for name, wantHex := range cases {
		got := tcell.GetColor(name)
		if got.Hex() != tcell.GetColor(wantHex).Hex() {
			t.Errorf("%s 未映射到调色板: got %06x want %s", name, got.Hex(), wantHex)
		}
	}
}

// 语义别名必须可用，新代码才能写 [accent] 而不是记具体色名。
func TestApplyThemeRegistersSemanticAliases(t *testing.T) {
	applyTheme()
	for _, name := range []string{"ok", "warn", "bad", "muted", "info", "accent", "accentalt", "surface", "surfacealt", "border", "textdim"} {
		if _, ok := tcell.ColorNames[name]; !ok {
			t.Errorf("语义色别名 %q 未注册", name)
		}
	}
}

// 主题颜色必须真的渲染进终端：模拟屏幕取回单元格样式，
// 确认 [green] 不再等于终端自带的 16 色绿。
func TestThemedTextRendersPaletteColor(t *testing.T) {
	applyTheme()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatalf("init simulation screen: %v", err)
	}
	defer screen.Fini()
	screen.SetSize(20, 1)

	tv := tview.NewTextView().SetDynamicColors(true).SetText("[green]X[-]")
	tv.SetRect(0, 0, 20, 1)
	tv.Draw(screen)
	screen.Show()

	cells, _, _ := screen.GetContents()
	style := cells[0].Style
	fg, _, _ := style.Decompose()
	if fg.Hex() != tcell.GetColor(mihomotui.PaletteOK).Hex() {
		t.Fatalf("渲染出的绿色 %06x 不是调色板 OK 色", fg.Hex())
	}
}

// 圆角边框只替换非焦点字符；焦点字符必须保持 tview 默认双线，
// 否则界面上将无法区分焦点位置。
func TestApplyThemeRoundedBordersKeepFocusVariant(t *testing.T) {
	originalNonFocus := tview.Borders
	originalFocus := [6]rune{
		tview.Borders.HorizontalFocus, tview.Borders.VerticalFocus,
		tview.Borders.TopLeftFocus, tview.Borders.TopRightFocus,
		tview.Borders.BottomLeftFocus, tview.Borders.BottomRightFocus,
	}
	t.Cleanup(func() {
		tview.Borders = originalNonFocus
		tview.Borders.HorizontalFocus = originalFocus[0]
		tview.Borders.VerticalFocus = originalFocus[1]
		tview.Borders.TopLeftFocus = originalFocus[2]
		tview.Borders.TopRightFocus = originalFocus[3]
		tview.Borders.BottomLeftFocus = originalFocus[4]
		tview.Borders.BottomRightFocus = originalFocus[5]
	})

	applyTheme()

	if tview.Borders.TopLeft != tview.BoxDrawingsLightArcDownAndRight {
		t.Errorf("左上角未改成圆角: %q", tview.Borders.TopLeft)
	}
	if tview.Borders.TopRight != tview.BoxDrawingsLightArcDownAndLeft {
		t.Errorf("右上角未改成圆角: %q", tview.Borders.TopRight)
	}
	if tview.Borders.BottomLeft != tview.BoxDrawingsLightArcUpAndRight {
		t.Errorf("左下角未改成圆角: %q", tview.Borders.BottomLeft)
	}
	if tview.Borders.BottomRight != tview.BoxDrawingsLightArcUpAndLeft {
		t.Errorf("右下角未改成圆角: %q", tview.Borders.BottomRight)
	}
	// 焦点变体不应被改动。
	if tview.Borders.TopLeftFocus != originalFocus[2] {
		t.Errorf("焦点边框被误改: %q", tview.Borders.TopLeftFocus)
	}
}

// 主题文本里不能把颜色标签当字面量画出来（[#rrggbb] 被转义会暴露给用户）。
func TestThemedTextDoesNotLeakTagLiterals(t *testing.T) {
	applyTheme()
	text := renderText(t, "["+mihomotui.ColorOK+"]正常[-]", 20, 1)
	if strings.Contains(strings.Join(text, ""), "[#") {
		t.Fatalf("颜色标签被当成字面量输出: %q", text)
	}
	if !strings.Contains(strings.Join(text, ""), "正常") {
		t.Fatalf("正常文本被吞掉: %q", text)
	}
}
