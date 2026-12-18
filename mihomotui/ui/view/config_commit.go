package view

import (
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rivo/tview"
	"mihomotui/mihomotui/core"
)

// submitConfigChange 是 optimisticConfig 真正的提交入口。
//
// 类型是变量而不是函数，是为了让包内测试在不连 daemon 的情况下验证
// 「乐观更新立即生效」「连点合并」「失败回滚」这三条语义。测试导入新值时
// 必须用 setSubmitConfigChange，并且只在页面构造**之前**设置——已构造的
// 页面在构造时就捕获了当时的入口，之后的替换对它无效。
var submitConfigChange atomic.Value // func(func(*core.Config)) (*core.ConfigUpdateResponse, error)

func init() {
	submitConfigChange.Store(configSubmitFunc(func(change func(*core.Config)) (*core.ConfigUpdateResponse, error) {
		return core.MutateServerConfig(change)
	}))
}

type configSubmitFunc = func(func(*core.Config)) (*core.ConfigUpdateResponse, error)

// currentSubmitConfigChange 返回当前提交入口（生产环境即 core.MutateServerConfig）。
func currentSubmitConfigChange() configSubmitFunc {
	return submitConfigChange.Load().(configSubmitFunc)
}

// setSubmitConfigChange 替换提交入口并返回还原函数（仅供测试）。
func setSubmitConfigChange(fn configSubmitFunc) (restore func()) {
	prev := currentSubmitConfigChange()
	submitConfigChange.Store(fn)
	return func() { submitConfigChange.Store(prev) }
}

// 连点合并窗口。
//
// 每批提交都会让 daemon 重新生成 mihomo 配置并热重载内核（秒级）。
// 用户在规则列表里连点三下「↑」时，真正需要的是「上移三位」这个终态，
// 而不是三次热重载。因此：停手 250ms 后再提交；如果一直在点，
// 最多到 1.5s 就把第一批发出去，避免界面长时间处于「尚未确认」。
const (
	coalesceQuiet = 250 * time.Millisecond
	coalesceMax   = 1500 * time.Millisecond
)

// optimisticConfig 是页面私有的配置副本 + 串行提交器：
// 让「改一条规则」这类配置编辑**立刻**在界面上生效，把写入放到后台。
//
// 为什么需要它：每次上移/下移/添加规则都会走一遍
// "GET /config → POST /config → daemon 生成 mihomo 配置 → 热重载内核"。
// daemon 侧的 reconcileConfigChange 是**同步等待**（最多 20 秒），
// 而界面在拿到响应之前完全不刷新——于是点一下「上移」要等好几秒才看到
// 规则换位置，连着点几下更排成一队，每一下各付一次热重载。
//
// 语义：
//   - Apply 立刻把改动应用到本地副本并重绘（乐观更新），用户看不到等待；
//   - 同一时刻最多一个提交在飞；停手 coalesceQuiet 后把期间的改动并成
//     一批提交（一次往返、一次热重载）；
//   - 提交成功后以服务端快照为新基准，再把仍在排队的改动重新叠上去
//     （「提交期间又点了两下」不会丢失，也不会被服务端快照覆盖）；
//   - 任何一批失败都回滚到最后一个服务端快照，丢弃未确认改动并提示。
//
// 线程约束：Apply / Snapshot 只在 UI 线程调用（按钮回调、绘制函数里），
// 提交在后台 goroutine 完成，两者通过互斥锁交换状态；交给 onView 的永远是
// 副本，渲染期间不会与后台改动别名。
type optimisticConfig struct {
	app    *tview.Application
	submit func(func(*core.Config)) (*core.ConfigUpdateResponse, error)
	// onView 在配置发生变化（乐观应用或服务端校准）后重绘界面。
	//
	// 乐观应用时它是**同步**调用的：Apply 本身就跑在 UI 线程（按钮回调里），
	// 直接重绘既没有并发问题，也能在测试（没有 Run 的事件循环）里立刻生效。
	// 服务端校准/回滚发生在后台 goroutine，那些地方经 dispatch 投递。
	onView func(cfg *core.Config)
	// onFail 在提交失败、已回滚到服务端快照后调用，用于给出提示。
	onFail func(err error)
	// onWarn 在「配置已保存但运行时未生效」时调用（可选）。
	onWarn func(resp *core.ConfigUpdateResponse)

	mu sync.Mutex
	// base 是最后一次服务端确认过的配置，失败回滚以它为准。
	base core.Config
	// draft 是 base + pending 的结果，界面显示的就是它。
	draft core.Config
	// pending 是尚未提交成功的改动（严格按用户操作顺序）。
	pending []func(*core.Config)
	// inflight 表示已有提交 goroutine 在跑，新改动只需入队。
	inflight bool
	// firstPendingAt 是本轮第一个未提交改动的时刻，用于封顶合并时长。
	firstPendingAt time.Time
	// lastApply 是最近一次用户操作时刻，用于判定「停手」。
	lastApply time.Time
}

