package view

import (
	"testing"

	"mihomotui/mihomotui/core"
)

// newKeys 构造 N 个顺序标识，模拟规则/订阅列表。
func newKeys(n int) []string {
	keys := make([]string, n)
	for i := range keys {
		keys[i] = string(rune('a' + i))
	}
	return keys
}

// 空焦点时按 ↓ 应落到可视区首行，而不是数组第一个之外的位置。
func TestListStateMoveFromEmptyFocus(t *testing.T) {
	keys := newKeys(5)
	s := &listViewState{scrollTop: 2}
	if !s.moveBy(1, 2, keys) {
		t.Fatal("空焦点时应能移动")
	}
	if s.cursorKey != "c" {
		t.Fatalf("焦点应落在第 3 个(c)，实际 %q", s.cursorKey)
	}
}

// 向下移动时必须让视口跟随，焦点不能滚出可视区。
func TestListStateEnsureVisibleDown(t *testing.T) {
	keys := newKeys(10)
	s := &listViewState{cursorKey: "a"}
	for i := 0; i < 5; i++ {
		if !s.moveBy(1, 3, keys) {
			t.Fatalf("第 %d 次下移失败", i+1)
		}
	}
	if s.cursorKey != "f" {
		t.Fatalf("焦点应为第 6 个(f)，实际 %q", s.cursorKey)
	}
	// 焦点行号 5，可视 3 行 → scrollTop 必须是 3。
	if s.scrollTop != 3 {
		t.Fatalf("滚动位置应为 3，实际 %d", s.scrollTop)
	}
}

// 到达首/末行返回 false，调用方据此跳过重绘。
func TestListStateMoveStopsAtBounds(t *testing.T) {
	keys := newKeys(3)
	s := &listViewState{cursorKey: "a"}
	if s.moveBy(-1, 2, keys) {
		t.Fatal("已在首行，向上不应移动")
	}
	s.cursorKey = "c"
	if s.moveBy(1, 2, keys) {
		t.Fatal("已在末行，向下不应移动")
	}
}

// 拖动滑条是自由浏览：视口由用户决定，但焦点必须被收进可视区，
// 否则下一个 ↓ 会把视口拉回焦点处。
func TestListStateScrollToSnapsCursor(t *testing.T) {
	keys := newKeys(10)
	s := &listViewState{cursorKey: "a"}
	s.scrollTo(7, 3, keys)
	if s.scrollTop != 7 {
		t.Fatalf("滚动位置应为 7，实际 %d", s.scrollTop)
	}
	idx := indexOfKey(keys, s.cursorKey)
	if idx < 7 || idx > 9 {
		t.Fatalf("焦点应被收进可视区 7..9，实际下标 %d", idx)
	}
}

// 越界滚动必须收敛。
func TestListStateClampScroll(t *testing.T) {
	s := &listViewState{scrollTop: 99}
	s.clampScroll(5, 3)
	if s.scrollTop != 2 {
		t.Fatalf("应收敛到 2，实际 %d", s.scrollTop)
	}
	s.scrollTop = -5
	s.clampScroll(5, 3)
	if s.scrollTop != 0 {
		t.Fatalf("应收敛到 0，实际 %d", s.scrollTop)
	}
}

// 删除焦点条目后应回退到原位置附近，而不是跳到第一条。
// 这是「上移/下移内置规则后焦点跟着走」的同一套机制。
func TestListStateNormalizeKeepsPosition(t *testing.T) {
	keys := newKeys(5)
	s := &listViewState{cursorKey: "c", cursorIdx: 2}
	next := append(append([]string{}, keys[:2]...), keys[3:]...)
	s.normalize(next)
	if s.cursorKey != "d" {
		t.Fatalf("删除后焦点应回退到相邻条目 d，实际 %q", s.cursorKey)
	}
}

// 列表清空时不能留下悬空焦点。
func TestListStateNormalizeEmpty(t *testing.T) {
	s := &listViewState{cursorKey: "a", scrollTop: 5}
	s.normalize(nil)
	if s.cursorKey != "" || s.scrollTop != 0 {
		t.Fatalf("空列表应收敛焦点与滚动，实际 cursor=%q top=%d", s.cursorKey, s.scrollTop)
	}
}

// 导入新条目后应把焦点与视口一起带到末尾。
func TestListStateFocusLast(t *testing.T) {
	keys := newKeys(10)
	s := &listViewState{cursorKey: "a"}
	s.focusLast(keys, 3)
	if s.cursorKey != "j" {
		t.Fatalf("焦点应落到末条 j，实际 %q", s.cursorKey)
	}
	if s.scrollTop != 7 {
		t.Fatalf("滚动位置应为 7，实际 %d", s.scrollTop)
	}
}

