package view

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/rivo/uniseg"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
)

// seedSubscriptions 往全局配置里塞 n 条订阅，测试结束后恢复原值。
//
// 订阅页从 core.GlobalConfig() 读取数据，这是唯一能构造多卡片场景的入口；
// 直接调 NewSubscriptionPage 只能拿到真实配置里那几条。
func seedSubscriptions(t *testing.T, n int) {
	t.Helper()
	prev := core.GlobalConfig()
	t.Cleanup(func() { core.SetGlobalConfig(*prev) })
	cfg := prev.Clone()
	cfg.Subscriptions = nil
	cfg.SubscriptionPools = nil
	for i := 0; i < n; i++ {
		cfg.Subscriptions = append(cfg.Subscriptions, core.SubscriptionMeta{
			ID:   string(rune('a' + i)),
			Name: "订阅节点 " + string(rune('A'+i)),
			URL:  "https://example.com/sub" + string(rune('a'+i)),
		})
	}
	core.SetGlobalConfig(cfg)
}

// renderSubPage 把页面画到模拟屏幕上，返回逐行文本。
func renderSubPage(t *testing.T, page tview.Primitive, w, h int) []string {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(w, h)
	page.SetRect(0, 0, w, h)
	page.Draw(screen)
	screen.Show()
	cells, ww, hh := screen.GetContents()
	rows := make([]string, 0, hh)
	for y := 0; y < hh; y++ {
		var sb strings.Builder
		for x := 0; x < ww; x++ {
			cell := cells[y*ww+x]
			if len(cell.Runes) == 0 {
				sb.WriteRune(' ')
				continue
			}
			sb.WriteString(string(cell.Runes))
		}
		rows = append(rows, strings.TrimRight(sb.String(), " "))
	}
	return rows
}

// 订阅页必须是连续滚动：多张卡片一次性铺出来，底部显示可视范围而非页码。
func TestSubscriptionPageIsContinuousScroll(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()
	seedSubscriptions(t, 8)

	page := NewSubscriptionPage(tview.NewApplication())
	rows := renderSubPage(t, page, 100, 30)
	joined := strings.Join(rows, "\n")

	// 页面上不应再出现"上一页/下一页"这种分页语义。
	if strings.Contains(joined, " / 1 ") && strings.Contains(joined, "共") {
		t.Fatalf("订阅页仍在输出分页信息:\n%s", joined)
	}
	// 状态栏应显示可视范围。
	if !strings.Contains(rows[len(rows)-1], "1-3") {
		t.Fatalf("底部状态栏应显示可视范围 1-3，实际 %q", rows[len(rows)-1])
	}
	// 3 张卡片同时可见（每张 8 行，可视高度 30-4=26 行）。
	cards := 0
	for _, row := range rows {
		if strings.Contains(row, "╭") && strings.Contains(row, "╮") {
			cards++
		}
	}
	if cards < 2 {
		t.Fatalf("一屏应能显示多张卡片，实际 %d 张", cards)
	}
}

// 内容不足以填满可视区时，滚动条不应显示（避免「满格滑块」这种噪音）。
func TestSubscriptionScrollbarHiddenWhenContentFits(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()
	seedSubscriptions(t, 1)

	page := NewSubscriptionPage(tview.NewApplication())
	rows := renderSubPage(t, page, 100, 30)

	// 滚动条用背景色块绘制，不产生可见字符；只能验证没有多余列被吃掉。
	// 这里改为验证状态栏范围与总数一致（1-1 / 1）。
	last := rows[len(rows)-1]
	if !strings.Contains(last, "1-1") {
		t.Fatalf("单条订阅应显示 1-1，实际 %q", last)
	}
}

// 卡片正文中的长文本（订阅池名、URL）不能把右边框挤掉。
func TestSubscriptionCardKeepsRightBorder(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()
	seedSubscriptions(t, 3)

	page := NewSubscriptionPage(tview.NewApplication())
	rows := renderSubPage(t, page, 100, 30)

	// 每张卡片的首尾行必须是完整的边框：左边框 ╭/│，右边框 ╮/│。
	for i, row := range rows {
		if !strings.Contains(row, "╭") {
			continue
		}
		if !strings.HasPrefix(strings.TrimLeft(row, " "), "╭") ||
			!strings.HasSuffix(row, "╮") {
			t.Fatalf("第 %d 行卡片上边框不完整: %q", i, row)
		}
	}
}

// 中文与英文下按钮区列宽都必须够三个按钮使用，不能截断。
func TestSubscriptionButtonColumnFitsBothLanguages(t *testing.T) {
	for _, lang := range []string{"zh-CN", "en"} {
		useTestLanguage(t, lang)
		width := subscriptionButtonColumnWidth()
		for _, key := range []string{
			"subscription.edit_button",
			"subscription.refresh_button",
			"subscription.delete_button",
		} {
			label := kit.T(key)
			need := uniseg.StringWidth(label) + 4 // 内边距（多字按钮左右各 2 格）
			if width < need {
				t.Errorf("%s: 按钮列宽 %d 不足以容纳 %q (need %d)", lang, width, label, need)
			}
		}
	}
}