// newOptimisticConfig 以当前全局配置为起点创建编辑器。
func newOptimisticConfig(app *tview.Application, onView func(*core.Config), onFail func(error)) *optimisticConfig {
	base := core.GlobalConfig()
	submitFn := currentSubmitConfigChange()
	return &optimisticConfig{
		app: app,
		submit: func(change func(*core.Config)) (*core.ConfigUpdateResponse, error) {
			// 捕获当前入口：页面构造后即使全局被替换也不受影响。
			return submitFn(change)
		},
		onView: onView,
		onFail: onFail,
		base:   base.Clone(),
		draft:  base.Clone(),
	}
}

// Snapshot 返回当前应显示的配置副本。
func (o *optimisticConfig) Snapshot() *core.Config {
	if o == nil {
		return core.GlobalConfig()
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	cp := o.draft.Clone()
	return &cp
}

// Reset 用服务端权威快照重置本地基准。
//
// 用于「导入/删除」这类服务端自己会改配置的操作：它们的结果不是用户在
// 本页编辑出来的，必须整份替换，否则下一次 Apply 会叠在旧副本上。
// 未确认的排队改动会一并丢弃（服务端已经变更，重放旧改动会互相打架）。
func (o *optimisticConfig) Reset(cfg *core.Config) {
	if o == nil || cfg == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.base = cfg.Clone()
	o.draft = o.base.Clone()
	o.pending = nil
	o.firstPendingAt = time.Time{}
}

// Apply 立刻把 change 应用到本地副本并重绘，然后把 change 交给后台提交。
//
// 必须在 UI 线程调用（按钮回调里）。重绘是同步的：Apply 跑在事件循环里，
// 此刻控件正在处理自己的点击，替换它的子项是安全的（tview 会在本帧把
// 新的子项画出来），由此测试里没有 Run 的事件循环也能立刻看到结果。
//
// 改动没有产生实际变化时直接返回：在首位按 ↑、末位按 ↓ 这类空操作不该
// 触发一次 daemon 侧的配置事务与内核热重载。
func (o *optimisticConfig) Apply(change func(*core.Config)) {
	if o == nil || change == nil {
		return
	}
	if o.applyNoop(change) {
		return
	}
	o.apply(change)
}

// applyNoop 报告 change 作用在当前副本上是否毫无变化。
func (o *optimisticConfig) applyNoop(change func(*core.Config)) bool {
	o.mu.Lock()
	before := o.draft.Clone()
	o.mu.Unlock()
	probe := before.Clone()
	change(&probe)
	// Clone 会把空切片归一化为 nil，两侧都归一化后再比较。
	return reflect.DeepEqual(before.Clone(), probe.Clone())
}

func (o *optimisticConfig) apply(change func(*core.Config)) {
	now := time.Now()

	o.mu.Lock()
	// 没有在飞的提交时，先对齐一次全局配置：其它页面/会话可能已经改过
	// （订阅导入、规则订阅刷新等都会 SyncConfigFromServer），
	// 不能让这次编辑叠在一份过期副本上。
	if !o.inflight {
		o.base = *core.GlobalConfig()
		o.draft = o.base.Clone()
		for _, pendingChange := range o.pending {
			pendingChange(&o.draft)
		}
	}
	if len(o.pending) == 0 {
		o.firstPendingAt = now
	}
	change(&o.draft)
	o.pending = append(o.pending, change)
	o.lastApply = now
	view := o.draft.Clone()
	start := !o.inflight
	o.inflight = true
	o.mu.Unlock()

	// 就地重绘：Apply 在 UI 线程被调用，此时列表控件正被它的按钮回调
	// 引用着，替换子项是安全的（tview 会在本帧结束后重新绘制）。
	if o.onView != nil {
		o.onView(&view)
	}
	if start {
		go o.loop()
	}
}

// loop 把排队改动按批提交到服务端，直到队列清空。
func (o *optimisticConfig) loop() {
	for {
		if wait := o.waitForQuiet(); wait > 0 {
			time.Sleep(wait)
			continue
		}

		o.mu.Lock()
		batch := o.pending
		o.pending = nil
		o.firstPendingAt = time.Time{}
		if len(batch) == 0 {
			o.inflight = false
			o.mu.Unlock()
			return
		}
		o.mu.Unlock()

		resp, err := o.submit(func(c *core.Config) {
			for _, change := range batch {
				change(c)
			}
		})

		if err != nil {
			o.mu.Lock()
			// 回滚：丢弃所有未确认改动，回到最后一个服务端快照。
			o.pending = nil
			o.draft = o.base.Clone()
			o.inflight = false
			view := o.draft.Clone()
			o.mu.Unlock()
			o.dispatch(func() {
				if o.onView != nil {
					o.onView(&view)
				}
				if o.onFail != nil {
					o.onFail(err)
				}
			})
			return
		}

		o.mu.Lock()
		// 以同步后的全局配置为新基准：MutateServerConfig 成功时已经把服务端
		// 快照合并进本地（并保留了本地 secret 与路径字段），比响应里的
		// 掩码副本更适合当基准。
		o.base = *core.GlobalConfig()
		// 提交期间用户又改了东西：把仍在排队的改动重新叠到新基准上。
		o.draft = o.base.Clone()
		for _, change := range o.pending {
			change(&o.draft)
		}
		view := o.draft.Clone()
		o.mu.Unlock()

		o.dispatch(func() {
			if o.onView != nil {
				o.onView(&view)
			}
			if resp != nil && !resp.Applied && o.onWarn != nil {
				o.onWarn(resp)
			}
		})
	}
}

// waitForQuiet 返回还需要等多久才提交：用户停手 coalesceQuiet 之后，
// 或本轮已积压 coalesceMax。返回 0 表示可以立即提交。
func (o *optimisticConfig) waitForQuiet() time.Duration {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.pending) == 0 {
		return 0
	}
	now := time.Now()
	wait := coalesceQuiet - now.Sub(o.lastApply)
	if maxWait := coalesceMax - now.Sub(o.firstPendingAt); wait > maxWait {
		wait = maxWait
	}
	if wait < 0 {
		return 0
	}
	return wait
}

