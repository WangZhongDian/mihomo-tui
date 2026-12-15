package widget

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/ui/kit"
)

// tview 内置控件（Modal/Form/Dropdown/InputField/Checkbox/List/Table）的
// 配色来自 tview.Styles，不经过我们的 widget 层。低色深下这些颜色对
// （如 ContrastBackgroundColor 配 ContrastSecondaryTextColor）也可能撞色。
//
// 这里对它们做同样的"前景 != 背景"扫描，把 tview.Styles 的所有颜色对都覆盖到。
func TestTviewBuiltinsVisibleAtLowColors(t *testing.T) {
	useTestTheme(t)
	t.Cleanup(func() { kit.ApplyThemeForColors(1 << 24) })

	builders := []struct {
		name string
		make func() tview.Primitive
	}{
		{"inputfield", func() tview.Primitive {
			return tview.NewInputField().SetLabel("URL: ").SetText("https://example.com/sub")
		}},
		{"inputfield-placeholder", func() tview.Primitive {
			return tview.NewInputField().SetLabel("URL: ").SetPlaceholder("输入订阅链接")
		}},
		{"dropdown", func() tview.Primitive {
			dd := tview.NewDropDown().SetLabel("模式: ").SetOptions([]string{"规则", "全局"}, nil)
			dd.SetCurrentOption(0)
			return dd
		}},
		{"checkbox", func() tview.Primitive {
			cb := tview.NewCheckbox().SetLabel("自动滚到底部").SetChecked(true)
			return cb
		}},
		{"table", func() tview.Primitive {
			tbl := tview.NewTable().SetSelectable(true, false)
			tbl.SetCell(0, 0, tview.NewTableCell("行一").SetSelectedStyle(tcell.StyleDefault.Foreground(kit.ColorSurface).Background(kit.ColorAccent)))
			tbl.SetCell(1, 0, tview.NewTableCell("行二"))
			tbl.Select(0, 0)
			return tbl
		}},
		{"list", func() tview.Primitive {
			l := tview.NewList().AddItem("条目一", "", 0, nil).AddItem("条目二", "", 0, nil)
			l.SetCurrentItem(0)
			return l
		}},
		{"modal", func() tview.Primitive {
			return NewModal().SetText("确认删除？").AddButtons([]string{"删除", "取消"})
		}},
		{"form", func() tview.Primitive {
			f := NewForm()
			f.AddInputField("名称", "demo", 20, nil, nil)
			f.AddButton("保存", func() {})
			return f
		}},
		{"textarea", func() tview.Primitive {
			return tview.NewTextArea().SetPlaceholder("粘贴内容")
		}},
	}

	for _, colors := range []int{8, 16} {
		kit.ApplyThemeForColors(colors)
		pal := lowPalette(colors)
		for _, b := range builders {
			p := b.make()
			cells, w, h := renderCells(t, 60, 8, p)
			assertNoInvisible(t, b.name, cells, w, h, pal)
		}
	}
}
