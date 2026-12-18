package view

import (
	"testing"

	"mihomotui/mihomotui/core"
)

// withDefaultGroup 临时设置默认代理策略与运行模式，测试结束后恢复。
func withDefaultGroup(t *testing.T, mode, group string) {
	t.Helper()
	prev := *core.GlobalConfig()
	cfg := prev.Clone()
	cfg.ProxyMode = mode
	cfg.DefaultProxyGroup = group
	core.SetGlobalConfig(cfg)
	t.Cleanup(func() { core.SetGlobalConfig(prev) })
}

// selectorGroup 构造指定类型的策略组。
func selectorGroup(name, groupType string, nodes ...core.ProxyNode) core.ProxyGroup {
	return core.ProxyGroup{Name: name, Type: groupType, Nodes: nodes}
}

// 进入代理页时应展示「配置里真正生效的组」，而不是字母序第一个。
//
// GetProxyGroups 按组名字母序返回，Auto 恒在首位。历史上 normalizeGroup
// 在没有当前组时直接取 groups[0]，于是用户把默认策略设成 Fallback 后，
// 代理页仍然永远停在 Auto 上。
func TestDefaultGroupFollowsConfiguredPolicy(t *testing.T) {
	withDefaultGroup(t, "rule", "Fallback")

	state := &proxyViewState{}
	state.applyServerGroups([]core.ProxyGroup{
		selectorGroup("Auto", "URLTest", node("a", 100)),
		selectorGroup("Fallback", "Fallback", node("b", 200)),
		selectorGroup("Load-Balance", "LoadBalance", node("c", 300)),
	})
	if state.groupName != "Fallback" {
		t.Fatalf("默认应展示 Fallback，实际 %q", state.groupName)
	}
}

// 默认策略配成 Load-Balance 时同理，且不依赖组的排列顺序。
func TestDefaultGroupLoadBalanceRegardlessOfOrder(t *testing.T) {
	withDefaultGroup(t, "rule", "Load-Balance")

	state := &proxyViewState{}
	state.applyServerGroups([]core.ProxyGroup{
		selectorGroup("Auto", "URLTest", node("a", 100)),
		selectorGroup("Load-Balance", "LoadBalance", node("b", 200)),
	})
	if state.groupName != "Load-Balance" {
		t.Fatalf("默认应展示 Load-Balance，实际 %q", state.groupName)
	}
}

// global 模式下真正承载流量的是 mihomo 内置的 GLOBAL 组。
func TestDefaultGroupGlobalModeUsesGlobalGroup(t *testing.T) {
	withDefaultGroup(t, "global", "Auto")

	state := &proxyViewState{}
	state.applyServerGroups([]core.ProxyGroup{
		selectorGroup("Auto", "URLTest", node("a", 100)),
		selectorGroup("GLOBAL", "Selector", node("b", 200)),
	})
	if state.groupName != "GLOBAL" {
		t.Fatalf("global 模式应展示 GLOBAL，实际 %q", state.groupName)
	}
}

// direct 模式不经过任何策略组：退回第一个 Selector/URLTest，而不是任意首个。
func TestDefaultGroupDirectModeFallsBackToSelectable(t *testing.T) {
	withDefaultGroup(t, "direct", "Auto")

	state := &proxyViewState{}
	state.applyServerGroups([]core.ProxyGroup{
		selectorGroup("Fallback", "Fallback", node("unused", 1)),
		selectorGroup("Auto", "URLTest", node("a", 100)),
	})
	if state.groupName != "Auto" {
		t.Fatalf("direct 模式应退回可选组 Auto，实际 %q", state.groupName)
	}
}

// 配置里指定的组在 mihomo 返回的列表里不存在（例如改配置后还没重启内核）时，
// 不能停在空组上，要退回第一个可选组（Selector/URLTest），而不是任意首个。
func TestDefaultGroupMissingFallsBackToSelectable(t *testing.T) {
	withDefaultGroup(t, "rule", "Fallback")

	state := &proxyViewState{}
	state.applyServerGroups([]core.ProxyGroup{
		// LoadBalance 不可手动选组，必须跳过它找到 Manual。
		selectorGroup("Load-Balance", "LoadBalance", node("lb", 1)),
		selectorGroup("Manual", "Selector", node("b", 200)),
	})
	if state.groupName != "Manual" {
		t.Fatalf("默认组不存在时应退回第一个 Selector/URLTest，实际 %q", state.groupName)
	}
}

