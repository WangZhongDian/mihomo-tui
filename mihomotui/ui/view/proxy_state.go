package view

import (
	"fmt"
	"strings"

	"github.com/rivo/tview"
	"mihomotui/mihomotui/core"
)

// proxyViewState 保存代理页的视图状态。
//
// 关键不变式（这是「滚动后被弹回顶部」的修复核心）：
//   - 数据同步只更新 Nodes 的内容（延迟、类型），不改变节点顺序；
//   - 数据同步不修改 groupName / nodeName / scrollTop；
//   - 只有「测试延迟」会重排节点，并让滚动位置跟随原来选中的节点。
//
// 组和节点都用名字而不是下标来记录，避免列表顺序变化后下标指向了别的对象。
// 滚动位置用"第几行"而不是"第几页"：列表是连续滚动的，
// 不存在页码这个概念，否则滚动到半页时无法表达。
//
// 焦点与选中是两个独立概念，必须分开存：
//   - cursorName：键盘/滚轮移动的焦点所在节点，只影响 HUD 与鼠标悬停高亮；
//   - 选中节点：group.Now，即 mihomo 实际生效的节点，只由 Enter/点击改变。
//
// 合并成一个字段会导致"浏览到哪"和"用哪个"无法区分——
// 用户滚下去看别的节点时，当前节点的高亮就消失了。
type proxyViewState struct {
	groups     []core.ProxyGroup
	groupName  string // 当前策略组名
	cursorName string // 焦点（光标）所在节点名
	hoverName  string // 鼠标悬停的节点名，仅用于高亮预览
	scrollTop  int    // 可视区域顶部所在的行号（0 起）
	lastSig    string // 上次渲染签名，用于脏检查
	// groupPinned 表示用户在本会话里手动切换过策略组。
	//
	// 未手动切换时，当前组跟随「配置里真正生效的组」（DefaultProxyGroup /
	// GLOBAL），因此去设置页改了默认策略后回到代理页会立刻反映出来；
	// 一旦用户自己选过某个组，就不再把他拽回默认组——否则刷新一次
	// （OnShow / r / 测速）视线就被弹走。
	groupPinned bool

	// nodeRects 记录上一次渲染时各卡片的屏幕矩形，供鼠标悬停反查节点。
	// 卡片每次重绘都重建，坐标随之刷新，所以只在渲染路径里写入。
	nodeRects []proxyCardRect
}

// selectedName 返回当前组实际生效的节点名（mihomo 的 now）。
// 它才是"选中"：由 Enter 或鼠标点击改变，浏览不会影响它。
func (s *proxyViewState) selectedName() string {
	if group := s.currentGroup(); group != nil {
		return group.Now
	}
	return ""
}

// indexOfGroup 按名称查找策略组下标，不存在返回 -1。
func indexOfGroup(groups []core.ProxyGroup, name string) int {
	for i := range groups {
		if groups[i].Name == name {
			return i
		}
	}
	return -1
}

// indexOfNode 按名称查找节点下标，不存在返回 -1。
func indexOfNode(nodes []core.ProxyNode, name string) int {
	for i := range nodes {
		if nodes[i].Name == name {
			return i
		}
	}
	return -1
}

// currentGroup 返回当前策略组；组列表为空时返回 nil。
func (s *proxyViewState) currentGroup() *core.ProxyGroup {
	if len(s.groups) == 0 {
		return nil
	}
	if i := indexOfGroup(s.groups, s.groupName); i >= 0 {
		return &s.groups[i]
	}
	return &s.groups[0]
}

