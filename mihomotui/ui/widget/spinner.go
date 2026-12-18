package widget

import (
	"sync"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/ui/kit"
)

// 转圈动画的帧序列。
//
// 用 Braille 点阵（盲文）：每帧只占 1 格，比 "|/-\" 这类 ASCII 更细，
// 在等宽字体里不会让状态栏文字左右抖动。所有字符宽度都是 1。
var spinnerFrames = []rune{'⠋', '⠙', '⠹', '⠸', '⠼', '⠴', '⠦', '⠧', '⠇', '⠏'}

// 全局动画钟。
//
// 每个"正在运行"指示器各自起一条定时器是错的：一次强制更新 GeoIP + GeoSite
// 就有两个，再加上按钮忙碌态，会得到 N 条定时器、每帧 N 次整屏重绘请求。
// 终端重绘不便宜，所以这里只保留一条钟：frame 全局共享，所有指示器读同一个值。
var (
	animMu       sync.Mutex
	animFrame    int
	animActive   int
	animStop     chan struct{}
	animInterval = 100 * time.Millisecond
)

// startAnimation 注册一个动画使用者。返回的取消函数是幂等的。
//
// 第一个使用者到来时启动钟，最后一个离开时停掉——空闲时进程里不该有
// 任何定时器在跑。
func startAnimation() func() {
	animMu.Lock()
	animActive++
	if animActive == 1 {
		stop := make(chan struct{})
		animStop = stop
		animFrame = 0
		go animationLoop(stop, animInterval)
	}
	animMu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			animMu.Lock()
			animActive--
			if animActive <= 0 {
				animActive = 0
				if animStop != nil {
					close(animStop)
					animStop = nil
				}
			}
			animMu.Unlock()
		})
	}
}

// animationLoop 推进帧号并请求重绘，直到所有使用者都取消。
func animationLoop(stop chan struct{}, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			animMu.Lock()
			animFrame = (animFrame + 1) % len(spinnerFrames)
			animMu.Unlock()
			requestButtonRedraw()
		}
	}
}

// currentFrameIndex 返回当前帧下标（调用方需自行判断是否在动）。
func currentFrameIndex() int {
	animMu.Lock()
	defer animMu.Unlock()
	return animFrame
}

// animationRunning 报告是否还有组件在动。测试用它验证"停干净了"。
func animationRunning() bool {
	animMu.Lock()
	defer animMu.Unlock()
	return animActive > 0
}

// Spinner 是一个单格的"正在运行"指示器，配合文字使用。
//
// 为什么不用 TextView 反复 SetText：那样每次都要重建文本、走一遍 tview
// 标签解析，而且调用方得自己管定时器和停止条件——漏停就会一直重绘。
// 这里把帧推进与停止交给全局钟，组件本身只记一个布尔量。
//
// 它不绑定任何具体业务，业务侧的忙碌态都通过 Busy 或 Button.SetBusy 使用。
type Spinner struct {
	*tview.Box

	mu      sync.Mutex
	running bool
	cancel  func()
}

// NewSpinner 创建一个停止状态的转圈指示器。
func NewSpinner() *Spinner {
	s := &Spinner{Box: tview.NewBox()}
	s.SetBorder(false)
	return s
}

// Running 返回是否正在转。
func (s *Spinner) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// Start 开始转圈。重复调用幂等（不会叠加时钟引用）。
func (s *Spinner) Start() *Spinner {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return s
	}
	s.running = true
	s.cancel = startAnimation()
	requestButtonRedraw()
	return s
}

// Stop 停止转圈。重复调用安全。
func (s *Spinner) Stop() *Spinner {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return s
	}
	s.running = false
	cancel := s.cancel
	s.cancel = nil
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	requestButtonRedraw()
	return s
}

// Draw 绘制当前帧。停止时只清空自己的格子。
func (s *Spinner) Draw(screen tcell.Screen) {
	s.Box.DrawForSubclass(screen, s)
	x, y, width, height := s.GetInnerRect()
	if width <= 0 || height <= 0 {
		return
	}

	s.mu.Lock()
	running := s.running
	s.mu.Unlock()

	row := y + height/2
	style := tcell.StyleDefault.Background(kit.ColorSurface).Foreground(kit.ColorAccent).Bold(true)
	glyph := ' '
	if running {
		glyph = spinnerFrames[currentFrameIndex()]
	}
	for i := 0; i < width; i++ {
		ch := ' '
		if i == 0 {
			ch = glyph
		}
		screen.SetContent(x+i, row, ch, nil, style)
	}
}

// Frame 返回当前帧字符（停止时为空串），供测试与纯文本渲染使用。
func (s *Spinner) Frame() string {
	s.mu.Lock()
	running := s.running
	s.mu.Unlock()
	if !running {
		return ""
	}
	return string(spinnerFrames[currentFrameIndex()])
}

// Width 返回指示器需要的列数（恒为 1）。
func (s *Spinner) Width() int { return 1 }
