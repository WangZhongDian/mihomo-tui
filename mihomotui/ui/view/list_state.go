package view

import (
	"fmt"
	"strings"
)

// listViewState 是「单行卡片列表」的通用滚动状态。
//
// 订阅页、规则订阅页、内置规则页都是「一列卡片 + 焦点 + 滚动位置」的
// 同一类结构，此前各自实现分页（currentPage + 上一页/下一页），
// 这里把连续滚动的公共部分收敛到一处：
//
//   - scrollTop 是「第几行」，不是「第几页」；
//   - 焦点按**标识**记录（名称或 ID），不用下标：删除/重排后下标会指向
//     别的条目，表现为「高亮莫名其妙跳到另一条」；
//   - 键盘、滚轮、拖动滑条全部走同一组方法，保证焦点与视口永远同步。
//
// 与订阅页的 subViewState 区别：这里不携带业务数据，只存滚动与焦点，
// 调用方每次都把当前列表传进来。这样规则页的纯字符串列表也能复用。
type listViewState struct {
	cursorKey string // 焦点条目的标识
	scrollTop int    // 可视区域顶部所在行号（0 起）
	cursorIdx int    // 辅助下标：焦点条目消失时用它回退到相邻位置
	lastSig   string // 上次渲染签名，用于脏检查
}

// indexOfKey 在 keys 中查找标识下标，不存在返回 -1。
func indexOfKey(keys []string, key string) int {
	if key == "" {
		return -1
	}
	for i, k := range keys {
		if k == key {
			return i
		}
	}
	return -1
}

// normalize 让 cursorKey 指向真实存在的条目。
//
// 焦点条目消失（被删除）时回退到原下标附近的条目，而不是跳到第一条；
// 这样删掉中间一条时，用户的位置不会被打断。
func (s *listViewState) normalize(keys []string) {
	if len(keys) == 0 {
		s.cursorKey = ""
		s.cursorIdx = 0
		s.scrollTop = 0
		return
	}
	if indexOfKey(keys, s.cursorKey) >= 0 {
		return
	}
	idx := s.cursorIdx
	if idx < 0 {
		idx = 0
	}
	if idx >= len(keys) {
		idx = len(keys) - 1
	}
	s.cursorKey = keys[idx]
	s.cursorIdx = idx
}

// clampScroll 让 scrollTop 落在 [0, total-visible]，避免越界。
func (s *listViewState) clampScroll(total, visible int) {
	if visible <= 0 {
		s.scrollTop = 0
		return
	}
	maxTop := total - visible
	if maxTop < 0 {
		maxTop = 0
	}
	if s.scrollTop > maxTop {
		s.scrollTop = maxTop
	}
	if s.scrollTop < 0 {
		s.scrollTop = 0
	}
}

// ensureVisible 调整 scrollTop，保证焦点所在行落在可视区内。
func (s *listViewState) ensureVisible(keys []string, visible int) {
	if visible <= 0 {
		return
	}
	idx := indexOfKey(keys, s.cursorKey)
	if idx < 0 {
		return
	}
	if idx < s.scrollTop {
		s.scrollTop = idx
	}
	if idx >= s.scrollTop+visible {
		s.scrollTop = idx - visible + 1
	}
	s.clampScroll(len(keys), visible)
}

// moveBy 把焦点移动 delta 行（+1 向下、-1 向上）。
// 返回是否真的移动：false 表示已在首/末行，调用方不必重绘。
func (s *listViewState) moveBy(delta, visible int, keys []string) bool {
	if len(keys) == 0 {
		return false
	}
	cur := indexOfKey(keys, s.cursorKey)
	if cur < 0 {
		// 还没有焦点：先落到可视区域首行，不额外移动。
		cur = s.scrollTop
	} else {
		cur += delta
	}
	if cur < 0 || cur >= len(keys) {
		return false
	}
	s.cursorKey = keys[cur]
	s.cursorIdx = cur
	s.ensureVisible(keys, visible)
	return true
}

// scrollTo 把视口移动到 top 行，并把焦点收进可视区。
//
// 用于拖动滑动条：视口位置由用户决定，但焦点也不能留在视口外，
// 否则按一下 ↓ 视口会被焦点拉回去，表现为「拖完又弹回」。
func (s *listViewState) scrollTo(top, visible int, keys []string) {
	s.scrollTop = top
	s.clampScroll(len(keys), visible)
	s.snapCursorIntoView(keys, visible)
}

// snapCursorIntoView 把焦点拉到可视区内，但只在必要时移动。
// 与 ensureVisible 相反：这里优先保证「视口不动 → 调整焦点」。
func (s *listViewState) snapCursorIntoView(keys []string, visible int) {
	if visible <= 0 || len(keys) == 0 {
		return
	}
	cur := indexOfKey(keys, s.cursorKey)
	if cur >= s.scrollTop && cur < s.scrollTop+visible {
		return
	}
	target := s.scrollTop
	if cur >= 0 && cur >= s.scrollTop+visible {
		target = s.scrollTop + visible - 1
	}
	if target < 0 {
		target = 0
	}
	if target >= len(keys) {
		target = len(keys) - 1
	}
	s.cursorKey = keys[target]
	s.cursorIdx = target
}

// focusLast 把焦点移到末尾并让视口跟过去（新建/导入后跳到新条目）。
func (s *listViewState) focusLast(keys []string, visible int) {
	if len(keys) == 0 {
		return
	}
	s.cursorKey = keys[len(keys)-1]
	s.cursorIdx = len(keys) - 1
	s.ensureVisible(keys, visible)
}

// focusIndex 返回焦点条目的下标，无焦点时返回 -1。
func (s *listViewState) focusIndex(keys []string) int {
	return indexOfKey(keys, s.cursorKey)
}

// listSignature 汇总影响渲染的输入：滚动位置、可视行数与各卡片正文。
// 签名不变说明画面完全一致，可以跳过整个重建。
func listSignature(texts []string, scrollTop, visible int, cursorKey string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "t=%d;v=%d;c=%q;", scrollTop, visible, cursorKey)
	for _, text := range texts {
		sb.WriteString(text)
		sb.WriteByte('\x1f')
	}
	return sb.String()
}

// tableScrollStatus 把表格的滚动偏移换算成「第几条到第几条」。
//
// Table 的第 0 行是表头，数据行从 1 开始；滚动后表头会滚走，
// 此时可视区首行就是数据行本身，因此起点取 max(scrollTop, 1)。
func tableScrollStatus(scrollTop, visibleRows, total int) (start, end int) {
	if total == 0 {
		return 0, 0
	}
	start = max(scrollTop, 1)
	end = min(scrollTop+visibleRows-1, total)
	if end < start {
		end = start
	}
	return start, end
}

// maxTableOffset 返回表格滚动偏移的上限。
//
// Table.Clear() 会保留 rowOffset，而 tview 的 Table.Draw 只夹取 columnOffset，
// 不会在行数变少时把 rowOffset 拉回合法范围（见 table.go 的末段）。
// 连接数从几百掉到几条时，偏移若仍停在 200，用户会看到一片空白，
// 表现为「连接列表突然全空了」。这里补上这一步。
func maxTableOffset(rows, height int) int {
	return max(rows-height, 0)
}
