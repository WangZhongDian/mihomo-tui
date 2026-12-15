package widget

import (
	"testing"

	"github.com/rivo/tview"
	"mihomotui/mihomotui/ui/kit"
)

// 下拉框展开列表里「选中项」与「普通项」在低色深下必须可区分。
//
// tview 的 DropDown 内部 List 用 MoreContrastBackgroundColor 画普通项、
// PrimaryTextColor 画选中项。真彩下 Accent(#7aa2f7) 与 Text(#c0caf5) 不同，
// 但 8 色下两者都降到 silver，选中项就完全看不出来了。
func TestDropdownListSelectionDistinctAtLowColors(t *testing.T) {
	useTestTheme(t)
	t.Cleanup(func() { kit.ApplyThemeForColors(1 << 24) })

	for _, colors := range []int{8, 16, 256} {
		kit.ApplyThemeForColors(colors)
		pal := lowPalette(colors)
		normalBG := degrade(tview.Styles.MoreContrastBackgroundColor, pal)
		selBG := degrade(tview.Styles.PrimaryTextColor, pal)
		if normalBG == selBG {
			t.Errorf("%d 色: 下拉列表普通项与选中项底色相同 (%v)，选中项不可辨", colors, normalBG)
		}
	}
	// 真彩色：不需要降级，直接比较原值。
	kit.ApplyThemeForColors(1 << 24)
	if tview.Styles.MoreContrastBackgroundColor == tview.Styles.PrimaryTextColor {
		t.Errorf("真彩: 下拉列表普通项与选中项底色相同")
	}
}
