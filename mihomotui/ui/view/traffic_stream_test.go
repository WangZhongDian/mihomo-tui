package ui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rivo/tview"
	"mihomotui/mihomotui"
)

// runNow 是同步执行的 UI 队列，用于替代 app.QueueUpdateDraw。
func runNow(fn func()) { fn() }

// newTrafficState 构造一份可复用的流量流状态。
func newTrafficState() *trafficStreamState {
	return &trafficStreamState{
		upRing:   newTrafficRing(trafficSparklineSamples),
		downRing: newTrafficRing(trafficSparklineSamples),
	}
}

// 流量流必须逐行解析并累加；累计量在多次采样间保持（mihomo 的 up/down 是瞬时速率）。
//
// mihomo /traffic 的 up/down 单位是字节/秒（B/s），不是 bit/s：内核每秒把这一秒
// 累计的字节数作为速率返回。这里的用例用 102400 B/s = 100 KB/s 锁定换算，
// 防止再次把 B/s 当 bit/s 除以 8（会放大 128 倍）。
func TestConsumeTrafficStreamAccumulatesAndPushesSamples(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		flusher, _ := w.(http.Flusher)
		for _, line := range []string{
			`{"up":102400,"down":204800,"upTotal":0,"downTotal":0}`,
			`{"up":204800,"down":409600,"upTotal":0,"downTotal":0}`,
		} {
			_, _ = w.Write([]byte(line + "\n"))
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer server.Close()

	prev := mihomotui.GlobalConfig()
	t.Cleanup(func() { mihomotui.SetGlobalConfig(*prev) })
	cfg := prev.Clone()
	cfg.Mihomo.ExternalController = strings.TrimPrefix(server.URL, "http://")
	cfg.Mihomo.Secret = ""
	mihomotui.SetGlobalConfig(cfg)
	mihomotui.ResetMihomoAPI()
	t.Cleanup(mihomotui.ResetMihomoAPI)

	statsCard := tview.NewTextView().SetDynamicColors(true)
	state := newTrafficState()

	// 同步执行队列：测试里没有 app.Run()，真 QueueUpdateDraw 会永久阻塞。
	received, err := consumeTrafficStream(context.Background(), runNow, statsCard, state)
	// 服务端主动结束流，视为断开（返回错误），但数据必须已经处理。
	if !received {
		t.Fatalf("应至少收到一个采样点，err=%v", err)
	}
	// 102400/1024 + 204800/1024 = 100 + 200 = 300 KB/s 累计上传
	if state.totalUp != 300 {
		t.Errorf("累计上传 = %v, want 300", state.totalUp)
	}
	if state.totalDown != 600 {
		t.Errorf("累计下载 = %v, want 600", state.totalDown)
	}
	if got := len(state.upRing.Snapshot()); got != 2 {
		t.Errorf("上传采样数 = %d, want 2", got)
	}
}

// 总计优先使用内核返回的权威累计字段（upTotal/downTotal），
// 而不是本地逐点累加：断线重连、丢采样或浮点漂移都不会让总计失真。
func TestConsumeTrafficStreamUsesAuthoritativeTotals(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// 瞬时速率极小（1 KB/s），但内核累计已到 100 MB。
		_, _ = w.Write([]byte(`{"up":1024,"down":0,"upTotal":104857600,"downTotal":0}` + "\n"))
	}))
	defer server.Close()

	prev := mihomotui.GlobalConfig()
	t.Cleanup(func() { mihomotui.SetGlobalConfig(*prev) })
	cfg := prev.Clone()
	cfg.Mihomo.ExternalController = strings.TrimPrefix(server.URL, "http://")
	cfg.Mihomo.Secret = ""
	mihomotui.SetGlobalConfig(cfg)
	mihomotui.ResetMihomoAPI()
	t.Cleanup(mihomotui.ResetMihomoAPI)

	statsCard := tview.NewTextView().SetDynamicColors(true)
	_, _ = consumeTrafficStream(context.Background(), runNow, statsCard, newTrafficState())

	text := statsCard.GetText(true)
	if !strings.Contains(text, "100.00 MB") {
		t.Fatalf("总计应取自内核 upTotal（100.00 MB），实际: %q", text)
	}
	if strings.Contains(text, "总计  0.00 MB") {
		t.Fatalf("总计不应退回本地累加值: %q", text)
	}
}