// 用户手动切换过策略组后，后续刷新（OnShow / r / 测速）不得把视线拽回默认组。
func TestUserPickedGroupSurvivesRefresh(t *testing.T) {
	withDefaultGroup(t, "rule", "Fallback")

	state := &proxyViewState{}
	groups := []core.ProxyGroup{
		selectorGroup("Auto", "URLTest", node("a", 100)),
		selectorGroup("Fallback", "Fallback", node("b", 200)),
		selectorGroup("Manual", "Selector", node("c", 300)),
	}
	state.applyServerGroups(groups)
	if state.groupName != "Fallback" {
		t.Fatalf("初始应展示 Fallback，实际 %q", state.groupName)
	}

	// 模拟用户在生成下拉框里选中 Manual（回调里做的事）。
	state.groupName = "Manual"
	state.groupPinned = true

	state.applyServerGroups(groups)
	if state.groupName != "Manual" {
		t.Fatalf("手动选择被刷新覆盖为 %q", state.groupName)
	}
}

// 默认策略在设置页被改掉后，未手动切过组的代理页应立即跟上。
func TestDefaultGroupChangeAppliedOnRefresh(t *testing.T) {
	withDefaultGroup(t, "rule", "Auto")

	state := &proxyViewState{}
	groups := []core.ProxyGroup{
		selectorGroup("Auto", "URLTest", node("a", 100)),
		selectorGroup("Fallback", "Fallback", node("b", 200)),
	}
	state.applyServerGroups(groups)
	if state.groupName != "Auto" {
		t.Fatalf("初始应展示 Auto，实际 %q", state.groupName)
	}

	// 用户在设置页把默认策略改成 Fallback。
	withDefaultGroup(t, "rule", "Fallback")
	state.applyServerGroups(groups)
	if state.groupName != "Fallback" {
		t.Fatalf("默认策略变更后应切到 Fallback，实际 %q", state.groupName)
	}
}

// 组列表为空时不得 panic，且后续补上数据能正常落脚。
func TestDefaultGroupOnEmptyGroups(t *testing.T) {
	withDefaultGroup(t, "rule", "Fallback")

	state := &proxyViewState{}
	state.applyServerGroups(nil)
	if state.groupName != "" {
		t.Fatalf("空组列表时应无当前组，实际 %q", state.groupName)
	}
	state.applyServerGroups([]core.ProxyGroup{selectorGroup("Fallback", "Fallback", node("b", 1))})
	if state.groupName != "Fallback" {
		t.Fatalf("有数据后应落到 Fallback，实际 %q", state.groupName)
	}
}

// EffectiveProxyGroup 是上面所有行为的唯一事实来源，单独锁住语义。
func TestEffectiveProxyGroup(t *testing.T) {
	cfg := core.Config{ProxyMode: "rule", DefaultProxyGroup: "Load-Balance"}
	if got := cfg.EffectiveProxyGroup(); got != "Load-Balance" {
		t.Fatalf("rule 模式应返回默认策略，实际 %q", got)
	}

	cfg = core.Config{ProxyMode: "global", DefaultProxyGroup: "Load-Balance"}
	if got := cfg.EffectiveProxyGroup(); got != "GLOBAL" {
		t.Fatalf("global 模式应返回 GLOBAL，实际 %q", got)
	}

	cfg = core.Config{ProxyMode: "direct", DefaultProxyGroup: "Load-Balance"}
	if got := cfg.EffectiveProxyGroup(); got != "" {
		t.Fatalf("direct 模式不经过策略组，应返回空串，实际 %q", got)
	}

	// 默认策略是 DIRECT/REJECT 时同样没有对应策略组，不能拿它去下拉框里找。
	for _, direct := range []string{"DIRECT", "REJECT", "direct"} {
		cfg = core.Config{ProxyMode: "rule", DefaultProxyGroup: direct}
		if got := cfg.EffectiveProxyGroup(); got != "" {
			t.Fatalf("默认策略 %q 不是策略组，应返回空串，实际 %q", direct, got)
		}
	}

	// 未设置默认策略时回退到 Auto，与配置生成逻辑保持一致。
	cfg = core.Config{ProxyMode: "rule"}
	if got := cfg.EffectiveProxyGroup(); got != "Auto" {
		t.Fatalf("未设置默认策略应回退 Auto，实际 %q", got)
	}
}
