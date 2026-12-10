package view

import (
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/rivo/uniseg"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
	"mihomotui/mihomotui/ui/widget"
)

// NewProxyPage 创建代理页面。
//
// 刷新策略（完全手动）：
//   - 进入页面、点「刷新」/按 r、点「测试延迟」、点单个节点「测」才会更新数据；
//   - 没有任何后台定时轮询，页面不会再自己跳动；
//   - 除「测试延迟」外，任何更新都不改变节点顺序、页码与光标；
//   - 渲染签名不变时完全不重绘。
func NewProxyPage(app *tview.Application) tview.Primitive {
	state := &proxyViewState{}
	var (
		ddSync    dropdownSync
		visible   = atomic.Bool{}
		loading   = atomic.Bool{}
		isTesting = atomic.Bool{}
		nodeTests = atomic.Int32{}
	)
	visible.Store(true)

	// 自适应参数
	visibleRows := 4 // 可视区能放下的卡片行数
	cardsPerRow := 2
	cardHeight := 4
	cardMinWidth := 24
	// 最近一次绘制时的可用宽度，用于按卡片实际宽度截断过长的节点名，
	// 避免名称换行后把类型/延迟那一行挤出卡片。
	pageWidth := 0

	// 与 mihomo 配置和 provider 健康检查使用同一测试地址。此前此页面
	// 硬编码 gstatic，在部分网络和新版内核下会导致测速失败而代理仍可用。
	testURL := core.GlobalConfig().Mihomo.TestURL
	if testURL == "" {
		testURL = "http://cp.cloudflare.com/generate_204"
	}

	// 顶部工具栏：代理组下拉框 + 测试延迟 + 刷新
	groupDropdown := tview.NewDropDown().
		SetLabel(" " + kit.T("proxy.group")).
		SetFieldBackgroundColor(tview.Styles.PrimitiveBackgroundColor)

	testBtn := tview.NewButton(" " + kit.T("proxy.test_delay") + " ")
	testBtn.SetBorder(false)

	refreshBtn := tview.NewButton(" " + kit.T("common.refresh") + " ")
	refreshBtn.SetBorder(false)

	toolbar := tview.NewFlex().
		AddItem(groupDropdown, 0, 1, false).
		AddItem(nil, 2, 0, false).
		AddItem(testBtn, 14, 0, false).
		AddItem(nil, 2, 0, false).
		AddItem(refreshBtn, 10, 0, false)

	// 节点卡片区域
	nodesFlex := tview.NewFlex().SetDirection(tview.FlexRow)

	// 底部状态栏：显示可视范围与总数（不是页码——列表是连续滚动的）
	pageInfo := tview.NewTextView().
		SetTextAlign(tview.AlignCenter).
		SetDynamicColors(true)

	bottomBar := tview.NewFlex().
		AddItem(pageInfo, 0, 1, false)

	// 先声明后赋值，解决 render 与各操作回调之间的循环引用。
	var (
		render            func(force bool)
		syncDropdown      func()
		refreshFromServer func()
		selectNode        func(groupName, nodeName string)
		testSingleNode    func(groupName, nodeName string)
		testAllNodes      func()
	)

	// 滚动区：卡片列表 + 右侧单独占一列的滑动条。
	// 滑动条独立成列而不是画在内容里，卡片宽度计算就不必为它让位。
	scrollList := widget.NewScrollBar(
		func() (total, top, height int) {
			return state.totalRows(cardsPerRow), state.scrollTop, visibleRows
		},
		func(top int) {
			state.scrollTo(top, visibleRows, cardsPerRow)
			render(false)
		},
	)
	scrollArea := tview.NewFlex().
		AddItem(nodesFlex, 0, 1, false).
		AddItem(scrollList, 1, 0, false)

	// nodeNameWidth 计算卡片内节点名的可用显示宽度（左右边框 2 列、
	// 右侧「测」按钮 4 列、首行「 ● 」前缀 3 列、右侧留白 1 列）。
	// 宽度未知（首帧）时返回 0，表示不截断。
	// 滑动条单独占一列，必须从可用宽度里扣掉，否则长名称会被多算一格。
	nodeNameWidth := func() int {
		if cardsPerRow <= 0 || pageWidth <= 0 {
			return 0
		}
		return max((pageWidth-1)/cardsPerRow-10, 8)
	}

	// render 按当前视图状态重绘卡片。
	// force=false 时先比较渲染签名，内容完全一致则直接返回，避免无谓重建与闪烁。
	render = func(force bool) {
		nameWidth := nodeNameWidth()
		sig := state.signature(nameWidth, visibleRows, cardsPerRow)
		if !force && sig == state.lastSig {
			return
		}
		state.lastSig = sig

		nodesFlex.Clear()
		group := state.currentGroup()
		if group == nil || len(group.Nodes) == 0 {
			pageInfo.SetText("")
			empty := tview.NewTextView().
				SetTextAlign(tview.AlignCenter).
				SetText("\n" + kit.T("proxy.empty"))
			nodesFlex.AddItem(empty, 0, 1, false)
			return
		}

		total := len(group.Nodes)
		totalRows := state.totalRows(cardsPerRow)
		// 注意：这里只做越界收敛，不调用 ensureVisible。
		// 否则拖动滑动条（视口由用户决定）会被光标立刻拉回去。
		// 光标可见性由各入口自己负责：moveByRows 调 ensureVisible，
		// scrollTo 调 snapCursorIntoView。
		state.clampScroll(totalRows, visibleRows)

		// 连续滚动：从 scrollTop 行开始渲染到可视区底部为止。
		// 只构造可见的卡片，滚得再远也不会一次性创建全部节点。
		start := state.scrollTop * cardsPerRow
		end := min(start+visibleRows*cardsPerRow, total)
		pageInfo.SetText(fmt.Sprintf(" %d-%d / %d ", start+1, end, total))

		// 预分配矩形槽位：append 可能扩容换底层数组，
		// 若卡片持有指向旧数组元素的指针，回写就会写到废弃内存里。
		// 可见卡片数上限是 visibleRows*cardsPerRow，一次分配足够。
		state.nodeRects = make([]proxyCardRect, 0, visibleRows*cardsPerRow+cardsPerRow)

		var rowFlex *tview.Flex
		count := 0
		for i := start; i < end; i++ {
			if count%cardsPerRow == 0 {
				if rowFlex != nil {
					nodesFlex.AddItem(rowFlex, cardHeight, 0, false)
				}
				rowFlex = tview.NewFlex()
			}

			node := group.Nodes[i]
			// 回调只捕获名字（值拷贝），不捕获下标也不持有旧切片指针：
			// 节点顺序可能因测速重排而变，旧指针在刷新后也已失效。
			groupName, nodeName := group.Name, node.Name
			card := createProxyCard(node, proxyCardState{
				Selected: nodeName == group.Now,
				Focused:  nodeName == state.cursorName,
				Hovered:  nodeName == state.hoverName,
			}, nameWidth,
				func() { selectNode(groupName, nodeName) },
				func() { testSingleNode(groupName, nodeName) },
			)
			// 每张卡片一个独立矩形槽位，由 namedCard.Draw 在绘制时回写。
			// 这样鼠标反查用的坐标必然与屏幕上看到的一致。
			state.nodeRects = append(state.nodeRects, proxyCardRect{name: nodeName})
			slot := &state.nodeRects[len(state.nodeRects)-1]
			rowFlex.AddItem(&namedCard{Primitive: card, name: nodeName, rect: slot}, 0, 1, false)
			count++
		}
		if rowFlex != nil {
			nodesFlex.AddItem(rowFlex, cardHeight, 0, false)
		}
	}

	// syncDropdown 静默同步策略组下拉框（不触发用户回调，不重置页码）。
	syncDropdown = func() {
		state.normalizeGroup()
		opts := make([]string, len(state.groups))
		for i, g := range state.groups {
			// 策略组名同样可能含国旗/方括号，按显示宽度归一化。
			opts[i] = kit.SanitizeDisplayText(g.Name)
		}
		index := indexOfGroup(state.groups, state.groupName)
		if index < 0 {
			index = 0
		}
		ddSync.Sync(groupDropdown, opts, index, func(_ string, i int) {
			// 仅在用户真正切换策略组时执行：重置到该组的第一页。
			if i < 0 || i >= len(state.groups) {
				return
			}
			state.groupName = state.groups[i].Name
			state.cursorName = ""
			state.scrollTop = 0
			state.normalizeGroup()
			render(false)
		})
	}

	// refreshFromServer 主动拉取一次策略组数据并按保序方式合并。
	// 同一时刻只允许一个请求在飞行中，避免结果互相覆盖。
	refreshFromServer = func() {
		if !loading.CompareAndSwap(false, true) {
			return
		}
		go func() {
			defer loading.Store(false)
			// 先从 daemon 状态同步实际运行内核版本，再访问 mihomo REST API。
			// 这覆盖服务在 TUI 打开期间被 systemd 重启或切换版本的情况。
			if client, err := core.GetIPCClient(); err == nil {
				_, _ = client.IPCGetMihomoStatus()
			}
			api, err := core.GetMihomoAPI()
			if err != nil {
				return
			}
			groups, err := api.GetProxyGroups()
			if err != nil {
				core.Warnf("获取代理组失败: %v", err)
				return
			}
			app.QueueUpdateDraw(func() {
				if !visible.Load() {
					return
				}
				state.applyServerGroups(groups)
				syncDropdown()
				render(false)
			})
		}()
	}

	// selectNode 提交选中：把该节点交给 mihomo，同时把光标移到它上面。
	//
	// 选中（group.Now）与焦点（cursorName）是两个独立状态：
	// 这里是一次明确的"就用这个"操作，所以两者都更新。
	// 远端失败时把 Now 回滚，避免界面显示一个并未生效的节点。
	selectNode = func(groupName, nodeName string) {
		prev := ""
		if i := indexOfGroup(state.groups, groupName); i >= 0 {
			prev = state.groups[i].Now
		}
		state.cursorName = nodeName
		state.applySelection(groupName, nodeName)
		state.ensureVisible(visibleRows, cardsPerRow)
		render(false)

		go func() {
			api, err := core.GetMihomoAPI()
			if err != nil {
				return
			}
			if err := api.SelectProxy(groupName, nodeName); err != nil {
				core.Warnf("选择代理失败: %v", err)
				// 回滚到操作前的选中节点，界面不能停留在未生效的状态。
				app.QueueUpdateDraw(func() {
					state.applySelection(groupName, prev)
					render(false)
				})
			}
		}()
	}

	// testSingleNode 测试单个节点。结果按名称写回，并让光标跟随该节点
	// （重排后仍指向同一个节点，不会跳回第一个）。
	testSingleNode = func(groupName, nodeName string) {
		if isTesting.Load() {
			return // 批量测速进行中，忽略单节点测试，避免结果互相覆盖
		}
		nodeTests.Add(1)
		if state.setNodeDelay(groupName, nodeName, core.DelayTesting) {
			render(false)
		}
		go func() {
			// 计数必须在协程结束时释放，否则启动瞬间就会被减回去。
			defer nodeTests.Add(-1)
			delay := core.DelayTimeout
			api, err := core.GetMihomoAPI()
			if err == nil {
				d, derr := api.TestProxyDelayValue(nodeName, testURL, 5000)
				switch {
				case derr != nil, d == 0:
					delay = core.DelayTimeout
				default:
					delay = d
				}
			}
			app.QueueUpdateDraw(func() {
				if !visible.Load() {
					return
				}
				if state.setNodeDelay(groupName, nodeName, delay) {
					state.sortAndFollow()
				}
				render(false)
			})
		}()
	}

	// testAllNodes 批量测速。完成后按延迟重排，并让页码跟随原选中节点。
	testAllNodes = func() {
		group := state.currentGroup()
		if group == nil || len(group.Nodes) == 0 {
			return
		}
		groupName := group.Name

		// 正在测试时点击 = 中断：把「测试中」收尾为超时。
		if isTesting.Load() {
			isTesting.Store(false)
			testBtn.SetLabel(" " + kit.T("proxy.test_delay") + " ")
			state.resolveTesting(groupName, core.DelayTimeout)
			render(false)
			return
		}
		if nodeTests.Load() > 0 {
			return // 有单节点测试在进行，避免状态互相干扰
		}
		isTesting.Store(true)
		testBtn.SetLabel(" " + kit.T("proxy.stop_test") + " ")
		state.markGroupTesting(groupName)
		render(false)

		go func() {
			defer func() {
				app.QueueUpdateDraw(func() {
					// 用户可能已经中断并重新开始测试，此时不要把按钮改回默认。
					if !isTesting.Load() {
						testBtn.SetLabel(" " + kit.T("proxy.test_delay") + " ")
					}
				})
			}()
			delays, err := func() (map[string]int, error) {
				api, aerr := core.GetMihomoAPI()
				if aerr != nil {
					return nil, aerr
				}
				return api.TestGroupDelayParsed(groupName, testURL, 5000)
			}()

			app.QueueUpdateDraw(func() {
				if !visible.Load() {
					isTesting.Store(false)
					return
				}
				// 用户中断或批量测试失败：把「测试中」收尾，不写回任何结果。
				if !isTesting.Load() {
					state.resolveTesting(groupName, core.DelayTimeout)
					render(false)
					return
				}
				isTesting.Store(false)
				if err != nil {
					core.Warnf("批量测试失败: %v", err)
					state.resolveTesting(groupName, core.DelayTimeout)
					render(false)
					return
				}
				state.applyDelays(groupName, delays)
				// 其余未返回结果的节点按超时收尾。
				state.resolveTesting(groupName, core.DelayTimeout)
				state.sortAndFollow()
				render(false)
			})
		}()
	}

	testBtn.SetSelectedFunc(testAllNodes)
	refreshBtn.SetSelectedFunc(refreshFromServer)

	// 主布局
	page := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(toolbar, 3, 0, false).
		AddItem(scrollArea, 0, 1, false).
		AddItem(bottomBar, 1, 0, false)

	// 页面级键盘捕获：方向键在节点卡片间导航，r 手动刷新。
	page.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if app.GetFocus() != page {
			return event
		}
		group := state.currentGroup()
		if group == nil {
			return event
		}
		total := len(group.Nodes)
		cur := indexOfNode(group.Nodes, state.cursorName)

		switch event.Key() {
		case tcell.KeyTab:
			app.SetFocus(groupDropdown)
			return nil
		case tcell.KeyRune:
			switch event.Rune() {
			case 'r', 'R':
				refreshFromServer()
				return nil
			}
			return event
		case tcell.KeyRight:
			// 右移一格（同一行的下一张卡），到行末则换到下一行行首。
			// 连续滚动下"换行"就是光标继续往后走，不需要单独处理翻页。
			if cur >= 0 && cur < total-1 {
				state.cursorName = group.Nodes[cur+1].Name
				state.ensureVisible(visibleRows, cardsPerRow)
				render(false)
			}
			return nil
		case tcell.KeyLeft:
			if cur > 0 {
				state.cursorName = group.Nodes[cur-1].Name
				state.ensureVisible(visibleRows, cardsPerRow)
				render(false)
			}
			return nil
		case tcell.KeyDown:
			// 按行移动：一行有多张卡，所以一次跨 cardsPerRow 个节点。
			if state.moveByRows(1, visibleRows, cardsPerRow) {
				render(false)
			}
			return nil
		case tcell.KeyUp:
			if state.moveByRows(-1, visibleRows, cardsPerRow) {
				render(false)
			}
			return nil
		case tcell.KeyPgDn:
			// 向下翻一屏：光标跨一屏，视口随之滚动（与 ↓ 同一条路径）。
			// 不能只滚动视口而不动光标，否则下一个 ↓ 会把视口拉回光标处，
			// 表现为"翻页后又弹回来"。
			moved := false
			for i := 0; i < visibleRows; i++ {
				if !state.moveByRows(1, visibleRows, cardsPerRow) {
					break
				}
				moved = true
			}
			if moved {
				render(false)
			}
			return nil
		case tcell.KeyPgUp:
			moved := false
			for i := 0; i < visibleRows; i++ {
				if !state.moveByRows(-1, visibleRows, cardsPerRow) {
					break
				}
				moved = true
			}
			if moved {
				render(false)
			}
			return nil
		case tcell.KeyHome:
			state.scrollTop = 0
			if len(group.Nodes) > 0 {
				state.cursorName = group.Nodes[0].Name
			}
			render(false)
			return nil
		case tcell.KeyEnd:
			if total > 0 {
				state.cursorName = group.Nodes[total-1].Name
				state.ensureVisible(visibleRows, cardsPerRow)
				render(false)
			}
			return nil
		case tcell.KeyEnter:
			// Enter 才是"提交"：把焦点所在节点交给 mihomo。
			// 方向键/滚轮只移动焦点，不会切换实际生效的节点。
			if cur >= 0 {
				selectNode(group.Name, group.Nodes[cur].Name)
			}
			return nil
		}
		return event
	})

	// 悬停节流：鼠标移动事件数量极大（tcell 默认上报每个格子的移动），
	// 而每次重绘约 100µs 量级、tview 每次事件后还会整屏重画，
	// 逐事件重绘会让事件队列堆积，表现为"鼠标移过去 2-3 秒后才跟上"。
	//
	// 两个措施：
	//  1. 冷却是时间闸门，窗口内的移动事件只记下最新位置，不重绘；
	//  2. 重绘通过 QueueUpdateDraw 合并，窗口结束时只画最新那一帧。
	var (
		hoverMu      sync.Mutex
		hoverPending bool
		hoverLastAt  time.Time
	)
	const hoverThrottle = 60 * time.Millisecond

	// applyHover 把最新鼠标位置换算成悬停节点。
	// 只有悬停目标真正变化时才标记需要重绘，避免同一张卡片上反复重画。
	applyHover := func(px, py int) bool {
		name := state.nodeAt(px, py)
		if name == state.hoverName {
			return false
		}
		state.hoverName = name
		// 悬停时同步把焦点移过去：鼠标所在处就是"当前查看"的位置。
		if name != "" {
			state.cursorName = name
		}
		return true
	}

	// scheduleHoverRedraw 用合并的方式安排一次重绘。
	// 窗口内的多次移动会共享同一次绘制，事件再多也不会堆积。
	scheduleHoverRedraw := func() {
		hoverMu.Lock()
		if hoverPending {
			hoverMu.Unlock()
			return
		}
		wait := hoverThrottle - time.Since(hoverLastAt)
		if wait < 0 {
			wait = 0
		}
		hoverPending = true
		time.AfterFunc(wait, func() {
			hoverMu.Lock()
			hoverPending = false
			hoverLastAt = time.Now()
			hoverMu.Unlock()
			app.QueueUpdateDraw(func() {
				if visible.Load() {
					render(false)
				}
			})
		})
		hoverMu.Unlock()
	}

	// 滚轮滚动 + 鼠标悬停聚焦，统一挂在页面级 mouse capture 上。
	//
	// 必须挂在 page 上而不是卡片上：卡片是每次重绘时新建的，
	// 挂在那里会随重绘反复安装，且在无节点时无处可挂。
	page.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		// 悬停只移动焦点，不改变实际生效的节点。
		if action == tview.MouseMove && event != nil {
			px, py := event.Position()
			if applyHover(px, py) {
				scheduleHoverRedraw()
			}
			// 返回 nil 事件 + 非 MouseConsumed 的 action：
			// Box.WrapMouseHandler 只在 action==MouseConsumed 时置 consumed=true，
			// 而 tview 仅在这个布尔为真时才整屏重绘。于是这次移动既不会
			// 派发给子控件，也不会触发一次约 100µs 的整屏重画，
			// 重绘完全由 scheduleHoverRedraw 的 60ms 窗口合并。
			return tview.MouseMove, nil
		}
		// 鼠标松开时清掉悬停高亮。
		if action == tview.MouseLeftUp && state.hoverName != "" {
			state.hoverName = ""
			render(false)
		}
		return proxyScrollCapture(state,
			func() int { return visibleRows },
			func() int { return cardsPerRow },
			render,
		)(action, event)
	})

	// 自适应：根据终端宽高动态计算可视行数和每行卡片数
	lastWidth, lastHeight := 0, 0
	page.SetDrawFunc(func(screen tcell.Screen, x, y, width, height int) (int, int, int, int) {
		// 宽度自适应：每行卡片数（滑动条单独占一列，从可用宽度里扣掉）
		newCardsPerRow := min(max((width-1)/cardMinWidth, 1), 4)

		// 高度自适应：可视行数（toolbar 3 行 + bottomBar 1 行）
		availableHeight := max(height-4, cardHeight)
		newVisibleRows := max(availableHeight/cardHeight, 1)

		// 只在变化时刷新，避免无限循环
		if width != lastWidth || height != lastHeight ||
			newVisibleRows != visibleRows || newCardsPerRow != cardsPerRow {
			lastWidth = width
			lastHeight = height
			pageWidth = width
			visibleRows = newVisibleRows
			cardsPerRow = newCardsPerRow
			// 终端尺寸变化会改变渲染签名，因此这里必须强制重绘。
			render(true)
		}

		// 注意：不要在这里采集卡片矩形。SetDrawFunc 早于子项布局，
		// 此时所有卡片坐标还是 (0,0)，采集出来的反查表会把每次悬停
		// 都解析成第一张卡片。矩形由 namedCard.Draw 在绘制时回写。

		return x, y, width, height
	})

	render(true)

	return &proxyPage{
		Primitive: page,
		onShow: func() {
			visible.Store(true)
			// 每次进入页面拉取一次最新数据（取代原来的定时轮询）。
			refreshFromServer()
		},
		onStop: func() { visible.Store(false) },
	}
}

