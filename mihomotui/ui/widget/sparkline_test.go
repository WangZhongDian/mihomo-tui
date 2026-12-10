package ui

import (
	"strings"
	"testing"

	"github.com/rivo/uniseg"
)

// 趋势图必须按采样值高低映射到不同高度的块字符。
func TestRenderSparklineRanksValues(t *testing.T) {
	got := RenderSparkline([]float64{0, 100}, 10)
	runes := []rune(got)
	if len(runes) != 2 {
		t.Fatalf("采样点数量应保持 2，实际 %d: %q", len(runes), got)
	}
	if runes[0] != '▁' {
		t.Errorf("最小值应渲染为基线 ▁，实际 %q", string(runes[0]))
	}
	if runes[1] != '█' {
		t.Errorf("峰值应渲染为满格 █，实际 %q", string(runes[1]))
	}
}

// 采样超过宽度时只保留最新的 width 个点（最新的在最右）。
func TestRenderSparklineTruncatesToWidthKeepingLatest(t *testing.T) {
	got := RenderSparkline([]float64{1, 1, 1, 100}, 2)
	if width := uniseg.StringWidth(got); width != 2 {
		t.Fatalf("宽度应为 2，实际 %d: %q", width, got)
	}
	runes := []rune(got)
	if runes[1] != '█' {
		t.Errorf("最后一个采样（峰值）应保留在最右，实际 %q", got)
	}
}

// 全 0 采样不能除零，也不能空输出。
func TestRenderSparklineHandlesAllZero(t *testing.T) {
	got := RenderSparkline([]float64{0, 0, 0}, 5)
	if got != "▁▁▁" {
		t.Fatalf("全 0 应退化为基线，实际 %q", got)
	}
}

// 空输入 / 非法宽度返回空串，调用方可以安全拼接。
func TestRenderSparklineEmptyInputs(t *testing.T) {
	for _, c := range []struct {
		samples []float64
		width   int
	}{
		{nil, 10},
		{[]float64{1, 2}, 0},
		{[]float64{}, 10},
	} {
		if got := RenderSparkline(c.samples, c.width); got != "" {
			t.Errorf("RenderSparkline(%v, %d) = %q, want empty", c.samples, c.width, got)
		}
	}
}

// 环形缓冲必须按"旧 → 新"顺序输出，且超容量后丢弃最旧的。
func TestTrafficRingSnapshotOrderAndWrap(t *testing.T) {
	ring := newTrafficRing(3)
	ring.Push(1)
	ring.Push(2)
	if got := ring.Snapshot(); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("未满时快照异常: %v", got)
	}

	ring.Push(3)
	ring.Push(4) // 覆盖最旧的 1
	got := ring.Snapshot()
	want := []float64{2, 3, 4}
	if len(got) != len(want) {
		t.Fatalf("快照长度 %d，期望 %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("快照顺序异常: got %v want %v", got, want)
		}
	}
}

// 快照必须是副本：调用方持有它时继续 Push 不能改变已取回的数据。
func TestTrafficRingSnapshotIsCopy(t *testing.T) {
	ring := newTrafficRing(2)
	ring.Push(1)
	snapshot := ring.Snapshot()
	ring.Push(2)
	if len(snapshot) != 1 || snapshot[0] != 1 {
		t.Fatalf("快照被后续写入污染: %v", snapshot)
	}
}

// 空环形缓冲返回 nil，调用方不会拿到长度为 0 的非 nil 切片。
func TestTrafficRingEmptySnapshot(t *testing.T) {
	if got := newTrafficRing(4).Snapshot(); got != nil {
		t.Fatalf("空缓冲应返回 nil，实际 %v", got)
	}
	var nilRing *trafficRing
	nilRing.Push(1)
	if got := nilRing.Snapshot(); got != nil {
		t.Fatalf("nil 缓冲应返回 nil，实际 %v", got)
	}
}

// 流量卡片正文必须同时包含数值和趋势图，且不泄漏颜色标签字面量。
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
		if !strings.ContainsAny(lines[i], sparklineBlocks) {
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
	if strings.ContainsAny(lines[4], sparklineBlocks) {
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
			if strings.ContainsRune(sparklineBlocks, r) {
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
	if strings.ContainsAny(text, sparklineBlocks) {
		t.Fatalf("无采样时不应输出趋势图:\n%s", text)
	}
	if got := len(strings.Split(text, "\n")); got != 5 {
		t.Fatalf("无采样时仍应有 5 行（含两条分隔空行），实际 %d 行:\n%s", got, text)
	}
}
