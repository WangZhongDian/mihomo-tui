package widget

import (
	"fmt"
	"strings"

	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
)

// 延迟分档阈值（毫秒）。分档含义：
//
//	delay <= 200       绿色（快）
//	200 < delay <= 400 蓝色（正常）
//	400 < delay <= 600 黄色（偏慢）
//	delay > 600        红色（慢）
//
// 边界归入较快的档位，避免 200ms 这种整数边界出现"刚过 200 就变蓝"的跳变歧义。
const (
	DelayFastThresholdMs    = 200
	DelayNormalThresholdMs  = 400
	DelaySlowThresholdMs    = 600
	delayTimeoutDisplayText = "timeout"
)

// DelayColor 根据延迟值返回对应的颜色标签
func DelayColor(delay int) string {
	switch {
	case delay == core.DelayUntested:
		return core.ColorMuted
	case delay == core.DelayTesting:
		return core.ColorWarn
	case delay == core.DelayTimeout:
		return core.ColorError
	case delay < 0:
		return core.ColorMuted
	case delay <= DelayFastThresholdMs:
		return core.ColorOK
	case delay <= DelayNormalThresholdMs:
		return core.ColorInfo
	case delay <= DelaySlowThresholdMs:
		return core.ColorWarn
	default:
		return core.ColorError
	}
}

// DelayText 根据延迟值返回对应的显示文本
func DelayText(delay int) string {
	switch delay {
	case core.DelayUntested:
		return kit.T("proxy.delay.untested")
	case core.DelayTesting:
		return kit.T("proxy.delay.testing")
	case core.DelayTimeout:
		return delayTimeoutDisplayText
	default:
		if delay >= 0 {
			return fmt.Sprintf("%dms", delay)
		}
		return kit.T("proxy.delay.unknown")
	}
}

// ProgressBar 生成进度条字符串。
// 用圆头字符收尾，视觉上比纯方块更接近现代 UI 的进度条。
func ProgressBar(width int, percent float64) string {
	if width <= 0 {
		return ""
	}
	filled := 0
	if percent > 0 {
		filled = min(int(percent/100*float64(width)), width)
	}
	var sb strings.Builder
	sb.WriteString("[" + core.ColorInfo + "]")
	sb.WriteString(strings.Repeat("━", filled))
	if filled > 0 && filled < width {
		// 已填充部分的末端用圆头收口。
		sb.WriteString("╸")
	}
	sb.WriteString("[-][" + core.ColorMuted + "]")
	remaining := width - filled
	if filled > 0 && filled < width {
		remaining--
	}
	sb.WriteString(strings.Repeat("─", max(remaining, 0)))
	sb.WriteString("[-]")
	return sb.String()
}