// 签名必须对滚动位置、焦点、正文都敏感，否则会出现「滚了但画面不动」。
func TestListSignatureSensitivity(t *testing.T) {
	base := listSignature([]string{"a", "b"}, 0, 3, "x")
	if base == listSignature([]string{"a", "b"}, 1, 3, "x") {
		t.Fatal("滚动位置变化必须改变签名")
	}
	if base == listSignature([]string{"a", "b"}, 0, 3, "y") {
		t.Fatal("焦点变化必须改变签名")
	}
	if base == listSignature([]string{"a", "c"}, 0, 3, "x") {
		t.Fatal("正文变化必须改变签名")
	}
	if base != listSignature([]string{"a", "b"}, 0, 3, "x") {
		t.Fatal("完全一致的输入应得到相同签名")
	}
}

// 内置规则的标识必须是 ID 而不是下标：上移/下移会改变下标，
// 用下标做焦点会让高亮跟着"位置"而不是"那条规则"走。
func TestBuiltInKeysUseStableID(t *testing.T) {
	cfg := builtInRuleFixture(3)
	keys := builtInRuleKeys(cfg)
	if len(keys) != 3 {
		t.Fatalf("应提取 3 个标识，实际 %d", len(keys))
	}
	// ID 与下标无关，交换顺序后仍能定位同一条规则。
	cfg.BuiltInRules[0], cfg.BuiltInRules[1] = cfg.BuiltInRules[1], cfg.BuiltInRules[0]
	after := builtInRuleKeys(cfg)
	if after[0] != keys[1] || after[1] != keys[0] {
		t.Fatalf("交换后标识应随之交换，期望 %v 实际 %v", []string{keys[1], keys[0], keys[2]}, after)
	}
}

// builtInRuleFixture 构造 n 条内置规则，供标识测试使用。
func builtInRuleFixture(n int) *core.Config {
	cfg := &core.Config{}
	for i := 0; i < n; i++ {
		cfg.BuiltInRules = append(cfg.BuiltInRules, core.BuiltInRule{
			ID:   string(rune('a' + i)),
			Name: "规则" + string(rune('A'+i)),
			Kind: core.BuiltInRuleLiteral,
			Rule: "DOMAIN,x.com,DIRECT",
		})
	}
	return cfg
}

// 规则列表页状态栏：滚动位置换算成"第几条到第几条"。
func TestTableScrollStatus(t *testing.T) {
	// 顶部：可见 1..(visible-1)，第 0 行是表头。
	if s, e := tableScrollStatus(0, 10, 100); s != 1 || e != 9 {
		t.Fatalf("顶部范围应为 1-9，实际 %d-%d", s, e)
	}
	// 滚动到第 20 行：数据从第 20 条开始（表头已滚走）。
	if s, e := tableScrollStatus(20, 10, 100); s != 20 || e != 29 {
		t.Fatalf("滚动后范围应为 20-29，实际 %d-%d", s, e)
	}
	// 接近末尾：end 不能超过总数。
	if s, e := tableScrollStatus(95, 10, 100); s != 95 || e != 100 {
		t.Fatalf("末尾范围应为 95-100，实际 %d-%d", s, e)
	}
	// 空列表。
	if s, e := tableScrollStatus(0, 10, 0); s != 0 || e != 0 {
		t.Fatalf("空列表应为 0-0，实际 %d-%d", s, e)
	}
}

// 表格滚动偏移上限：数据骤减时必须收敛，否则用户看到一片空白。
//
// 真实场景：连接列表每 2 秒刷新，连接数从 300 掉到 5 条时，
// Table.Clear() 保留了 rowOffset=200，而 tview 不会自己夹取，
// 于是整屏空白 —— 看起来像「连接全丢了」。
func TestMaxTableOffset(t *testing.T) {
	// 行数远大于可视高度：上限 = 行数 - 高度。
	if got := maxTableOffset(300, 20); got != 280 {
		t.Fatalf("应有上限 280，实际 %d", got)
	}
	// 数据骤减到 5 行：上限应为 0（全部可见，不能滚）。
	if got := maxTableOffset(5, 20); got != 0 {
		t.Fatalf("5 行 20 高时应为 0，实际 %d", got)
	}
	// 恰好一屏。
	if got := maxTableOffset(20, 20); got != 0 {
		t.Fatalf("恰好一屏时应为 0，实际 %d", got)
	}
	// 高度未知（首帧）时保守取 1，避免除零类的退化。
	if got := maxTableOffset(0, 0); got != 0 {
		t.Fatalf("空表应为 0，实际 %d", got)
	}
}