// proxyPage 包装代理页并实现 kit.Page / kit.Shower 生命周期：
// 切到其他页面时停止接收数据，切回时立即刷新一次。
// 这也取代了原先永不停止的后台轮询 goroutine。
type proxyPage struct {
	tview.Primitive
	onShow func()
	onStop func()
}

// OnShow 页面被切换为可见时调用。
func (p *proxyPage) OnShow() {
	if p.onShow != nil {
		p.onShow()
	}
}

// Stop 页面被切走时调用。
func (p *proxyPage) Stop() {
	if p.onStop != nil {
		p.onStop()
	}
}

// proxyCardRect 记录一张已渲染卡片的屏幕矩形，用于鼠标悬停时反查节点。
type proxyCardRect struct {
	name string
	x, y int
	w, h int
}

// hit 判断坐标是否落在该卡片内。
func (r proxyCardRect) hit(px, py int) bool {
	return px >= r.x && px < r.x+r.w && py >= r.y && py < r.y+r.h
}

// nodeAt 返回坐标 (px,py) 命中的节点名；未命中返回空串。
// 矩形由 namedCard.Draw 在每次绘制时回写，因此坐标始终与屏幕一致。
func (s *proxyViewState) nodeAt(px, py int) string {
	for _, r := range s.nodeRects {
		if r.hit(px, py) {
			return r.name
		}
	}
	return ""
}