// dispatch 把一次视图写入送到 UI 线程（测试里 app 为 nil 时直接执行）。
func (o *optimisticConfig) dispatch(f func()) {
	if o.app == nil {
		f()
		return
	}
	appDo(o.app, f)
}

// indexOfText 返回 text 在 list 中首次出现的下标，不存在返回 -1。
//
// 自定义规则页的按钮按「规则正文」定位而不是按下标：列表每次重绘都会
// 重建控件，而点击可能发生在重绘之前（连续点两下 ↑），下标那时已经指向
// 别的条目了。按正文定位让改动在重新生成的配置上同样成立。
func indexOfText(list []string, text string) int {
	for i, v := range list {
		if v == text {
			return i
		}
	}
	return -1
}

// moveRule 把某条自定义规则上移（delta=-1）或下移（delta=+1）一位。
//
// 按正文定位而非下标：连续点击时按钮闭包里的下标可能已过期
// （列表在上一帧重绘过），按正文定位在最新配置上依然指向同一条规则。
func moveRule(editor *optimisticConfig, post bool, rule string, delta int) {
	editor.Apply(func(c *core.Config) {
		target := &c.PreCustomRules
		if post {
			target = &c.PostCustomRules
		}
		i := indexOfText(*target, rule)
		j := i + delta
		if i < 0 || j < 0 || j >= len(*target) {
			return
		}
		(*target)[i], (*target)[j] = (*target)[j], (*target)[i]
	})
}

// removeRule 删除某条自定义规则。
func removeRule(editor *optimisticConfig, post bool, rule string) {
	editor.Apply(func(c *core.Config) {
		target := &c.PreCustomRules
		if post {
			target = &c.PostCustomRules
		}
		if i := indexOfText(*target, rule); i >= 0 {
			*target = append((*target)[:i], (*target)[i+1:]...)
		}
	})
}

// builtInRuleIndex 按稳定 ID 在配置里定位内置规则，不存在返回 -1。
func builtInRuleIndex(c *core.Config, id string) int {
	for i := range c.BuiltInRules {
		if c.BuiltInRules[i].ID == id {
			return i
		}
	}
	return -1
}

// updateBuiltInRule 就地修改指定 ID 的内置规则。
//
// 按 ID 而不是下标：列表每次重绘都会重建控件，连点可能发生在重绘之前，
// 闭包里的下标那时已经指向别的规则。
func updateBuiltInRule(editor *optimisticConfig, id string, mutate func(*core.BuiltInRule)) {
	editor.Apply(func(c *core.Config) {
		if i := builtInRuleIndex(c, id); i >= 0 {
			mutate(&c.BuiltInRules[i])
		}
		// Order 必须与下标一致，否则校验会拒绝提交（Validate 要求 Order==i）。
		for n := range c.BuiltInRules {
			c.BuiltInRules[n].Order = n
		}
	})
}

// moveBuiltInRule 把指定 ID 的内置规则上移（delta=-1）或下移（delta=+1）一位。
//
// 末位是 MATCH 兜底规则，它必须永远排在最后，因此下移上限是 len-1。
func moveBuiltInRule(editor *optimisticConfig, id string, delta int) {
	editor.Apply(func(c *core.Config) {
		i := builtInRuleIndex(c, id)
		j := i + delta
		if i < 0 || j < 0 || j >= len(c.BuiltInRules)-1 {
			return
		}
		c.BuiltInRules[i], c.BuiltInRules[j] = c.BuiltInRules[j], c.BuiltInRules[i]
		for n := range c.BuiltInRules {
			c.BuiltInRules[n].Order = n
		}
	})
}
