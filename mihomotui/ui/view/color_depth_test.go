package view

import "testing"

// 色深探测必须覆盖真实 Web 终端最常见的几种组合。
//
// 关键一条：`TERM=xterm` 拿到的是 **8 色**（tcell 的 xterm terminfo 就是 8 色），
// 这正是 1Panel / xterm.js 这类终端出现"边框全消失"的前提。
func TestDetectColorDepthMatrix(t *testing.T) {
	cases := []struct {
		term      string
		colorterm string
		override  string
		want      int
		because   string
	}{
		{term: "xterm", want: 8, because: "Web 终端的默认 TERM 只有 8 色"},
		{term: "xterm-256color", want: 256, because: "显式 256color"},
		{term: "xterm", colorterm: "truecolor", want: 1 << 24, because: "COLORTERM 声明真彩色"},
		{term: "xterm-256color", colorterm: "24bit", want: 1 << 24, because: "24bit 等价于真彩色"},
		{term: "linux", want: 8, because: "Linux 控制台"},
		{term: "xterm-256color", override: "8", want: 8, because: "用户强制档位优先"},
		{term: "xterm", override: "truecolor", want: 1 << 24, because: "用户强制档位优先"},
	}
	for _, c := range cases {
		t.Setenv("TERM", c.term)
		t.Setenv("COLORTERM", c.colorterm)
		if c.override != "" {
			t.Setenv("MIHOMO_TUI_COLORS", c.override)
		}
		if got := detectColorDepth(); got != c.want {
			t.Errorf("TERM=%q COLORTERM=%q override=%q -> %d, want %d（%s）",
				c.term, c.colorterm, c.override, got, c.want, c.because)
		}
	}
}
