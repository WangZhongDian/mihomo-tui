package widget

import (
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
	ring := NewTrafficRing(3)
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
	ring := NewTrafficRing(2)
	ring.Push(1)
	snapshot := ring.Snapshot()
	ring.Push(2)
	if len(snapshot) != 1 || snapshot[0] != 1 {
		t.Fatalf("快照被后续写入污染: %v", snapshot)
	}
}

// 空环形缓冲返回 nil，调用方不会拿到长度为 0 的非 nil 切片。
func TestTrafficRingEmptySnapshot(t *testing.T) {
	if got := NewTrafficRing(4).Snapshot(); got != nil {
		t.Fatalf("空缓冲应返回 nil，实际 %v", got)
	}
	var nilRing *TrafficRing
	nilRing.Push(1)
	if got := nilRing.Snapshot(); got != nil {
		t.Fatalf("nil 缓冲应返回 nil，实际 %v", got)
	}
}
