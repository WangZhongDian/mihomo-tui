package view

import (
	"testing"

	"github.com/rivo/tview"
	"mihomotui/mihomotui/ui/kit"
	"mihomotui/mihomotui/ui/widget"
)

// findSpinner 递归查找布局里的 Spinner。
func findSpinner(p tview.Primitive) *widget.Spinner {
	if p == nil {
		return nil
	}
	if sp, ok := p.(*widget.Spinner); ok {
		return sp
	}
	if f, ok := p.(*tview.Flex); ok {
		for i := 0; i < f.GetItemCount(); i++ {
			if sp := findSpinner(f.GetItem(i)); sp != nil {
				return sp
			}
		}
	}
	if pages, ok := p.(*tview.Pages); ok {
		for _, name := range pages.GetPageNames(true) {
			if sp := findSpinner(pages.GetPage(name)); sp != nil {
				return sp
			}
		}
	}
	return nil
}

// 端到端：订阅页真实构造出来的布局里必须挂了 busy 转圈；
// 只接 Spinner 而不接 busyIndicator 的话会漏掉宽度同步。
func TestSubscriptionPageHasBusySpinner(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()

	root := NewSubscriptionPage(tview.NewApplication())
	pages := root.(*tview.Pages)
	main := pages.GetPage("main").(*tview.Flex)

	if findSpinner(main) == nil {
		t.Fatal("订阅页底部栏没有挂 Spinner：刷新/导入时不会有任何加载反馈")
	}
}

// 同样检查资源页与订阅池页。
func TestResourcePageHasBusySpinner(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()

	page := NewResourcePage(tview.NewApplication())
	if findSpinner(page) == nil {
		t.Fatal("资源页没有挂 Spinner：刷新版本列表/更新外部数据时没有加载反馈")
	}
}

func TestPoolPageHasBusySpinner(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()

	// 订阅池页外层是 poolPage 包装（内含 Pages），需要先取出内部 Primitive。
	wrapper := NewSubscriptionPoolPage(tview.NewApplication()).(*poolPage)
	if findSpinner(wrapper.Primitive) == nil {
		t.Fatal("订阅池页没有挂 Spinner：刷新列表时没有加载反馈")
	}
}
