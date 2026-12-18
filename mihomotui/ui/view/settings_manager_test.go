package view

import (
	"testing"

	"mihomotui/mihomotui/core"
)

// 设置页的两个列表管理器（排除地址 / fake-ip 过滤）都走同一套乐观更新：
// 改动立刻落在本地副本，后台串行提交。
//
// 这里验证的是两者的 mutate 形状与 optimisticConfig 的组合语义：
// 多次添加然后立即读回，顺序与内容都必须已经在本地副本里。
// 渲染级的「立刻出现在列表里」由 TestCustomRuleAddIsImmediate 覆盖同一
// 组件；此处只锁 mutate 本身，避免把测试绑死在表单控件树上。
func TestListManagerMutationsApplyOptimistically(t *testing.T) {
	cases := []struct {
		name  string
		get   func(*core.Config) []string
		apply func(*core.Config, []string)
		items []string
	}{
		{
			name:  "exclude_addresses",
			get:   func(c *core.Config) []string { return c.ExcludeAddresses },
			apply: func(c *core.Config, v []string) { c.ExcludeAddresses = v },
			items: []string{"10.0.0.1", "10.0.0.2/24", "internal.example.com"},
		},
		{
			name:  "fake_ip_filter",
			get:   func(c *core.Config) []string { return c.FakeIPFilter },
			apply: func(c *core.Config, v []string) { c.FakeIPFilter = v },
			items: []string{"*.corp.example", "+.lan.example", "stun.example.com"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeSubmit{release: make(chan struct{})}
			t.Cleanup(setSubmitConfigChange(fake.submit))

			prev := core.GlobalConfig()
			t.Cleanup(func() { core.SetGlobalConfig(*prev) })
			cfg := core.GlobalConfig()
			tc.apply(cfg, nil)
			core.SetGlobalConfig(*cfg)

			editor := newOptimisticConfig(nil, func(*core.Config) {}, func(error) {})
			for _, item := range tc.items {
				entry := item
				editor.Apply(func(c *core.Config) {
					tc.apply(c, append(tc.get(c), entry))
				})
			}

			// 提交还卡在 fake 里：本地副本已经包含全部条目且保持顺序。
			got := tc.get(editor.Snapshot())
			if !equalStrings(got, tc.items) {
				t.Fatalf("本地副本顺序 = %v, want %v", got, tc.items)
			}
			close(fake.release)
			waitFor(t, func() bool {
				return equalStrings(tc.get(core.GlobalConfig()), tc.items)
			})
		})
	}
}