// ctx 取消时必须尽快返回且不报错，否则页面切走会留下悬挂 goroutine。
func TestConsumeTrafficStreamStopsOnCancel(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"up":800,"down":800}` + "\n"))
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-release // 挂住连接，模拟长连接
	}))
	defer server.Close()
	defer close(release)

	prev := mihomotui.GlobalConfig()
	t.Cleanup(func() { mihomotui.SetGlobalConfig(*prev) })
	cfg := prev.Clone()
	cfg.Mihomo.ExternalController = strings.TrimPrefix(server.URL, "http://")
	cfg.Mihomo.Secret = ""
	mihomotui.SetGlobalConfig(cfg)
	mihomotui.ResetMihomoAPI()
	t.Cleanup(mihomotui.ResetMihomoAPI)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = consumeTrafficStream(ctx, runNow, tview.NewTextView(), newTrafficState())
	}()

	// 等第一个采样点落地后取消。
	time.Sleep(100 * time.Millisecond)
	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("ctx 取消后流量流未及时退出")
	}
}

// 非 200 响应必须作为错误返回，交给重连循环处理，而不是静默失败。
func TestConsumeTrafficStreamReportsNonOKStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	prev := mihomotui.GlobalConfig()
	t.Cleanup(func() { mihomotui.SetGlobalConfig(*prev) })
	cfg := prev.Clone()
	cfg.Mihomo.ExternalController = strings.TrimPrefix(server.URL, "http://")
	cfg.Mihomo.Secret = ""
	mihomotui.SetGlobalConfig(cfg)
	mihomotui.ResetMihomoAPI()
	t.Cleanup(mihomotui.ResetMihomoAPI)

	received, err := consumeTrafficStream(context.Background(), runNow, tview.NewTextView(), newTrafficState())
	if err == nil {
		t.Fatal("401 响应应返回错误")
	}
	if received {
		t.Error("401 响应不应标记为已收到数据")
	}
	if !strings.Contains(err.Error(), "401") {
		t.Errorf("错误信息应包含状态码: %v", err)
	}
}

// 重连退避必须有上限，否则内核长期不可用时会退到几十分钟。
func TestTrafficReconnectBackoffIsBounded(t *testing.T) {
	backoff := trafficReconnectMinBackoff
	for i := 0; i < 20; i++ {
		backoff = min(backoff*2, trafficReconnectMaxBackoff)
	}
	if backoff != trafficReconnectMaxBackoff {
		t.Fatalf("退避未收敛到上限: %v", backoff)
	}
	if trafficReconnectMaxBackoff > 60*time.Second {
		t.Fatalf("退避上限过长，用户会误以为流量卡死: %v", trafficReconnectMaxBackoff)
	}
}

// 未配置 external-controller 时必须快速失败并说明原因，而不是挂住。
func TestConsumeTrafficStreamFailsWithoutController(t *testing.T) {
	prev := mihomotui.GlobalConfig()
	t.Cleanup(func() { mihomotui.SetGlobalConfig(*prev) })
	cfg := prev.Clone()
	cfg.Mihomo.ExternalController = ""
	mihomotui.SetGlobalConfig(cfg)
	mihomotui.ResetMihomoAPI()
	t.Cleanup(mihomotui.ResetMihomoAPI)

	received, err := consumeTrafficStream(context.Background(), runNow, tview.NewTextView(), newTrafficState())
	if err == nil {
		t.Fatal("未配置 controller 时应返回错误")
	}
	if received {
		t.Error("未配置 controller 时不应标记为已收到数据")
	}
}
