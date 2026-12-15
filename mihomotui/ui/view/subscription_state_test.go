package view

import (
	"testing"
)

// 历史配置可能没有稳定 ID，此时用名称作为标识。
// 这是订阅页特有的兜底规则，与规则页（名称/ID 一定有值）不同。
func TestSubIdentFallsBackToName(t *testing.T) {
	sub := &Subscription{Name: "老订阅"}
	if got := subIdent(sub); got != "老订阅" {
		t.Fatalf("无 ID 时应退回名称，实际 %q", got)
	}
	if got := subIdent(&Subscription{ID: "id-1", Name: "名称"}); got != "id-1" {
		t.Fatalf("有 ID 时应优先用 ID，实际 %q", got)
	}
}

// subKeys 必须与 subIdent 保持一致：焦点标识与查找入口用同一套规则，
// 否则会出现"记下的标识查不到对应条目"。
func TestSubKeysMatchSubIdent(t *testing.T) {
	subs := []Subscription{
		{ID: "id-a", Name: "甲"},
		{Name: "乙"}, // 无 ID，退回名称
	}
	keys := subKeys(subs)
	if keys[0] != "id-a" || keys[1] != "乙" {
		t.Fatalf("标识提取错误: %v", keys)
	}
	// 用 subKeys 生成的标识必须能被 indexOfSub 查回来。
	for i, key := range keys {
		if got := indexOfSub(subs, key); got != i {
			t.Fatalf("标识 %q 应查到下标 %d，实际 %d", key, i, got)
		}
	}
}

// 删除当前焦点订阅后，焦点应回退到原位置附近而不是跳到第一条。
// 用真实的 Subscription 列表走一遍完整路径。
func TestSubscriptionFocusSurvivesDelete(t *testing.T) {
	subs := []Subscription{
		{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}, {ID: "e"},
	}
	state := &listViewState{cursorKey: "c", cursorIdx: 2}
	// 删掉 c 本身。
	next := append(append([]Subscription{}, subs[:2]...), subs[3:]...)
	state.normalize(subKeys(next))
	if state.cursorKey != "d" {
		t.Fatalf("删除后焦点应回退到相邻条目 d，实际 %q", state.cursorKey)
	}
}
