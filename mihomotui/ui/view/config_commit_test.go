package view

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rivo/tview"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/widget"
)

// seedCustomRules 把自定义规则换成给定内容，并在用例结束后还原。
func seedCustomRules(t *testing.T, pre, post []string) {
	t.Helper()
	prev := core.GlobalConfig()
	t.Cleanup(func() { core.SetGlobalConfig(*prev) })
	cfg := core.GlobalConfig()
	cfg.PreCustomRules = append([]string(nil), pre...)
	cfg.PostCustomRules = append([]string(nil), post...)
	core.SetGlobalConfig(*cfg)
}

// fakeSubmit 记录每次提交作用到的配置快照，并按需返回错误。
type fakeSubmit struct {
	mu      sync.Mutex
	batches [][]string // 每批提交后的 PreCustomRules 快照
	err     error
	release chan struct{} // 非 nil 时，提交会等它关闭后才返回
}

func (f *fakeSubmit) submit(change func(*core.Config)) (*core.ConfigUpdateResponse, error) {
	if f.release != nil {
		<-f.release
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	// 模拟 daemon：在一份「服务端最新配置」上应用改动，再同步回本地缓存。
	server := core.GlobalConfig()
	change(server)
	core.SetGlobalConfig(*server)
	f.batches = append(f.batches, append([]string(nil), server.PreCustomRules...))
	return &core.ConfigUpdateResponse{Config: *server, Applied: true}, nil
}

func (f *fakeSubmit) batchCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.batches)
}

// 乐观更新：Apply 之后本地副本立刻反映改动，不等 IPC 往返。
//
// 历史行为是「点一下 → 等一次完整 IPC（含 daemon 生成配置 + 热重载内核）
// → 才刷新界面」，一次上移要卡好几秒。这里锁住「立刻可见」这条语义。
func TestOptimisticApplyIsImmediatelyVisible(t *testing.T) {
	seedCustomRules(t, []string{"DOMAIN,a.com,DIRECT", "DOMAIN,b.com,DIRECT"}, nil)

	fake := &fakeSubmit{release: make(chan struct{})}
	t.Cleanup(setSubmitConfigChange(fake.submit))

	var (
		mu      sync.Mutex
		applied int
	)
	editor := newOptimisticConfig(nil, func(*core.Config) {
		mu.Lock()
		defer mu.Unlock()
		applied++
	}, func(error) {})

	// 提交被 release 挡住：这里关心的是「界面副本已经变了」。
	editor.Apply(func(c *core.Config) { moveRuleStrings(&c.PreCustomRules, 0, 1) })

	got := editor.Snapshot()
	if want := []string{"DOMAIN,b.com,DIRECT", "DOMAIN,a.com,DIRECT"}; !equalStrings(got.PreCustomRules, want) {
		t.Fatalf("Apply 后本地副本未立即更新: %v", got.PreCustomRules)
	}
	// 全局配置（服务端确认过的）此刻仍是旧值。
	if g := core.GlobalConfig(); equalStrings(g.PreCustomRules, got.PreCustomRules) {
		t.Fatal("提交未完成时不该改动全局配置")
	}
	mu.Lock()
	appliedCount := applied
	mu.Unlock()
	if appliedCount == 0 {
		t.Fatal("Apply 应立即请求一次重绘")
	}
	close(fake.release)
	waitFor(t, func() bool { return fake.batchCount() == 1 })
}

// moveRuleStrings 是测试用的原地交换，等价于页面里的 moveRule 内部逻辑。
func moveRuleStrings(list *[]string, i, j int) {
	if i < 0 || j < 0 || i >= len(*list) || j >= len(*list) {
		return
	}
	(*list)[i], (*list)[j] = (*list)[j], (*list)[i]
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("等待条件超时")
}

// 连点合并：停手前连续 Apply 多次，只提交一批。
//
// 每批提交都要让 daemon 重新生成配置并热重载内核。用户连点三下 ↑
// 真正需要的是「上移三位」的终态，不是三次热重载。
func TestOptimisticCoalescesRapidEdits(t *testing.T) {
	seedCustomRules(t, []string{"A", "B", "C", "D"}, nil)

	fake := &fakeSubmit{}
	t.Cleanup(setSubmitConfigChange(fake.submit))

	editor := newOptimisticConfig(nil, func(*core.Config) {}, func(error) {})

	for i := 0; i < 3; i++ {
		editor.Apply(func(c *core.Config) {
			c.PreCustomRules = append(c.PreCustomRules, "X")
		})
	}

	waitFor(t, func() bool { return fake.batchCount() >= 1 })
	// 给「可能出现的第二批」一点时间，确认确实被合并了。
	time.Sleep(coalesceQuiet * 3)
	if n := fake.batchCount(); n != 1 {
		t.Fatalf("连续 3 次 Apply 应合并成 1 批提交，实际 %d 批", n)
	}
	if got, want := core.GlobalConfig().PreCustomRules, []string{"A", "B", "C", "D", "X", "X", "X"}; !equalStrings(got, want) {
		t.Fatalf("合并提交后配置 = %v，want %v", got, want)
	}
}