// namedCard 把节点名和卡片绑在一起，便于绘制时按坐标反查节点。
// tview 的 Flex 只保存 Primitive，节点名无法从中读出，所以在这里携带。
//
// 卡片矩形在 Draw 里回写：Flex 会在调用 Draw 之前 SetRect，
// 因此 Draw 执行时坐标已经确定，这是唯一能拿到真实位置的安全时机
// （页面级 SetDrawFunc 早于子项布局，那时读到的全是 0）。
type namedCard struct {
	tview.Primitive
	name string
	rect *proxyCardRect
}

// Draw 记录本次绘制的实际矩形，再正常绘制卡片。
func (c *namedCard) Draw(screen tcell.Screen) {
	if c.rect != nil {
		x, y, w, h := c.GetRect()
		*c.rect = proxyCardRect{name: c.name, x: x, y: y, w: w, h: h}
	}
	c.Primitive.Draw(screen)
}

// proxyScrollCapture 构造滚轮捕获：按行移动选中节点，越界自动翻页。
//
// 与键盘上下键走同一条路径（moveByRows），因此滚一格和按一次 ↓ 的效果
// 完全一致，不会出现「鼠标滚得和键盘跳得不一样」。每页数量与每行数量
// 用回调读取，因为这些值由绘制函数按终端尺寸动态计算。
func proxyScrollCapture(state *proxyViewState, perPage, cardsPerRow func() int, render func(bool)) func(tview.MouseAction, *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
	return func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		switch action {
		case tview.MouseScrollUp, tview.MouseScrollDown:
			delta := 1
			if action == tview.MouseScrollUp {
				delta = -1
			}
			if state.moveByRows(delta, perPage(), cardsPerRow()) {
				render(false)
			}
			// 始终消费：否则事件会漏给内层控件造成二次滚动。
			return tview.MouseConsumed, nil
		}
		return action, event
	}
}

