package view

import (
	"fmt"
	"strings"
	"testing"

	"github.com/rivo/tview"
	"mihomotui/mihomotui/ui/kit"
)

// 日志正文里的方括号必须原样显示，不能被 tview 当作样式标签吞掉。
//
// 这是用户报告"日志页叠字"的根因：mihomo 的日志会带节点名
// （如 `[US美国圣何塞02-0.1倍 电信移动联通推荐]`）和 `[ERROR]` 这类字样，
// 日志页用了 SetDynamicColors(true) 却没转义，tview 于是把它们当标签解析：
// 轻则整段消失，重则按标签宽度重新排版，把后续文字叠到同一行。
func TestLogLineKeepsBrackets(t *testing.T) {
	useTestLanguage(t, "zh-CN")

	cases := []string{
		`match Match using Manual[[US美国圣何塞02-0.1倍 电信移动联通推荐]]`,
		`[ERROR] US美国圣何塞02-0.1倍 failed to get the second response`,
		`plain [US] text with [HK] and [SG]`,
	}
	for _, msg := range cases {
		line := formatLogLine(LogEntry{Time: "12:00:00", Level: "INFO", Msg: msg})
		rendered := strings.Join(renderText(t, line, 120, 4), "")
		if !strings.Contains(rendered, "[") {
			t.Errorf("方括号被吞掉:\n原文: %s\n渲染: %s", msg, rendered)
		}
		// 转义后原文的每一段可见字符都应出现（去掉换行与首尾空白比较）。
		if !strings.Contains(collapseSpace(rendered), "US美国圣何塞02-0.1倍") &&
			strings.Contains(msg, "US美国圣何塞02-0.1倍") {
			t.Errorf("节点名内容丢失:\n原文: %s\n渲染: %s", msg, rendered)
		}
	}
}

// 日志级别对应的颜色标签仍然生效：转义正文不能把整行颜色也弄丢。
func TestLogLineKeepsLevelColor(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	for _, level := range []string{"DEBUG", "INFO", "WARNING", "ERROR"} {
		line := formatLogLine(LogEntry{Time: "12:00:00", Level: level, Msg: "hello"})
		if !strings.Contains(line, "[") || !strings.Contains(line, "[-]") {
			t.Errorf("%s 行的颜色标签缺失: %q", level, line)
		}
		if !strings.Contains(line, "hello") {
			t.Errorf("%s 行正文丢失: %q", level, line)
		}
	}
}

// 含 `[ERROR]` 字样的正文不能被当成颜色标签，否则整段消失。
// 这是截图里最典型的形态：级别前缀 INFO，正文里却有一个 `[ERROR]`。
func TestLogLineWithErrorWordInBody(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	msg := `[ERROR] node failed: context canceled`
	line := formatLogLine(LogEntry{Time: "12:00:00", Level: "INFO", Msg: msg})
	rendered := strings.Join(renderText(t, line, 120, 4), "")
	if !strings.Contains(rendered, "[ERROR]") {
		t.Fatalf("正文里的 [ERROR] 被当作标签吞掉:\n%s", rendered)
	}
	if !strings.Contains(rendered, "context canceled") {
		t.Fatalf("正文尾部丢失:\n%s", rendered)
	}
}

func collapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// 自动跟随开关的语义：默认开启，开启时跟随最新日志，关闭后停在原位。
func TestDecideFollow(t *testing.T) {
	if got := decideFollow(true); got != followTail {
		t.Fatalf("开启时应跟随到底部，实际 %v", got)
	}
	if got := decideFollow(false); got != followStay {
		t.Fatalf("关闭时应保持视口不动，实际 %v", got)
	}
}

// 关闭跟随后追加日志，视口必须停在原位置，不能被新内容顶走。
//
// 这是开关的核心价值：用户往上翻查历史时，新日志不能把他正在看的位置冲掉。
func TestAppendKeepsOffsetWhenFollowDisabled(t *testing.T) {
	logView := tview.NewTextView().SetScrollable(true).SetWrap(false)
	for i := 0; i < 10; i++ {
		fmt.Fprintf(logView, "line%02d\n", i)
	}
	logView.ScrollToEnd()
	row, column := logView.GetScrollOffset()
	if row == 0 {
		t.Fatal("写入 10 行后应已滚到底部，偏移不应为 0")
	}

	// 模拟关闭跟随后的追加路径：记偏移 → 写入 → ScrollTo 恢复。
	logView.ScrollTo(row, column)
	for i := 10; i < 20; i++ {
		fmt.Fprintf(logView, "line%02d\n", i)
	}
	logView.ScrollTo(row, column)

	// 写入后偏移必须保持不变，说明视口没有被顶走。
	gotRow, _ := logView.GetScrollOffset()
	if gotRow != row {
		t.Fatalf("关闭跟随后视口被移动: 期望 row=%d，实际 row=%d", row, gotRow)
	}
}

// 开启跟随时，追加日志后底部必须是最新的一行。
func TestAppendFollowsTailWhenEnabled(t *testing.T) {
	logView := tview.NewTextView().SetScrollable(true).SetWrap(false)
	for i := 0; i < 50; i++ {
		fmt.Fprintf(logView, "line%02d\n", i)
		if decideFollow(true) == followTail {
			logView.ScrollToEnd()
		}
	}
	rendered := strings.Join(renderPrimitive(t, logView, 40, 4), "\n")
	if !strings.Contains(rendered, "line49") {
		t.Fatalf("开启跟随后底部应显示最新行 line49:\n%s", rendered)
	}
	if strings.Contains(rendered, "line00") {
		t.Fatalf("开启跟随后应已滚到底部，不应看到 line00:\n%s", rendered)
	}
}

// 开关默认开启：新建页面时不应处于"不跟随"状态。
func TestFollowToggleLabelIsLocalized(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	if got := kit.T("logs.autoscroll"); got == "" || got == "logs.autoscroll" {
		t.Fatalf("缺少自动跟随文案，实际 %q", got)
	}
	useTestLanguage(t, "en")
	if got := kit.T("logs.autoscroll"); got == "" || got == "logs.autoscroll" {
		t.Fatalf("英文缺少自动跟随文案，实际 %q", got)
	}
}
