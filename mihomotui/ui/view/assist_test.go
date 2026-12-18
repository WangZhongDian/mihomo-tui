package view

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/rivo/uniseg"
)

// 测试辅助：把动态颜色文本渲染到模拟屏幕，返回每行实际内容。
func renderText(t *testing.T, text string, width, height int) []string {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatalf("init simulation screen: %v", err)
	}
	defer screen.Fini()
	screen.SetSize(width, height)
	tv := tview.NewTextView().SetDynamicColors(true).SetText(text)
	tv.SetRect(0, 0, width, height)
	tv.Draw(screen)
	screen.Show()
	cells, w, h := screen.GetContents()
	lines := make([]string, 0, h)
	for y := 0; y < h; y++ {
		var sb strings.Builder
		for x := 0; x < w; x++ {
			cell := cells[y*w+x]
			if len(cell.Runes) == 0 {
				sb.WriteRune(' ')
				continue
			}
			content := string(cell.Runes)
			sb.WriteString(content)
			x += uniseg.StringWidth(content) - 1
		}
		lines = append(lines, strings.TrimRight(sb.String(), " "))
	}
	return lines
}