// sortNodes 按延迟排序（低延迟优先，超时/未测试/测试中排最后）。
// 使用稳定排序，保证相同延迟的节点相对顺序不变，避免卡片无谓换位。
func sortNodes(nodes []core.ProxyNode) {
	sort.SliceStable(nodes, func(i, j int) bool {
		return delayLess(nodes[i], nodes[j])
	})
}

// delayLess 定义延迟排序的比较规则：有效延迟（>=0）按值升序排在最前，
// 无效状态内部按 超时(-1) > 未测试(-3) > 测试中(-2) 排列。
func delayLess(a, b core.ProxyNode) bool {
	di, dj := a.Delay, b.Delay
	if di == dj {
		return a.Name < b.Name
	}
	// 有效延迟（>=0）优先，按值升序（低延迟在前）
	if di >= 0 && dj >= 0 {
		return di < dj
	}
	// 有效延迟始终排在无效状态前面
	if di >= 0 {
		return true
	}
	if dj >= 0 {
		return false
	}
	// 无效状态内部：超时(-1) > 未测试(-3) > 测试中(-2)
	return di > dj
}

// cardMetaLine 生成卡片第二行（类型 + 延迟）。
// nameWidth 是节点名可用宽度，卡片内容宽度约为 nameWidth+4；
// 卡片较窄时先收紧间距、再截断类型，始终保证延迟完整可见——
// 延迟是本页面的核心信息，不能被类型挤掉。
func cardMetaLine(typeName, delayText string, nameWidth int) string {
	const indent = "    "
	if nameWidth <= 0 {
		// 宽度未知（首帧）：保持原布局，由终端裁剪。
		return indent + typeName + "    " + delayText
	}
	contentWidth := nameWidth + 4
	if w := len(indent) + uniseg.StringWidth(typeName) + len(indent) + uniseg.StringWidth(delayText); w <= contentWidth {
		return indent + typeName + indent + delayText
	}
	budget := contentWidth - len(indent) - 1 - uniseg.StringWidth(delayText)
	if budget < 4 {
		budget = 4
	}
	return indent + kit.TruncateDisplay(typeName, budget) + " " + delayText
}

