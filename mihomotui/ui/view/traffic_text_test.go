package view

import (
	"mihomotui/mihomotui/ui/widget"
	"strings"
	"testing"

	"github.com/rivo/uniseg"
)

func TestBuildTrafficTextIncludesSparkline(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	text := buildTrafficText(12.5, 34.5, 9.9, []float64{1, 2, 3}, []float64{3, 2, 1})
	for _, want := range []string{"12.50", "34.50", "上传", "下载", "总计"} {
		if !strings.Contains(text, want) {
			t.Errorf("流量正文缺少 %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "[#") {
		t.Errorf("流量正文泄漏了 hex 标签字面量:\n%s", text)
	}
	rendered := renderText(t, text, 40, 6)
	if strings.Contains(strings.Join(rendered, "\n"), "[#") {
		t.Errorf("渲染后泄漏了 hex 标签字面量:\n%v", rendered)
	}
}

// 趋势图必须与对应数值同行，而不是单独占两行：
// 独立成行时块字符贴底、行间无间隔，视觉上会糊成一团。
func TestBuildTrafficTextKeepsSparklineInline(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	text := buildTrafficText(12.5, 34.5, 9.9, []float64{1, 2, 3}, []float64{3, 2, 1})
	lines := strings.Split(text, "\n")
	// 上传 / 空行 / 下载 / 空行 / 总计
	if len(lines) != 5 {
		t.Fatalf("流量卡片应为 5 行（三条数值行 + 两条分隔空行），实际 %d 行:\n%s", len(lines), text)
	}
	// 上传行与下载行都要带块字符。
	for _, i := range []int{0, 2} {
		if !strings.ContainsAny(lines[i], widget.SparklineBlocks) {
			t.Errorf("第 %d 行缺少趋势图块字符: %q", i+1, lines[i])
		}
	}
	// 两条分隔行必须都是空的。
	for _, i := range []int{1, 3} {
		if strings.TrimSpace(lines[i]) != "" {
			t.Errorf("第 %d 行应为空行，实际: %q", i+1, lines[i])
		}
	}
	// 总计行不带趋势图。
	if strings.ContainsAny(lines[4], widget.SparklineBlocks) {
		t.Errorf("总计行不应有趋势图: %q", lines[4])
	}
}

// 上传/下载两行的趋势图必须从同一列开始，否则视觉上参差不齐。
func TestBuildTrafficTextAlignsSparklineColumns(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	// 数值位数刻意不同（1.00 与 999.00），检验右对齐。
	text := buildTrafficText(1, 999, 0.5, []float64{1, 2}, []float64{1, 2})
	lines := strings.Split(text, "\n")
	if len(lines) < 2 {
		t.Fatalf("行数不足:\n%s", text)
	}

	// 必须按渲染后的显示宽度比较：原始串里含 [gray]/[blue] 等标签，
	// 直接数 rune 会把标签长度算进列号。
	startOf := func(line string) int {
		rendered := renderText(t, line, 80, 1)
		if len(rendered) == 0 {
			return -1
		}
		col := 0
		for _, r := range rendered[0] {
			if strings.ContainsRune(widget.SparklineBlocks, r) {
				return col
			}
			col += uniseg.StringWidth(string(r))
		}
		return -1
	}
	upCol, downCol := startOf(lines[0]), startOf(lines[2])
	if upCol < 0 || downCol < 0 {
		t.Fatalf("未找到趋势图起始列: up=%d down=%d\n%s", upCol, downCol, text)
	}
	if upCol != downCol {
		t.Errorf("趋势图起始列不一致: 上传第 %d 列，下载第 %d 列\n%s", upCol, downCol, text)
	}
}

// 没有采样时不应输出趋势图，但仍保留数值行与分隔空行。
func TestBuildTrafficTextOmitsEmptySparkline(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	text := buildTrafficText(1, 2, 3, nil, nil)
	if strings.ContainsAny(text, widget.SparklineBlocks) {
		t.Fatalf("无采样时不应输出趋势图:\n%s", text)
	}
	if got := len(strings.Split(text, "\n")); got != 5 {
		t.Fatalf("无采样时仍应有 5 行（含两条分隔空行），实际 %d 行:\n%s", got, text)
	}
}