// defaultGroupName 挑选「进入页面时默认展示」的策略组名。
//
// 优先级：
//  1. 配置里真正承载流量的组（rule 模式的默认策略 / global 模式的 GLOBAL）；
//  2. 该组在 mihomo 返回的列表里不存在时，退回第一个 Selector/URLTest 组；
//  3. 仍不存在则退回列表第一个组。
//
// 之所以不能直接用 groups[0]：GetProxyGroups 按组名字母序排序，
// Auto 恒在首位，用户配了 Fallback / Load-Balance 也永远看到 Auto。
func (s *proxyViewState) defaultGroupName() string {
	if len(s.groups) == 0 {
		return ""
	}
	if want := core.GlobalConfig().EffectiveProxyGroup(); want != "" {
		if indexOfGroup(s.groups, want) >= 0 {
			return want
		}
	}
	for i := range s.groups {
		switch s.groups[i].Type {
		case "Selector", "URLTest":
			return s.groups[i].Name
		}
	}
	return s.groups[0].Name
}

// followEffectiveGroup 在用户未手动切过组时，把当前组对齐到真正生效的组。
//
// 场景：用户在设置页把默认策略从 Auto 改成 Fallback，回到代理页应直接
// 看到 Fallback 的节点，而不必自己去下拉框里找。用户手动选过组则不再干预，
// 否则每次刷新视线都被拽回默认组。
func (s *proxyViewState) followEffectiveGroup() bool {
	if s.groupPinned || len(s.groups) == 0 {
		return false
	}
	want := s.defaultGroupName()
	if want == "" || want == s.groupName {
		return false
	}
	s.groupName = want
	s.cursorName = ""
	s.hoverName = ""
	s.scrollTop = 0
	return true
}

// normalizeGroup 让 groupName/cursorName/scrollTop 指向真实存在的对象。
// 组被删除时回退到默认组并清空光标；仅在这种情况下才重置滚动位置。
func (s *proxyViewState) normalizeGroup() {
	if len(s.groups) == 0 {
		s.groupName = ""
		s.cursorName = ""
		s.hoverName = ""
		s.scrollTop = 0
		return
	}
	if indexOfGroup(s.groups, s.groupName) < 0 {
		// 还没有（或已被删除）当前组：优先落到配置里真正生效的组，
		// 而不是列表第一个。GetProxyGroups 按组名字母序返回，Auto 恒排
		// 首位，直接用 groups[0] 会让代理页永远停在与实际流量无关的组上。
		s.groupName = s.defaultGroupName()
		s.cursorName = ""
		s.hoverName = ""
		s.scrollTop = 0
	}
	group := s.currentGroup()
	if group == nil {
		return
	}
	// 悬停节点消失时直接清空：它只是临时预览，不值得回退到别的节点。
	if s.hoverName != "" && indexOfNode(group.Nodes, s.hoverName) < 0 {
		s.hoverName = ""
	}
	// 光标节点消失时退回该组第一个节点，但不影响滚动位置之外的状态。
	//
	// 注意不要在这里把光标拉回"已选中"的节点：光标是独立概念，
	// 服务端刷新时保持用户当前浏览的位置才是正确的。
	if indexOfNode(group.Nodes, s.cursorName) < 0 {
		if len(group.Nodes) > 0 {
			s.cursorName = group.Nodes[0].Name
		} else {
			s.cursorName = ""
		}
	}
}

// totalRows 返回当前组的总行数（节点数除以每行卡片数，向上取整）。
func (s *proxyViewState) totalRows(cardsPerRow int) int {
	group := s.currentGroup()
	if group == nil || cardsPerRow <= 0 || len(group.Nodes) == 0 {
		return 0
	}
	return (len(group.Nodes) + cardsPerRow - 1) / cardsPerRow
}

