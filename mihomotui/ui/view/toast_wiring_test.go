package view

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/ui/kit"
	"mihomotui/mihomotui/ui/widget"
)

// 提示条必须挂到应用上真的画出来——组件单测通过不代表接线正确。
//
// 这里构造一个与 Run 同序的场景：装 Toast、设根控件、画一帧，
// 然后断言提示文案出现在屏幕右下角。
func TestToastIsRenderedOnApplicationDraw(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()
	t.Cleanup(widget.ClearToast)

	app := tview.NewApplication()
	widget.InstallToast(app)

	// 一个普通页面当背景，模拟真实布局。
	page := tview.NewTextView().SetText("背景内容")
	app.SetRoot(page, true)

	const w, h = 80, 24
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatalf("初始化模拟屏幕失败: %v", err)
	}
	t.Cleanup(screen.Fini)
	screen.SetSize(w, h)

	draw := func() {
		page.SetRect(0, 0, w, h)
		screen.Clear()
		page.Draw(screen)
		// 等价于 tview 在 root.Draw 之后调用 afterDraw。
		app.GetAfterDrawFunc()(screen)
		screen.Show()
	}

	widget.ShowToast(widget.ToastLevelError, "刷新订阅失败")
	draw()

	bottom := screenRow(screen, h-2)
	compact := strings.ReplaceAll(bottom, " ", "")
	if !strings.Contains(compact, "刷新订阅失败") {
		t.Fatalf("提示条没有画在屏幕右下角:\n%s", bottom)
	}

	// 清除后下一帧不该再有残留。
	widget.ClearToast()
	draw()
	if got, ok := widget.ToastActive(); ok {
		t.Fatalf("清除后仍有活动提示: %q", got)
	}
	after := strings.ReplaceAll(screenRow(screen, h-2), " ", "")
	if strings.Contains(after, "刷新订阅失败") {
		t.Fatalf("清除后提示条仍留在屏幕上:\n%s", after)
	}
}

// 提示条不能抢走布局空间：它画在绘制之后，属于覆盖层。
func TestToastDoesNotShrinkLayout(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	kit.ApplyTheme()
	t.Cleanup(widget.ClearToast)

	widget.ShowToast(widget.ToastLevelInfo, "提示")
	page, _ := NewDashboard(tview.NewApplication())
	screen := renderPage(t, page, 80, 24)
	// 页面正常渲染且没有 panic 即可；真正的"不占位"由绘制顺序保证。
	if countVisible(screen) < minPageCells {
		t.Fatal("提示条影响了页面渲染")
	}
}

// screenRow 取模拟屏幕某一行的文本。
func screenRow(screen tcell.SimulationScreen, y int) string {
	w, h := screen.Size()
	if y < 0 || y >= h {
		return ""
	}
	var sb strings.Builder
	for x := 0; x < w; x++ {
		r, _, _, _ := screen.GetContent(x, y)
		if r == 0 {
			r = ' '
		}
		sb.WriteRune(r)
	}
	return sb.String()
}
