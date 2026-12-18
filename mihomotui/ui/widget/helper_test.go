package widget

import (
	"testing"

	"mihomotui/mihomotui/i18n"
	"mihomotui/mihomotui/ui/kit"
)

// useTestLanguage isolates UI tests from the process-wide localizer and the
// locale of the machine running the suite. Do not run such tests in parallel.
func useTestLanguage(t *testing.T, language string) {
	t.Helper()
	previous := i18n.Language()
	i18n.SetLanguage(language)
	t.Cleanup(func() { i18n.SetLanguage(previous) })
}

// useTestTheme 应用调色板：断言背景色前必须先跑一次，否则读到的是
// tcell 默认色而不是本项目的语义色。
func useTestTheme(t *testing.T) {
	t.Helper()
	kit.ApplyTheme()
}