// proxyCardState 描述一张节点卡片的视觉状态。
//
// 三种状态必须是正交的（可以同时成立），因为"焦点"和"选中"
// 是两个独立概念：
//   - Selected：该节点是 mihomo 实际生效的节点（group.Now），
//     只由 Enter 或鼠标点击改变；用 ✓ 标题 + 实心强调色左边条表示；
//   - Focused：键盘/滚轮当前停留的节点，用粗焦点边框表示；
//   - Hovered：鼠标悬停的节点，选中态与焦点态都缺席时才生效，
//     用弱化的选中底色表示"可点击"。
//
// 之前的实现只有一个 bool，导致"浏览到别的节点"时当前生效节点的高亮
// 消失了，用户无法分辨哪个是正在使用的节点。
type proxyCardState struct {
	Selected bool
	Focused  bool
	Hovered  bool
}

// createProxyCard 创建代理节点卡片。
// nameWidth 是节点名可用的显示宽度（0 表示按终端裁剪不预处理），
// 超过该宽度的名称会被截断，保证类型/延迟行始终可见。
func createProxyCard(node core.ProxyNode, st proxyCardState, nameWidth int, onClick func(), onTest func()) tview.Primitive {
	// 延迟颜色与文本
	delayColor := widget.DelayColor(node.Delay)
	delayText := widget.DelayText(node.Delay)

	// 节点名来自订阅，可能含国旗 emoji、方括号或超长中文：
	// 必须归一化显示宽度并转义 tview 标签，否则会出现起始字符重叠或文字被吞。
	displayName := kit.DisplayName(node.Name, nameWidth)
	displayType := kit.SanitizeDisplayText(node.Type)
	metaLine := cardMetaLine(displayType, delayText, nameWidth)

	// 第一行左侧的状态符号：
	//   ✓ 正在使用（选中）  ▸ 键盘停留（焦点）  ● 普通节点
	//
	// symbolTag 用于文本标签（需要颜色名串），symbolColor 用于边框/标题
	// （需要 tcell.Color）。两者指同一个颜色，但 API 类型不同，必须分开存。
	symbol := "●"
	symbolTag := delayColor
	symbolColor := kit.ColorMuted
	switch {
	case st.Selected:
		symbol = "✓"
		symbolTag = core.ColorOK
		symbolColor = kit.ColorOK
	case st.Focused:
		symbol = "▸"
		symbolTag = core.ColorAccent
		symbolColor = kit.ColorAccent
	}

	// 节点名颜色按"选中 > 焦点 > 普通"取舍，保证一眼能看出正在用哪个。
	nameTag := "[::b]"
	switch {
	case st.Selected:
		nameTag = "[" + core.ColorOK + "::b]"
	case st.Focused:
		nameTag = "[" + core.ColorAccent + "::b]"
	}

	text := fmt.Sprintf(
		" [%s]%s[-] %s%s[-:-:-]\n[%s]%s[-]",
		symbolTag, symbol, nameTag, displayName, delayColor, metaLine,
	)

	info := tview.NewTextView().
		SetText(text).
		SetDynamicColors(true).
		// 关闭自动换行：长名称按卡片宽度裁剪（已提前截断），
		// 不再把第二行类型/延迟挤到卡片外。
		SetWrap(false).
		// 关闭滚动：否则滚轮会被这个两行的 TextView 当成「滚动节点名文本」
		// 消费掉，翻页逻辑永远收不到事件。
		SetScrollable(false)

	// 单独测试按钮
	testBtn := tview.NewButton(kit.T("proxy.test"))
	testBtn.SetBorder(false)
	testBtn.SetSelectedFunc(onTest)

	// 卡片布局：信息 + 测试按钮
	card := tview.NewFlex().
		AddItem(info, 0, 1, false).
		AddItem(testBtn, 4, 0, true)
	card.SetBorder(true)
	card.SetTitleAlign(tview.AlignLeft)

	// 视觉层级：标题 + 边框 + 符号，多层表达，不只靠颜色区分。
	switch {
	case st.Selected:
		// 正在使用：最强调。绿色 ✓ 标题 + 粗绿边框。
		card.SetTitle(" ✓ ")
		card.SetTitleColor(symbolColor)
		card.SetBorderColor(symbolColor)
		card.SetBorderAttributes(tcell.AttrBold)
	case st.Focused:
		// 键盘/鼠标停留：强调色 ▸ 标题 + 粗强调边框，但不用 ✓（尚未生效）。
		card.SetTitle(" ▸ ")
		card.SetTitleColor(symbolColor)
		card.SetBorderColor(symbolColor)
		card.SetBorderAttributes(tcell.AttrBold)
	case st.Hovered:
		// 鼠标悬停（既非选中也非焦点时）：只给弱边框表示"可点击"。
		card.SetBorderColor(kit.ColorTextDim)
	default:
		// 普通节点保持默认低对比边框，界面才不会框线密布。
	}

	// 整张卡片可点击选中：点边框、空白处、节点名都能选中。
	// 「测」按钮是可点击控件，点它应当是测速而不是选中，所以先排除按钮区域。
	card.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		if action != tview.MouseLeftClick && action != tview.MouseLeftDown {
			return action, event
		}
		if event != nil {
			if x, y := event.Position(); testBtn.InRect(x, y) {
				return action, event
			}
		}
		onClick()
		return action, event
	})

	// 内层 TextView 会抢焦点并在点击时 setFocus(自己)，页面级方向键守卫
	// （app.GetFocus() != page）随即把按键全部放行，鼠标点过一次后键盘就废了。
	// 在信息区范围内消费掉事件，让焦点留在页面本身；范围外的点击
	// （如「测」按钮）原样放行，不影响按钮自身处理。
	info.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		if event != nil {
			if x, y := event.Position(); info.InRect(x, y) {
				return tview.MouseConsumed, nil
			}
		}
		return action, event
	})

	return card
}
