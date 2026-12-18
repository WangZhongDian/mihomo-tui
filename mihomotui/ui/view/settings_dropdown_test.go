package view

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
	"mihomotui/mihomotui/ui/widget"
)

// 设置页的下拉框必须把「当前生效值」画出来。
//
// tview.DropDown 的 currentOption 默认是 -1，SetOptions 不会顺手选中第一个，
// 此时字段区是空白——用户看不到日志级别与默认策略，以为设置丢了，
// 必须点一下才出现。构建表单时每颗下拉框都要显式 SetCurrentOption(当前值下标)。
//
// 断言渲染结果而不是控件内部状态：空白字段正是渲染出来的问题。
func TestSettingsDropDownsShowCurrentValue(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()

	prev := core.GlobalConfig()
	t.Cleanup(func() { core.SetGlobalConfig(*prev) })
	cfg := prev.Clone()
	cfg.LogLevel = "debug"
	cfg.Mihomo.LogLevel = "warning"
	cfg.DefaultProxyGroup = "Fallback"
	core.SetGlobalConfig(cfg)

	page := NewSettingsPage(tview.NewApplication())
	page.SetRect(0, 0, 150, 45)

	// 系统设置页（默认标签）里的 app 日志级别应显示 DEBUG。
	systemText := renderedText(page, 150, 45)
	if !strings.Contains(systemText, "DEBUG") {
		t.Fatalf("系统设置页的日志级别未显示当前值 DEBUG:\n%s", systemText)
	}

	// 切到 mihomo 标签页。
	pages := page.(*tview.Pages)
	main := pages.GetPage("main").(*tview.Flex)
	tabs := main.GetItem(0).(*widget.TabBar)
	tabs.Flex.GetItem(1).(*widget.Button).InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), func(tview.Primitive) {})

	mihomoText := renderedText(page, 150, 45)
	// mihomo 日志级别当前值是 warning，下拉框里显示 WARNING。
	if !strings.Contains(mihomoText, "WARNING") {
		t.Errorf("mihomo 设置页的日志级别未显示当前值 WARNING:\n%s", mihomoText)
	}
	// 默认策略当前值是 Fallback，下拉框里必须显示它而不是空白。
	if !strings.Contains(mihomoText, "Fallback") {
		t.Errorf("mihomo 设置页的默认策略未显示当前值 Fallback:\n%s", mihomoText)
	}
}
