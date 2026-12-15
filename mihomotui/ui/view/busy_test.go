package view

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rivo/tview"
	"mihomotui/mihomotui/ui/kit"
	"mihomotui/mihomotui/ui/widget"
)

// uiTestMu 串行化测试里的视图更新与绘制。
//
// 生产环境由 tview 的事件循环保证"更新与绘制不并发"；测试里没有事件循环，
// 而 busyIndicator 的收尾走 time.AfterFunc（独立 goroutine），若测试同时
// Draw 就会数据竞争。这把锁只服务测试，不属于被测逻辑。
var uiTestMu sync.Mutex

// waitUntil 轮询等待条件成立，超时返回 false。
func waitUntil(timeout time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return cond()
}

// testBusyIndicator 构造一个不依赖事件循环的忙碌提示条。
//
// 生产环境用 app.QueueUpdateDraw 把更新送进事件循环；测试里没有 Run，
// 那样调用会永久阻塞，所以这里把 dispatch 换成同步执行。
func testBusyIndicator() *busyIndicator {
	// 用与测试绘制共享的锁模拟事件循环的串行化（见 uiTestMu 的说明）。
	b := &busyIndicator{
		spinner: widget.NewSpinner(),
		text:    tview.NewTextView().SetDynamicColors(true),
		dispatch: func(f func()) {
			uiTestMu.Lock()
			defer uiTestMu.Unlock()
			f()
		},
	}
	b.bar = tview.NewFlex().
		AddItem(b.spinner, b.spinner.Width(), 0, false).
		AddItem(b.text, 0, 1, false)
	return b
}

// 计数语义：两个并发操作时，先结束的那个不能把提示收掉。
//
// 真实场景：一次"更新全部外部资源"会同时下载 GeoIP 与 GeoSite，
// 若用布尔量，先完成的那个就会把仍在下载的提示抹掉，用户又看不到进度了。
func TestBusyIndicatorCountsConcurrentOps(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	b := testBusyIndicator()

	b.Begin("op1")
	b.Begin("op2")
	if got := b.Active(); got != 2 {
		t.Fatalf("并发计数应为 2，实际 %d", got)
	}

	b.End()
	if got := b.Active(); got != 1 {
		t.Fatalf("结束一个后应剩 1，实际 %d", got)
	}
	if !b.spinner.Running() {
		t.Fatal("仍有操作在跑时转圈不该停")
	}

	b.End()
	if got := b.Active(); got != 0 {
		t.Fatalf("全部结束后应为 0，实际 %d", got)
	}
	// 操作结束后还会补亮一小段（minBusyDisplay），之后必须彻底收起。
	if !waitUntil(2*time.Second, func() bool { return !b.spinner.Running() }) {
		t.Fatal("全部结束后转圈必须停掉")
	}
}

// End 多于 Begin 时不能把计数压成负数（那会让后续 Begin 的提示提前消失）。
func TestBusyIndicatorEndNeverGoesNegative(t *testing.T) {
	b := testBusyIndicator()

	b.End()
	b.End()
	if got := b.Active(); got != 0 {
		t.Fatalf("多余的 End 不应让计数变负，实际 %d", got)
	}
	b.Begin("op")
	if got := b.Active(); got != 1 {
		t.Fatalf("计数应能重新从 0 涨到 1，实际 %d", got)
	}
	b.End()
}

// nil 接收者安全：页面没配置忙碌提示时（测试/精简场景）调用不该 panic。
func TestBusyIndicatorNilSafe(t *testing.T) {
	var b *busyIndicator
	b.Begin("x")
	b.End()
	if b.Active() != 0 {
		t.Fatal("nil 指示器计数应为 0")
	}
}

// 并发 Begin/End 不能产生负数或丢计数——业务里这些调用大量出现在
// goroutine 的 defer 中，必须线程安全。
func TestBusyIndicatorConcurrentUse(t *testing.T) {
	b := testBusyIndicator()

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.Begin("op")
			b.End()
		}()
	}
	wg.Wait()

	if got := b.Active(); got != 0 {
		t.Fatalf("全部结束后计数应为 0，实际 %d", got)
	}
	if !waitUntil(2*time.Second, func() bool { return !b.spinner.Running() }) {
		t.Fatal("全部结束后转圈必须停掉")
	}
}

// 说明文字走 SanitizeDisplayText：资源名里的方括号不能被 tview 吞掉。
func TestBusyIndicatorEscapesBrackets(t *testing.T) {
	useTestLanguage(t, "zh-CN")

	// busyIndicator 内部把文案交给 SanitizeDisplayText，再拼颜色标签。
	// 这里直接验证那条路径：转义后的方括号在 tview 里写成 `[[]`。
	sanitized := kit.SanitizeDisplayText("更新 GeoIP[HK]")
	if sanitized == "更新 GeoIP[HK]" {
		t.Fatalf("方括号未转义: %q", sanitized)
	}
	// tview 的转义格式是把右方括号再补一个：`[HK]` → `[HK[]`。
	if !strings.Contains(sanitized, "[HK[]") {
		t.Fatalf("转义结果不符合 tview 字面量写法: %q", sanitized)
	}
}