// clampScroll 让 scrollTop 落在 [0, maxTop] 之间，maxTop 由总行数与
// 可视行数决定。节点变少或终端变高时收敛到底部，不会把位置归零。
func (s *proxyViewState) clampScroll(total, visible int) {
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

// ensureVisible 调整 scrollTop，保证光标所在行落在可视区域内。
// 光标只移动一行时这是唯一需要变化的滚动量；配合 clampScroll 的
// 提前收敛，正常滚动永远不会撞到边界后再跳。
func (s *proxyViewState) ensureVisible(visible, cardsPerRow int) {
	if visible <= 0 || cardsPerRow <= 0 {
		return
	}
	group := s.currentGroup()
	if group == nil {
		return
	}
	cur := indexOfNode(group.Nodes, s.cursorName)
	if cur < 0 {
		return
	}
	row := cur / cardsPerRow
	if row < s.scrollTop {
		s.scrollTop = row
	}
	if row >= s.scrollTop+visible {
		s.scrollTop = row - visible + 1
	}
	s.clampScroll(s.totalRows(cardsPerRow), visible)
}

// mergeProxyNodes 保序合并节点列表。
//
// 以 existing 的顺序为准：incoming 只用于更新同名节点的延迟与类型；
// incoming 中新增的节点按服务端顺序追加到末尾；不再存在的节点被移除。
// 这样后台/手动刷新都不会让卡片位置漂移。
func mergeProxyNodes(existing, incoming []core.ProxyNode) []core.ProxyNode {
	if len(incoming) == 0 {
		return nil
	}
	if len(existing) == 0 {
		return append([]core.ProxyNode(nil), incoming...)
	}
	byName := make(map[string]core.ProxyNode, len(incoming))
	for _, node := range incoming {
		byName[node.Name] = node
	}
	out := make([]core.ProxyNode, 0, len(incoming))
	seen := make(map[string]bool, len(incoming))
	for _, old := range existing {
		fresh, ok := byName[old.Name]
		if !ok || seen[old.Name] {
			continue
		}
		seen[old.Name] = true
		// 「测试中」是本地临时状态，不能被远端旧数据覆盖掉。
		if old.Delay == core.DelayTesting {
			fresh.Delay = old.Delay
		}
		out = append(out, fresh)
	}
	for _, node := range incoming {
		if seen[node.Name] {
			continue
		}
		seen[node.Name] = true
		out = append(out, node)
	}
	return out
}

// applyServerGroups 把服务端返回的组列表合并进视图状态。
// 页码、当前组和光标都保持不变（组被删除时除外）。
func (s *proxyViewState) applyServerGroups(incoming []core.ProxyGroup) {
	merged := make([]core.ProxyGroup, 0, len(incoming))
	for _, in := range incoming {
		out := in
		if i := indexOfGroup(s.groups, in.Name); i >= 0 {
			// 已有组：前 4 个字段（Name/Type/Now/Nodes）中只有 Now 和 Nodes 内容会变。
			out.Nodes = mergeProxyNodes(s.groups[i].Nodes, in.Nodes)
		}
		merged = append(merged, out)
	}
	s.groups = merged
	// 未手动切过组时，当前组跟随配置里真正生效的组（默认策略可能刚被改过）。
	s.followEffectiveGroup()
	s.normalizeGroup()
}

// setNodeDelay 按名称写回单个节点的延迟，返回是否找到该节点。
func (s *proxyViewState) setNodeDelay(groupName, nodeName string, delay int) bool {
	i := indexOfGroup(s.groups, groupName)
	if i < 0 {
		return false
	}
	j := indexOfNode(s.groups[i].Nodes, nodeName)
	if j < 0 {
		return false
	}
	s.groups[i].Nodes[j].Delay = delay
	return true
}

// markGroupTesting 把组内非直连节点标记为「测试中」。
func (s *proxyViewState) markGroupTesting(groupName string) {
	i := indexOfGroup(s.groups, groupName)
	if i < 0 {
		return
	}
	for j := range s.groups[i].Nodes {
		if s.groups[i].Nodes[j].Type != "Direct" {
			s.groups[i].Nodes[j].Delay = core.DelayTesting
		}
	}
}

// resolveTesting 把仍是「测试中」的节点落回指定状态。
// 批量测速未返回结果的节点、被中断的测速都用它收尾。
func (s *proxyViewState) resolveTesting(groupName string, fallback int) {
	i := indexOfGroup(s.groups, groupName)
	if i < 0 {
		return
	}
	for j := range s.groups[i].Nodes {
		if s.groups[i].Nodes[j].Delay == core.DelayTesting {
			s.groups[i].Nodes[j].Delay = fallback
		}
	}
}

// applyDelays 按节点名写回批量测速结果。delay==0 表示该节点超时。
// 返回实际写入的节点数（用于日志与测试）。
func (s *proxyViewState) applyDelays(groupName string, delays map[string]int) int {
	i := indexOfGroup(s.groups, groupName)
	if i < 0 {
		return 0
	}
	applied := 0
	for j := range s.groups[i].Nodes {
		d, ok := delays[s.groups[i].Nodes[j].Name]
		if !ok {
			continue
		}
		if d == 0 {
			s.groups[i].Nodes[j].Delay = core.DelayTimeout
		} else {
			s.groups[i].Nodes[j].Delay = d
		}
		applied++
	}
	return applied
}

// sortAndFollow 按延迟重排当前组，并把滚动位置跟随到原本选中的节点。
// 这是唯一允许改变节点顺序的入口（仅由用户主动测速触发）。
func (s *proxyViewState) sortAndFollow() {
	group := s.currentGroup()
	if group == nil {
		return
	}
	name := s.cursorName
	sortNodes(group.Nodes)
	if name == "" {
		s.scrollTop = 0
		return
	}
	// 节点换位后光标所在行变了，ensureVisible 会在渲染时把它拉回可视区。
}

// moveByRows 把光标按行移动（delta=+1 向下、-1 向上）。
//
// 键盘上下键、滚轮、翻页键都走这里，保证"光标移动"和"视口跟随"
// 永远由同一处逻辑决定，不会出现滚了但看不见选中项的情况。
// 返回是否真的移动了：false 表示已在首行/末行，调用方不必重绘。
func (s *proxyViewState) moveByRows(delta, visible, cardsPerRow int) bool {
	group := s.currentGroup()
	if group == nil || len(group.Nodes) == 0 || cardsPerRow <= 0 {
		return false
	}
	total := len(group.Nodes)
	cur := indexOfNode(group.Nodes, s.cursorName)
	if cur < 0 {
		// 还没有光标（刚切换策略组）：先落到可视区域首行，不额外移动。
		cur = s.scrollTop * cardsPerRow
	} else {
		cur += delta * cardsPerRow
	}
	if cur < 0 || cur >= total {
		return false
	}
	s.cursorName = group.Nodes[cur].Name
	s.ensureVisible(visible, cardsPerRow)
	return true
}

// scrollTo 把视口移动到 top 行，并把光标拉到可视区内。
//
// 用于拖动滑动条：那是"自由浏览"，视口位置由用户决定，不能被光标绑回。
// 但光标也不能留在视口外——否则按一下 ↓ 视口会突然跳回去。
// 这里把光标收到可视区首行（向下浏览时）或末行（向上浏览时）。
func (s *proxyViewState) scrollTo(top, visible, cardsPerRow int) {
	if cardsPerRow <= 0 {
		return
	}
	s.scrollTop = top
	s.clampScroll(s.totalRows(cardsPerRow), visible)
	s.snapCursorIntoView(visible, cardsPerRow)
}

// snapCursorIntoView 把光标拉到可视区内，但只在必要时移动。
// 与 ensureVisible 的区别：后者优先保证"光标可见 → 调整视口"，
// 这里优先保证"视口不动 → 调整光标"。
func (s *proxyViewState) snapCursorIntoView(visible, cardsPerRow int) {
	if visible <= 0 || cardsPerRow <= 0 {
		return
	}
	group := s.currentGroup()
	if group == nil || len(group.Nodes) == 0 {
		return
	}
	cur := indexOfNode(group.Nodes, s.cursorName)
	curRow := -1
	if cur >= 0 {
		curRow = cur / cardsPerRow
	}
	// 光标已在可视区（或尚未设置）就不动它。
	if curRow >= s.scrollTop && curRow < s.scrollTop+visible {
		return
	}
	targetRow := s.scrollTop
	if curRow >= 0 && curRow < s.scrollTop {
		// 光标在视口上方 → 收到可视区首行。
		targetRow = s.scrollTop
	} else if curRow >= 0 {
		// 光标在视口下方 → 收到可视区末行。
		targetRow = s.scrollTop + visible - 1
	}
	idx := targetRow * cardsPerRow
	if idx < 0 {
		idx = 0
	}
	if idx >= len(group.Nodes) {
		idx = len(group.Nodes) - 1
	}
	s.cursorName = group.Nodes[idx].Name
}

// applySelection 把当前组"实际生效"的节点名记为 name（本地即时反馈）。
//
// 远端成功后会由下一次拉取带回权威值；这里先本地更新是为了让点击/Enter
// 立即有视觉反馈，不必等网络往返。失败时由调用方决定是否回滚。
func (s *proxyViewState) applySelection(groupName, name string) {
	if i := indexOfGroup(s.groups, groupName); i >= 0 {
		s.groups[i].Now = name
	}
}

// signature 汇总所有影响渲染的输入：签名不变说明画面完全一致，
// 可以跳过整个重绘（既避免闪烁，也保证「内容没变就不打扰用户」）。
func (s *proxyViewState) signature(nameWidth, visible, cardsPerRow int) string {
	var sb strings.Builder
	// 参与签名的只有真正影响画面的输入：宽度（决定截断与每行卡片数）、
	// 可视行数、滚动位置、当前组与光标。滚动位置变化必须触发重绘，
	// 否则滚轮滚动了但画面不动。
	fmt.Fprintf(&sb, "w=%d;t=%d;c=%d;g=%q;n=%q;h=%q;", nameWidth, s.scrollTop, cardsPerRow, s.groupName, s.cursorName, s.hoverName)
	group := s.currentGroup()
	if group == nil {
		return sb.String()
	}
	sb.WriteString(group.Name)
	sb.WriteByte('|')
	sb.WriteString(group.Now)
	for _, node := range group.Nodes {
		sb.WriteByte('|')
		sb.WriteString(node.Name)
		sb.WriteByte(':')
		sb.WriteString(node.Type)
		fmt.Fprintf(&sb, ":%d", node.Delay)
	}
	return sb.String()
}

// dropdownSync 在不触发用户回调的前提下同步下拉框选项。
//
// 背景：tview 的 DropDown.SetCurrentOption 会调用选项回调（dropdown.go），
// 旧实现每次同步都调用它，而回调里重置了 currentPage，
// 导致每 5 秒把用户翻到的第 3 页弹回第 1 页。
type dropdownSync struct {
	last     []string
	suppress bool
}

// Sync 用给定选项静默更新下拉框并选中 index，返回选项列表是否被重建。
func (s *dropdownSync) Sync(dd *tview.DropDown, opts []string, index int, handler func(string, int)) bool {
	rebuilt := !s.sameOptions(opts)
	if rebuilt {
		dd.SetOptions(opts, nil)
		s.last = append([]string(nil), opts...)
	}
	// 用户回调统一套一层守卫，即使将来 tview 在设置选项时再次触发回调，
	// 也不会改动页码/光标等视图状态。
	dd.SetSelectedFunc(func(text string, i int) {
		if s.suppress || handler == nil {
			return
		}
		handler(text, i)
	})
	s.suppress = true
	dd.SetCurrentOption(index)
	s.suppress = false
	return rebuilt
}

// sameOptions 比较本次与上次的选项文本是否一致。
func (s *dropdownSync) sameOptions(opts []string) bool {
	if len(s.last) != len(opts) {
		return false
	}
	for i := range opts {
		if s.last[i] != opts[i] {
			return false
		}
	}
	return true
}
