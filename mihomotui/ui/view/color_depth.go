package view

import (
	"os"

	"github.com/gdamore/tcell/v2"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
)

// applyDetectedColorDepth 探测终端支持的色深并重设调色板，返回实际档位。
//
// 为什么必须在 Run 里做而不是只调 kit.ApplyTheme()：
//
// 真彩色调色板是一组低饱和的十六进制值（深蓝灰底 + 青紫强调）。tcell 在
// 色深不足时会用 CIE76 距离把这些值塞进最近的槽位，而 8 色终端只有
// black/maroon/green/olive/navy/purple/teal/silver：
//
//	#161a23（背景） -> black
//	#2d3646（边框） -> black
//	#7aa2f7（强调） -> silver
//
// 背景与边框变成同一个 black，**所有卡片轮廓、分隔线、卡片底色全部消失**，
// 界面只剩文字散落在黑色背景上：这正是 Web 终端（1Panel / xterm.js 等，
// 常以 TERM=xterm 启动，即 8 色）里看到的外观异常。
//
// tcell.NewScreen() 只查询 terminfo、不操作终端，因此在 Init 前调用是安全的；
// 必须在 newMainLayout 之前完成，因为控件的配色在构造时就固化了。
func applyDetectedColorDepth() string {
	colors := detectColorDepth()
	tier := kit.ApplyThemeForColors(colors)
	core.Infof("终端配色档位: %s (colors=%d, TERM=%s, COLORTERM=%s)", tier, colors, os.Getenv("TERM"), os.Getenv("COLORTERM"))
	return tier
}

// detectColorDepth 返回终端色深；无法探测时保守返回 16（而不是真彩色），
// 让界面退回可见的 ANSI 调色板，而不是退化成一整片同色。
func detectColorDepth() int {
	// 用户可显式覆盖，便于在异常终端上排查。
	switch os.Getenv("MIHOMO_TUI_COLORS") {
	case "8":
		return 8
	case "16":
		return 16
	case "256":
		return 256
	case "truecolor":
		return 1 << 24
	}
	// tcell 只有在屏幕 Init 之后才会据 COLORTERM 置位 truecolor，
	// 而我们必须在 Init 前定好调色板，所以这里自己判断一次。
	switch os.Getenv("COLORTERM") {
	case "truecolor", "24bit", "24-bit":
		return 1 << 24
	}
	if colors := screenColorDepth(); colors > 0 {
		return colors
	}
	return 16
}

// screenColorDepth 用 tcell 解析当前 TERM 的 terminfo 得到色数。
//
// 这里刻意不用 screen.Colors()：那需要一个已 Init 的 Screen，而 Init 会
// 真正进入备用屏幕并切换 raw 模式——主题此时就必须定型了。
// tcell.NewScreen 的内部实现同样来自 terminfo，二者色数一致。
func screenColorDepth() int {
	screen, err := tcell.NewScreen()
	if err != nil || screen == nil {
		return 0
	}
	return screen.Colors()
}