// 提交失败必须回滚：界面不能停在「看起来改成功、实际没保存」的状态。
func TestOptimisticRollsBackOnFailure(t *testing.T) {
	seedCustomRules(t, []string{"A", "B"}, nil)

	fake := &fakeSubmit{err: errors.New("daemon 拒绝")}
	var (
		mu     sync.Mutex
		failed error
	)
	failure := func() error {
		mu.Lock()
		defer mu.Unlock()
		return failed
	}
	t.Cleanup(setSubmitConfigChange(fake.submit))

	editor := newOptimisticConfig(nil, func(*core.Config) {}, func(err error) {
		mu.Lock()
		defer mu.Unlock()
		failed = err
	})

	editor.Apply(func(c *core.Config) { c.PreCustomRules = append(c.PreCustomRules, "NEW") })
	if got := editor.Snapshot().PreCustomRules; len(got) != 3 {
		t.Fatalf("Apply 后应立即显示新条目，got %v", got)
	}

	waitFor(t, func() bool { return failure() != nil })
	if got := editor.Snapshot().PreCustomRules; !equalStrings(got, []string{"A", "B"}) {
		t.Fatalf("失败后应回滚到服务端快照，got %v", got)
	}
	if err := failure(); !strings.Contains(err.Error(), "daemon 拒绝") {
		t.Fatalf("失败原因应透传给调用方，got %v", err)
	}
}

// 自定义规则页点「添加」后列表必须立刻出现该规则（渲染级断言）。
func TestCustomRulesPageAddsImmediately(t *testing.T) {
	useTestLanguage(t, "zh-CN")
	seedCustomRules(t, nil, nil)

	fake := &fakeSubmit{release: make(chan struct{})}
	t.Cleanup(setSubmitConfigChange(fake.submit))

	page := newCustomRulesPage(tview.NewApplication(), tview.NewPages())
	page.SetRect(0, 0, 110, 20)
	form := page.(*tview.Flex).GetItem(0).(*tview.Flex)
	input := form.GetItem(1).(*tview.InputField)

	input.SetText("example.com")
	add := form.GetItem(5).(*widget.Button)
	add.Activate()

	// 提交还卡在 fake 里，界面已经能看到这条新规则。
	if got := renderedText(page, 110, 20); !strings.Contains(got, "example.com") {
		t.Fatalf("添加后规则未立即出现在列表里:\n%s", got)
	}
	close(fake.release)
	waitFor(t, func() bool { return fake.batchCount() >= 1 })
}

// 首位按 ↑ / 末位按 ↓ 这类空操作不该触发一次配置提交。
//
// 每次提交都会让 daemon 重新生成 mihomo 配置并热重载内核；用户在列表
// 边界上多按一下是很常见的误触，静默返回比"提交一份完全相同的配置"好。
func TestOptimisticSkipsNoOp(t *testing.T) {
	seedCustomRules(t, []string{"A", "B"}, nil)

	fake := &fakeSubmit{}
	t.Cleanup(setSubmitConfigChange(fake.submit))

	editor := newOptimisticConfig(nil, func(*core.Config) {}, func(error) {})

	// 首位的 A 再上移一位：越界，什么也不该发生。
	moveRule(editor, false, "A", -1)
	// 末位的 B 再下移一位：同样越界。
	moveRule(editor, false, "B", 1)

	// 给后台一点时间，确认确实没有提交。
	time.Sleep(coalesceQuiet * 3)
	if n := fake.batchCount(); n != 0 {
		t.Fatalf("空操作不应提交，实际提交了 %d 批", n)
	}
	if got := editor.Snapshot().PreCustomRules; !equalStrings(got, []string{"A", "B"}) {
		t.Fatalf("空操作改变了本地副本: %v", got)
	}
}

// 现有节点被别的页面删除后，按正文定位的改动应当静默放弃而不是串位。
func TestMoveRuleByTextSurvivesMissingEntry(t *testing.T) {
	seedCustomRules(t, []string{"A", "B"}, nil)

	fake := &fakeSubmit{}
	t.Cleanup(setSubmitConfigChange(fake.submit))

	editor := newOptimisticConfig(nil, func(*core.Config) {}, func(error) {})
	// 目标条目不存在（例如已被另一个会话删除）。
	moveRule(editor, false, "GONE", 1)
	if got := editor.Snapshot().PreCustomRules; !equalStrings(got, []string{"A", "B"}) {
		t.Fatalf("定位失败时不应改动列表: %v", got)
	}
}
