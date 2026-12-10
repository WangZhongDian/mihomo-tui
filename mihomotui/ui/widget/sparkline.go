package widget

import (
	"strings"
)

// sparkline 用块字符把一段采样值画成趋势图。
//
// 采样是"最新在右"，环形缓冲由调用方维护；这里只负责按最大值归一化，
// 让相对高低可见。全 0 时退化为一条基线，避免除零。
//
// 宽度按字素计：每个块字符宽度恒为 1，因此不需要走 display.go 的
// 宽度归一化流程（那是给 emoji/国旗准备的）。
const SparklineBlocks = "▁▂▃▄▅▆▇█"

// RenderSparkline 把 samples 渲染成至多 width 个块字符的趋势图。
// 只取最后 width 个采样点；width <= 0 或没有采样时返回空串。
func RenderSparkline(samples []float64, width int) string {
	if width <= 0 || len(samples) == 0 {
		return ""
	}
	if len(samples) > width {
		samples = samples[len(samples)-width:]
	}

	peak := 0.0
	for _, v := range samples {
		if v > peak {
			peak = v
		}
	}

	blocks := []rune(SparklineBlocks)
	last := len(blocks) - 1
	var sb strings.Builder
	sb.Grow(len(samples) * 3)
	for _, v := range samples {
		index := 0
		if peak > 0 {
			// 值越大块越高；用 round 而不是截断，避免小值全部塌到基线。
			index = int(v/peak*float64(last) + 0.5)
		}
		if index < 0 {
			index = 0
		}
		if index > last {
			index = last
		}
		sb.WriteRune(blocks[index])
	}
	return sb.String()
}

// TrafficRing 是固定容量的环形采样缓冲，用于流量趋势图。
//
// 只由单个 goroutine 写、由 UI 线程读，读写都通过 Snapshot 复制，
// 因此不需要锁——但调用方必须保证写入只来自流量 goroutine。
type TrafficRing struct {
	buf   []float64
	size  int
	count int
	next  int
}

// NewTrafficRing 创建容量为 size 的环形缓冲。
func NewTrafficRing(size int) *TrafficRing {
	if size <= 0 {
		size = 1
	}
	return &TrafficRing{buf: make([]float64, size), size: size}
}

// Push 写入一个采样点，超出容量时覆盖最旧的。
func (r *TrafficRing) Push(v float64) {
	if r == nil {
		return
	}
	r.buf[r.next] = v
	r.next = (r.next + 1) % r.size
	if r.count < r.size {
		r.count++
	}
}

// Snapshot 按"旧 → 新"顺序返回当前采样，调用方可以安全地持有该切片。
func (r *TrafficRing) Snapshot() []float64 {
	if r == nil || r.count == 0 {
		return nil
	}
	out := make([]float64, 0, r.count)
	start := r.next - r.count
	if start < 0 {
		start += r.size
	}
	for i := 0; i < r.count; i++ {
		out = append(out, r.buf[(start+i)%r.size])
	}
	return out
}
