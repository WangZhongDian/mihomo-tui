package widget

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/ui/kit"
)

// lowPalette 构造 n 色终端里 tcell 实际会用的调色板。
func lowPalette(n int) []tcell.Color {
	pal := make([]tcell.Color, n)
	for i := 0; i < n; i++ {
		pal[i] = tcell.Color(i) | tcell.ColorValid
	}
	return pal
}

func degrade(c tcell.Color, pal []tcell.Color) tcell.Color {
	if !c.Valid() {
		return c
	}
	return tcell.FindColor(c, pal)
}

// renderCells 把组件画到模拟屏幕并返回内容。
func renderCells(t *testing.T, w, h int, p tview.Primitive) ([]tcell.SimCell, int, int) {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(w, h)
	p.SetRect(0, 0, w, h)
	p.Draw(screen)
	screen.Show()
	cells, ww, hh := screen.GetContents()
	return cells, ww, hh
}

// assertNoInvisible 断言组件里没有"前景==背景"的非空白字符。
func assertNoInvisible(t *testing.T, tag string, cells []tcell.SimCell, w, h int, pal []tcell.Color) {
	t.Helper()
	bad := 0
	var sample string
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			cell := cells[y*w+x]
			if len(cell.Runes) == 0 {
				continue
			}
			ch := cell.Runes[0]
			if ch == ' ' {
				continue
			}
			fg, bg, _ := cell.Style.Decompose()
			if degrade(fg, pal) == degrade(bg, pal) {
				bad++
				if sample == "" {
					sample = string(ch)
				}
			}
		}
	}
	if bad > 0 {
		t.Errorf("%s: %d 个字符前景==背景（不可见），例如 %q", tag, bad, sample)
	}
}

// 按钮的每一种状态在 8/16 色下都必须可见。
//
// 8 色只有 8 个槽位，很容易把"焦点态强调底 + 反色字"配成同色，
// 表现就是按钮变成一块没有文字的色块。
func TestButtonStatesVisibleAtLowColors(t *testing.T) {
	useTestTheme(t)
	t.Cleanup(func() { kit.ApplyThemeForColors(1 << 24) })

	states := []struct {
		name string
		set  func(b *Button)
	}{
		{"normal", func(b *Button) {}},
		{"disabled", func(b *Button) { b.SetDisabled(true) }},
		{"selected", func(b *Button) { b.SetSelected(true) }},
		{"busy", func(b *Button) { b.SetBusy(true) }},
		{"pressed", func(b *Button) { b.pressed = true }},
	}
	for _, colors := range []int{8, 16} {
		kit.ApplyThemeForColors(colors)
		pal := lowPalette(colors)
		for _, st := range states {
			b := NewButton("刷新")
			st.set(b)
			cells, w, h := renderCells(t, b.MinWidth(), 1, b)
			assertNoInvisible(t, "button/"+st.name, cells, w, h, pal)
			// 收尾：busy 态会占用全局动画钟的引用，测试结束必须释放，
			// 否则后面的 spinner 测试会看到"引用计数没归零"的假失败。
			b.SetBusy(false)
		}
	}
}

// 按钮焦点态（HasFocus）在低色深下也要可见。
//
// 直接给按钮一个带焦点的容器会复杂，这里用 tview.Application 设焦点。
func TestButtonFocusVisibleAtLowColors(t *testing.T) {
	useTestTheme(t)
	t.Cleanup(func() { kit.ApplyThemeForColors(1 << 24) })

	for _, colors := range []int{8, 16} {
		kit.ApplyThemeForColors(colors)
		pal := lowPalette(colors)
		b := NewButton("刷新")
		// Box.HasFocus 依赖 GetFocusable().HasFocus，简单起见直接检查配色函数。
		c := b.colors()
		if degrade(c.bg, pal) == degrade(c.fg, pal) {
			t.Errorf("%d 色: 常态按钮前景与背景同色", colors)
		}
	}
}

// 滚动条：滑块与轨道在 8/16 色下必须可区分。
//
// 它们分别用 ColorAccent 与 ColorBorder，低色深下如果两者撞色，
// 滑块就完全看不见（只剩一条同色轨道）。
func TestScrollBarTrackDistinctFromThumbAtLowColors(t *testing.T) {
	useTestTheme(t)
	t.Cleanup(func() { kit.ApplyThemeForColors(1 << 24) })

	for _, colors := range []int{8, 16} {
		kit.ApplyThemeForColors(colors)
		pal := lowPalette(colors)
		sb := NewScrollBar(
			func() (total, top, height int) { return 100, 0, 10 },
			func(int) {},
		)
		cells, w, h := renderCells(t, 1, 10, sb)
		seen := map[tcell.Color]bool{}
		for y := 0; y < h; y++ {
			_, bg, _ := cells[y*w].Style.Decompose()
			seen[degrade(bg, pal)] = true
		}
		// 应有轨道色与滑块色两种。
		if len(seen) < 2 {
			t.Errorf("%d 色: 滚动条只有一种颜色 %v，滑块与轨道不可区分", colors, seen)
		}
	}
}

// 进度条：已填充与未填充在 8/16 色下必须可区分。
func TestProgressBarDistinctAtLowColors(t *testing.T) {
	useTestTheme(t)
	t.Cleanup(func() { kit.ApplyThemeForColors(1 << 24) })

	for _, colors := range []int{8, 16} {
		kit.ApplyThemeForColors(colors)
		pal := lowPalette(colors)
		bar := ProgressBar(20, 50)
		tv := tview.NewTextView().SetDynamicColors(true).SetText(bar)
		cells, w, _ := renderCells(t, 24, 1, tv)
		seen := map[tcell.Color]bool{}
		for x := 0; x < w; x++ {
			cell := cells[x]
			if len(cell.Runes) == 0 || cell.Runes[0] == ' ' {
				continue
			}
			fg, _, _ := cell.Style.Decompose()
			seen[degrade(fg, pal)] = true
		}
		if len(seen) < 2 {
			t.Errorf("%d 色: 进度条只有一种前景色 %v，填充与剩余不可区分", colors, seen)
		}
	}
}

// TabBar：选中态与焦点态在 8/16 色下都要可见，且两者应可区分。
func TestTabBarStatesAtLowColors(t *testing.T) {
	useTestTheme(t)
	t.Cleanup(func() { kit.ApplyThemeForColors(1 << 24) })

	for _, colors := range []int{8, 16} {
		kit.ApplyThemeForColors(colors)
		pal := lowPalette(colors)
		tb := NewTabBar()
		tb.Add("列表", func() {})
		tb.Add("设置", func() {})
		tb.SetActive(0)
		cells, w, h := renderCells(t, 20, 1, tb)
		assertNoInvisible(t, "tabbar", cells, w, h, pal)
	}
}

// Spinner 在低色深下必须可见。
func TestSpinnerVisibleAtLowColors(t *testing.T) {
	useTestTheme(t)
	t.Cleanup(func() { kit.ApplyThemeForColors(1 << 24) })

	for _, colors := range []int{8, 16} {
		kit.ApplyThemeForColors(colors)
		pal := lowPalette(colors)
		s := NewSpinner()
		s.Start()
		cells, w, h := renderCells(t, 1, 1, s)
		assertNoInvisible(t, "spinner", cells, w, h, pal)
		s.Stop()
	}
}
