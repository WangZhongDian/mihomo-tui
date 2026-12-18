package widget

import (
	"github.com/rivo/tview"
)

// TabBar 是顶部/卡片内的分段切换控件：一排等宽、铺满的按钮，只有一个处于
// "选中"外观。它解决的是原先各页面各写一遍的重复逻辑：
//
//	btn.SetLabel("[" + label + "]")   // 用方括号假装高亮（会被 tview 当标签吞掉）
//	btn.SetLabel(" " + label + " ")
//
// 那种做法既不可靠（英文标签 `[List]` 会被解析成样式标签，整段消失），
// 也无法表达"选中"与"焦点"的区别。TabBar 把两者分开：
//   - 选中：哪个 tab 正在生效，用低对比底色 + 强调色文字；
//   - 焦点：键盘/鼠标当前落在哪个 tab，用强调色填充。
type TabBar struct {
	*tview.Flex

	buttons []*Button
	active  int
}

// NewTabBar 创建一个空的 TabBar。用 Add 追加 tab，用 SetActive 指定初始选中项。
func NewTabBar() *TabBar {
	return &TabBar{Flex: tview.NewFlex()}
}

// Add 追加一个 tab，返回其按钮以便后续设样式。onSelect 在用户点击/回车时调用，
// 调用前 TabBar 已把该项置为选中态，因此回调里不必再调 SetActive。
func (t *TabBar) Add(label string, onSelect func()) *Button {
	index := len(t.buttons)
	btn := NewButton(label).SetFill(true)
	btn.SetSelectedFunc(func() {
		t.SetActive(index)
		if onSelect != nil {
			onSelect()
		}
	})
	t.buttons = append(t.buttons, btn)
	t.Flex.AddItem(btn, 0, 1, index == 0)
	return btn
}

// SetActive 设置当前选中的 tab 下标。越界时忽略。
func (t *TabBar) SetActive(index int) {
	if index < 0 || index >= len(t.buttons) {
		return
	}
	t.active = index
	for i, btn := range t.buttons {
		btn.SetSelected(i == index)
	}
}

// GetActive 返回当前选中的 tab 下标。
func (t *TabBar) GetActive() int { return t.active }

// SetLabel 更新某个 tab 的文字（例如状态标记变化）。越界时忽略。
func (t *TabBar) SetLabel(index int, label string) {
	if index < 0 || index >= len(t.buttons) {
		return
	}
	t.buttons[index].SetLabel(label)
}

// SetTabDisabled 设置某个 tab 是否禁用。
func (t *TabBar) SetTabDisabled(index int, disabled bool) {
	if index < 0 || index >= len(t.buttons) {
		return
	}
	t.buttons[index].SetDisabled(disabled)
}
