package widget

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

// Spinner 的帧必须落在全局动画钟上，并且 Start/Stop 要真的开关钟。
//
// 之所以单独测这一点：如果 Start 忘了注册、或 Stop 忘了释放，进程里就会
// 留下一条永不停止的定时器，持续请求整屏重绘——在 TUI 里表现为"什么都不
// 做也一直占 CPU"。
func TestSpinnerStartStopControlsAnimationClock(t *testing.T) {
	useTestTheme(t)

	s := NewSpinner()
	if s.Running() {
		t.Fatal("新建的 Spinner 不应处于运行态")
	}
	if animationRunning() {
		t.Fatal("没有 Spinner 运行时全局钟不该在跑")
	}

	s.Start()
	if !s.Running() {
		t.Fatal("Start 后应处于运行态")
	}
	if !animationRunning() {
		t.Fatal("Start 后全局钟应在跑")
	}

	s.Stop()
	if s.Running() {
		t.Fatal("Stop 后应回到静止态")
	}
	if animationRunning() {
		t.Fatal("最后一个 Spinner 停止后全局钟必须停掉")
	}
}

// Start/Stop 必须幂等：重复调用不能把引用计数算错，
// 否则要么钟停不下来，要么别的 Spinner 还在转却被停掉。
func TestSpinnerStartStopIdempotent(t *testing.T) {
	useTestTheme(t)

	a := NewSpinner()
	b := NewSpinner()

	a.Start()
	a.Start() // 重复
	b.Start()

	a.Stop()
	if !b.Running() {
		t.Fatal("另一个 Spinner 仍在运行，不该被影响")
	}
	if !animationRunning() {
		t.Fatal("还有使用者时全局钟不能停")
	}

	b.Stop()
	b.Stop() // 重复
	if animationRunning() {
		t.Fatal("全部停止后全局钟仍未停下")
	}
}

// 停止态不产生任何字符，运行态必须产出 1 格符号。
func TestSpinnerFrameOnlyWhenRunning(t *testing.T) {
	useTestTheme(t)

	s := NewSpinner()
	if got := s.Frame(); got != "" {
		t.Fatalf("停止态 Frame 应为空，实际 %q", got)
	}
	defer s.Stop()

	s.Start()
	frame := s.Frame()
	if frame == "" {
		t.Fatal("运行态应有帧字符")
	}
	if width := len([]rune(frame)); width != 1 {
		t.Fatalf("帧字符应占 1 个 rune，实际 %q (%d)", frame, width)
	}
	if !strings.ContainsRune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏", []rune(frame)[0]) {
		t.Fatalf("帧字符不在预期集合内: %q", frame)
	}
}

// 帧会随时间推进：否则"转圈"就是一张静止的图。
func TestSpinnerFrameAdvances(t *testing.T) {
	useTestTheme(t)

	s := NewSpinner()
	s.Start()
	defer s.Stop()

	// 全局钟 100ms 一帧，等两帧以上必定换过字符。
	first := s.Frame()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if s.Frame() != first {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("等待 2 秒后帧仍停在 %q，动画没有推进", first)
}

// 空组件（还没有矩形）绘制时不能 panic。
func TestSpinnerDrawWithoutRect(t *testing.T) {
	useTestTheme(t)
	s := NewSpinner()
	s.Start()
	defer s.Stop()

	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(1, 1)
	// 不调用 SetRect：矩形为零值时绘制应直接返回，而不是越界写。
	s.Draw(screen)
}
