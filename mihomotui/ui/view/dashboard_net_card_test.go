package view

import (
	"strings"
	"testing"

	"github.com/rivo/tview"
	"mihomotui/mihomotui/ui/kit"
)

// 首页网络设置卡片里的开关按钮必须画得出来。
//
// 它原来被 AddItem(toggleBtn, 0, 0, true) 放进 Flex：tview 里 fixedSize=0
// 且 proportion=0 的项宽度恒为 0，整颗按钮根本不绘制——表现为"系统代理/
// 虚拟网卡的开关不见了"，只剩左侧状态点。这种 0 宽布局不会报错，
// 只能靠渲染结果发现。
func TestNetworkCardToggleButtonIsVisible(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()

	app := tview.NewApplication()
	pages := tview.NewPages()
	card, _ := newNetSettingsCard(app, pages)

	const w, h = 60, 9
	card.SetRect(0, 0, w, h)
	text := renderedText(card, w, h)

	// SimulationScreen 会把宽字符拆成「字 + 空列」，因此按去空白后的行匹配。
	var found bool
	for _, line := range strings.Split(text, "\n") {
		compact := strings.ReplaceAll(line, " ", "")
		if !strings.Contains(compact, "开启") && !strings.Contains(compact, "关闭") {
			continue
		}
		// 按钮是 Flex 里的固定列宽项，靠右；状态点在最左边。
		if idx := strings.Index(line, "开"); idx >= w/2 {
			found = true
		}
		if idx := strings.Index(line, "关"); idx >= w/2 {
			found = true
		}
	}
	if !found {
		t.Fatalf("开关按钮没有画出或没有落在右侧（宽度 0 时整颗按钮不绘制）:\n%s", text)
	}
}
