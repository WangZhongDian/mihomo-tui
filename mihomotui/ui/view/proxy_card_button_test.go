package view

import (
	"strings"
	"testing"

	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
)

// 代理节点卡片里的单节点测速按钮必须足够窄，不能把第二行的延迟挤掉。
//
// 英文文案曾是 "Test"，而整张卡片最窄只有 24 列左右：按钮右侧固定占
// MinWidth 列，卡片宽度不够时 tview 把信息区压到极窄，第二行
// "类型 + 延迟" 就被截成只剩类型。改成单字母 "T"（中文"测"本来就是
// 一个字）后，24 列下延迟仍完整可读。
//
// 断言的是渲染结果：延迟文本必须在第二行里完整出现。
func TestProxyCardTestButtonDoesNotSqueezeDelay(t *testing.T) {
	useTestLanguage(t, "en")
	kit.ApplyTheme()

	node := core.ProxyNode{Name: "Node", Type: "Shadowsocks", Delay: 123}
	// 24 是 cardMinWidth（见 proxy.go），最窄的合法卡片。
	// 卡片内节点名可用宽度 = 卡片宽度 - 10（边框 2 + 测速按钮 4 +
	// 首行前缀 3 + 右侧留白 1），见 proxy.go 的 nodeNameWidth。
	const width = 24
	nameWidth := width - 10
	card := createProxyCard(node, proxyCardState{}, nameWidth, func() {}, func() {})
	card.SetRect(0, 0, width, 4)
	text := renderedText(card, width, 4)

	// SimulationScreen 会把宽字符拆成「字 + 空列」，先去掉空格再匹配。
	compact := strings.ReplaceAll(text, " ", "")
	if !strings.Contains(compact, "123ms") {
		t.Fatalf("代理卡片 %d 列下延迟被测试按钮挤掉了:\n%s", width, text)
	}
}

// 测速按钮贴纸文案本身应当是单字符，否则又会挤占卡片宽度。
func TestProxyCardTestButtonLabelIsNarrow(t *testing.T) {
	for _, lang := range []string{"zh-CN", "en"} {
		useTestLanguage(t, lang)
		if got := kit.T("proxy.test"); len([]rune(got)) != 1 {
			t.Errorf("%s: proxy.test = %q，应为单个字符（宽度预算只有 1 格）", lang, got)
		}
	}
}
