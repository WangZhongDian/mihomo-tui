package view

import (
	"fmt"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
	"mihomotui/mihomotui/ui/widget"
)

// NewRulesPage 创建规则页面（包含规则列表和规则订阅两个 Tab）
func NewRulesPage(app *tview.Application) tview.Primitive {
	pages := tview.NewPages()
	pages.Focus(func(p tview.Primitive) { app.SetFocus(p) })

	activeTab := 0 // 0 = 规则列表, 1 = 规则订阅, 2 = 自定义规则, 3 = 内置规则

	// ===== 规则列表页面 =====
	rulesListPage := newRulesListPage(app, pages)

	// ===== 规则订阅页面 =====
	ruleProviderPage := newRuleProviderPage(app, pages)

	// ===== 自定义规则页面 =====
	customRulesPage := newCustomRulesPage(app, pages)

	// ===== 内置规则页面 =====
	builtInRulesPage := newBuiltInRulesPage(app, pages)

	pages.AddPage("rules_list", rulesListPage, true, true)
	pages.AddPage("rule_providers", ruleProviderPage, true, false)
	pages.AddPage("custom_rules", customRulesPage, true, false)
	pages.AddPage("builtin_rules", builtInRulesPage, true, false)

	// ===== Tab 栏 =====
	//
	// 用 TabBar 而不是"给选中的按钮文字套方括号"：那种写法依赖 tview 会把
	// `[Label]` 当成颜色标签，英文标签（如 `[List]`）会被整段吞掉，中文标签
	// 则只是看起来像加了框。TabBar 把"选中"和"焦点"分开用配色表达。
	tabBar := widget.NewTabBar()
	var switchToTab func(tab int)
	tabBar.Add(kit.T("rules.tab.list"), func() { switchToTab(0) })
	tabBar.Add(kit.T("rules.tab.providers"), func() { switchToTab(1) })
	tabBar.Add(kit.T("rules.tab.custom"), func() { switchToTab(2) })
	tabBar.Add(kit.T("rules.tab.builtin"), func() { switchToTab(3) })
	tabBar.SetActive(activeTab)

	switchToTab = func(tab int) {
		if tab == activeTab {
			return
		}
		activeTab = tab
		tabBar.SetActive(tab)
		switch activeTab {
		case 0:
			pages.SwitchToPage("rules_list")
			app.SetFocus(rulesListPage)
		case 1:
			pages.SwitchToPage("rule_providers")
			app.SetFocus(ruleProviderPage)
		case 2:
			pages.SwitchToPage("custom_rules")
			app.SetFocus(customRulesPage)
		case 3:
			pages.SwitchToPage("builtin_rules")
			app.SetFocus(builtInRulesPage)
		}
	}

	// 主布局
	mainLayout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(tabBar, 1, 0, true).
		AddItem(pages, 0, 1, true)

	return mainLayout
}

// newRulesListPage 创建规则列表页面
func newRulesListPage(app *tview.Application, pages *tview.Pages) tview.Primitive {
	page, _ := newRulesListPageWithReload(app, pages)
	return page
}

// rulesListPage 暴露规则列表页的内部状态，供测试验证滚动保持不变。
//
// 存在的理由：这个页面有一个「每 10 秒后台刷新」的定时器，历史上它走的是
// 「用户改过滤条件」的路径，那条路径会重置 scrollTop，导致用户每隔几秒就被
// 弹回顶部。要锁住这个回归，测试必须能（1）注入规则数据、（2）读回滚动位置。
// 生产代码只通过 newRulesListPage 使用它，不感知这个类型。
type rulesListPage struct {
	Primitive tview.Primitive
	// Reload 模拟一次后台同步：把新规则灌进去并原地刷新。
	Reload func(rules []core.Rule)
	// ScrollTop 返回当前滚动位置（第几行）。
	ScrollTop func() int
}

// newRulesListPageWithReload 构造规则列表页，并返回后台刷新入口与滚动位置读取器。
func newRulesListPageWithReload(app *tview.Application, pages *tview.Pages) (tview.Primitive, *rulesListPage) {
	allRules := []core.Rule{}
	filteredRules := []core.Rule{}

	// 表格自身支持滚动（rowOffset），这里只补一条 1 列宽的滚动条：
	// tview 的 Table 没有独立滚动条控件，且它的 trackEnd 逻辑会在
	// 「剩余行数不足一屏」时吸附到底部，行为不符合「停在用户滚到的位置」。
	// 因此滚动位置完全由我们自己维护，写回 table.SetOffset。
	scrollTop := 0
	visibleRows := 10 // 由绘制函数按实际高度修正
	var updateStatus func()

	inputField := tview.NewInputField().
		SetPlaceholder(" " + kit.T("rules.filter.placeholder")).
		SetFieldBackgroundColor(tview.Styles.PrimitiveBackgroundColor)
	inputField.SetBorder(true)

	countInfo := tview.NewTextView().
		SetTextAlign(tview.AlignRight).
		SetDynamicColors(true)

	toolbar := tview.NewFlex().
		AddItem(inputField, 0, 1, true).
		AddItem(countInfo, 16, 0, false)

	table := tview.NewTable().
		SetBorders(false).
		SetSelectable(true, false).
		SetSeparator(' ')

	statusBar := tview.NewTextView().
		SetDynamicColors(true).
		SetText("")

	bottomBar := tview.NewFlex().
		AddItem(statusBar, 0, 1, false)

	pageInfoLen := func() int { return len(filteredRules) }

	// clampScrollTop 收敛滚动位置并写回表格。
	//
	// 表格共 len(filteredRules)+1 行（含表头），可视 visibleRows 行，
	// 因此最大偏移是「总行数 - 可视行数」。这一步同时兜住「数据骤减」：
	// 连接/规则从 200 条掉到 10 条时，若偏移仍停在 190，用户会看到一片空白。
	clampScrollTop := func() {
		total := pageInfoLen() + 1
		maxTop := max(total-visibleRows, 0)
		if scrollTop > maxTop {
			scrollTop = maxTop
		}
		if scrollTop < 0 {
			scrollTop = 0
		}
		table.SetOffset(scrollTop, 0)
	}

	var refreshTable func()
	refreshTable = func() {
		table.Clear()
		countInfo.SetText(fmt.Sprintf(" %d / %d ", len(filteredRules), len(allRules)))
		// 表头固定在首行（SetFixed 未启用，这里靠 Table 的行偏移自然滚走，
		// 因此把表头当作普通首行，滚动后不再重复绘制）。
		table.SetCell(0, 0, tview.NewTableCell(" # ").SetTextColor(kit.ColorAccentAlt).SetAttributes(tcell.AttrBold).SetAlign(tview.AlignCenter))
		table.SetCell(0, 1, tview.NewTableCell(" "+kit.T("rules.column.rule")+" ").SetTextColor(kit.ColorAccentAlt).SetAttributes(tcell.AttrBold))
		table.SetCell(0, 2, tview.NewTableCell(" "+kit.T("rules.column.type")+" ").SetTextColor(kit.ColorAccentAlt).SetAttributes(tcell.AttrBold))
		table.SetCell(0, 3, tview.NewTableCell(" "+kit.T("rules.column.policy")+" ").SetTextColor(kit.ColorAccentAlt).SetAttributes(tcell.AttrBold))
		for i := range filteredRules {
			r := filteredRules[i]
			row := i + 1
			idxCell := tview.NewTableCell(fmt.Sprintf(" %d ", i+1)).SetAlign(tview.AlignCenter)
			contentCell := tview.NewTableCell(" " + r.Content)
			typeCell := tview.NewTableCell(r.Type).SetTextColor(kit.ColorMuted)
			policyCell := tview.NewTableCell(r.Policy)
			switch r.Policy {
			case "DIRECT":
				policyCell.SetTextColor(kit.ColorOK)
			case "REJECT":
				policyCell.SetTextColor(kit.ColorBad)
			default:
				policyCell.SetTextColor(kit.ColorAccent)
			}
			table.SetCell(row, 0, idxCell)
			table.SetCell(row, 1, contentCell)
			table.SetCell(row, 2, typeCell)
			table.SetCell(row, 3, policyCell)
		}
		if len(filteredRules) == 0 {
			table.SetCell(1, 1, tview.NewTableCell(" "+kit.T("rules.empty.no_match")+" ").SetTextColor(kit.ColorMuted))
		}
		clampScrollTop()
		updateStatus()
	}

	// updateStatus 显示可视范围（换算见 tableScrollStatus）。
	updateStatus = func() {
		total := len(filteredRules)
		start, end := tableScrollStatus(scrollTop, visibleRows, total)
		statusBar.SetText(fmt.Sprintf(kit.T("rules.scroll_status"), start, end, total))
	}

	// 滚动条读取表格实际偏移，避免自己再维护第二份状态。
	scrollBar := widget.NewScrollBar(
		func() (total, top, height int) {
			// total 含表头行；height 含表头占用的 1 行。
			return len(filteredRules) + 1, scrollTop, visibleRows
		},
		func(top int) {
			scrollTop = top
			clampScrollTop()
			updateStatus()
		},
	)

	// applyFilter 按关键字重建 filteredRules。
	//
	// 是否重置滚动位置由调用方决定：用户改过滤条件时应回到顶部（结果集变了），
	// 但后台定时刷新只是同一份数据换了内容，不能把用户的滚动位置冲掉。
	applyFilter := func(keyword string) {
		lower := strings.ToLower(keyword)
		if lower == "" {
			filteredRules = make([]core.Rule, len(allRules))
			copy(filteredRules, allRules)
		} else {
			filteredRules = filteredRules[:0]
			for _, r := range allRules {
				if strings.Contains(strings.ToLower(r.Content), lower) ||
					strings.Contains(strings.ToLower(r.Type), lower) ||
					strings.Contains(strings.ToLower(r.Policy), lower) {
					filteredRules = append(filteredRules, r)
				}
			}
		}
	}

	// filter 是「用户主动改过滤条件」的入口：结果集变了，回到顶部合理。
	filter := func(keyword string) {
		applyFilter(keyword)
		scrollTop = 0
		refreshTable()
	}

	// refreshFromServer 拉取最新规则并原地刷新。
	//
	// 这是每 10 秒执行一次的后台同步：规则内容和数量基本不变，
	// 用户可能正滚到第 200 条查看。因此这里**不能**重置 scrollTop，
	// 也不能走 filter()——否则每次轮询都会把视口弹回顶部。
	// 滚动位置只需在条目变少时收敛（clampScrollTop 已处理）。
	refreshFromServer := func(rules []core.Rule) {
		allRules = rules
		applyFilter(inputField.GetText())
		refreshTable()
	}

	inputField.SetChangedFunc(func(text string) {
		filter(text)
	})

	scrollArea := tview.NewFlex().
		AddItem(table, 0, 1, false).
		AddItem(scrollBar, 1, 0, false)

	page := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(toolbar, 3, 0, true).
		AddItem(scrollArea, 0, 1, true).
		AddItem(bottomBar, 1, 0, true)

	// 滚轮：表格自己也处理滚轮（改 rowOffset），会把我们的 scrollTop 顶掉。
	// 统一挂到页面级并消费事件，让两个来源只有一个权威状态。
	page.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		switch action {
		case tview.MouseScrollUp, tview.MouseScrollDown:
			delta := 1
			if action == tview.MouseScrollUp {
				delta = -1
			}
			scrollTop += delta
			clampScrollTop()
			updateStatus()
			return tview.MouseConsumed, nil
		}
		return action, event
	})

	lastHeight := 0
	page.SetDrawFunc(func(screen tcell.Screen, x, y, width, height int) (int, int, int, int) {
		// toolbar 3 行 + bottomBar 1 行 = 4 行固定开销。
		rows := max(height-4, 2)
		if height != lastHeight || rows != visibleRows {
			lastHeight = height
			visibleRows = rows
			clampScrollTop()
			updateStatus()
		}
		return x, y, width, height
	})

	go func() {
		load := func() {
			api, err := core.GetMihomoAPI()
			if err != nil {
				return
			}
			rules, err := api.GetRulesParsed()
			if err != nil {
				return
			}
			// 关键：必须回到 UI 线程再改视图状态。这里直接调用会与绘制、
			// 与用户操作并发读写 filteredRules/scrollTop，属于数据竞争。
			appDo(app, func() {
				refreshFromServer(rules)
			})
		}
		load()
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			// 只在规则页可见时拉取与刷新：否则停在别的页面时这里仍每 10 秒
			// 触发整屏重绘（见 page_visibility.go）。
			if pageIsVisible("rules") {
				load()
			}
		}
	}()

	refreshTable()
	return page, &rulesListPage{
		Primitive: page,
		Reload:    refreshFromServer,
		ScrollTop: func() int { return scrollTop },
	}
}

// newRuleProviderPage 创建规则订阅页面
func newRuleProviderPage(app *tview.Application, pages *tview.Pages) tview.Primitive {
	cfg := core.GlobalConfig()

	// 结果提示：短文案走提示条，长文案（错误链/指引）仍是弹窗。
	// 需要用户决策的（选策略、确认恢复默认规则）仍用弹窗，不经这里。
	notify := func(level widget.ToastLevel, title, message string) {
		widget.ShowNoticeWithLevel(level, app, pages, title, message)
	}
	showError := func(title, message string) {
		notify(widget.ToastLevelError, title, message)
	}
	showSuccess := func(title, message string) {
		notify(widget.ToastLevelSuccess, title, message)
	}

	// 策略选择走乐观更新：点完立刻在卡片上看到新策略，写入在后台串行完成。
	// 导入/删除/刷新由服务端改配置，走 Reset 整份替换本地副本。
	var editor *optimisticConfig

	ruleProviders := []core.RuleProviderSubscription{}
	reloadRps := func() {
		src := cfg
		if editor != nil {
			src = editor.Snapshot()
		}
		ruleProviders = make([]core.RuleProviderSubscription, 0, len(src.RuleProviderSubscriptions))
		for _, meta := range src.RuleProviderSubscriptions {
			ruleProviders = append(ruleProviders, meta)
		}
	}
	reloadRps()

	// 视图状态：连续滚动 + 按标识记录的焦点（与订阅页同一套模型）。
	state := &listViewState{}
	visibleRows := 3 // 可视区能放下的卡片行数，由绘制函数按终端高度修正
	cardHeight := 8  // 3行内容 + 3个按钮 + 2个间隔 + 边框

	urlInput := tview.NewInputField().
		SetPlaceholder(" " + kit.T("rules.provider.url_placeholder")).
		SetFieldBackgroundColor(tview.Styles.PrimitiveBackgroundColor)
	urlInput.SetBorder(true)

	behaviorDropdown := tview.NewDropDown().
		SetOptions([]string{"classical", "domain", "ipcidr"}, nil).
		SetCurrentOption(0)
	behaviorDropdown.SetBorder(true).SetTitle(" " + kit.T("rules.column.type") + " ")

	proxyGroupDropdown := tview.NewDropDown().
		SetOptions(core.PolicyList, nil).
		SetCurrentOption(0)
	proxyGroupDropdown.SetBorder(true).SetTitle(" " + kit.T("rules.column.policy") + " ")

	importBtn := widget.NewButton(kit.T("rules.provider.import"))

	toolbar := tview.NewFlex().
		AddItem(urlInput, 0, 3, false).
		AddItem(behaviorDropdown, 14, 0, false).
		AddItem(proxyGroupDropdown, 14, 0, false).
		AddItem(importBtn, importBtn.MinWidth(), 0, false)

	listFlex := tview.NewFlex().SetDirection(tview.FlexRow)

	statusBar := tview.NewTextView().
		SetDynamicColors(true).
		SetText("")

	// 先声明闭包变量，避免循环引用（滚动条回调会用到 refreshCards）。
	refreshRp := func(idx int) {}
	deleteRp := func(idx int) {}
	refreshCards := func() {}
	var refreshCardsForce func(force bool)
	var ruleProviderCardText func(rp *core.RuleProviderSubscription) string

	// 滚动条独立占一列，卡片宽度计算不必为它让位。
	scrollBar := widget.NewScrollBar(
		func() (total, top, height int) {
			return len(ruleProviders), state.scrollTop, visibleRows
		},
		func(top int) {
			state.scrollTo(top, visibleRows, ruleProviderKeys(ruleProviders))
			refreshCards()
		},
	)
	scrollArea := tview.NewFlex().
		AddItem(listFlex, 0, 1, false).
		AddItem(scrollBar, 1, 0, false)

	bottomBar := tview.NewFlex().
		AddItem(statusBar, 0, 1, false)

	refreshRp = func(idx int) {
		if idx < 0 || idx >= len(ruleProviders) {
			return
		}
		name := ruleProviders[idx].Name
		go func() {
			client, err := core.GetIPCClient()
			if err != nil {
				appDo(app, func() { showError(kit.T("rules.provider.refresh_failed"), err.Error()) })
				return
			}
			if err := client.IPCRefreshRuleProvider(name); err != nil {
				appDo(app, func() { showError(kit.T("rules.provider.refresh_failed"), err.Error()) })
				return
			}
			cfg2, err := client.IPCGetConfig()
			appDo(app, func() {
				if err != nil {
					showError(kit.T("rules.provider.refresh_sync_failed"), err.Error())
					return
				}
				cfg = cfg2
				core.SyncConfigFromServer(cfg2)
				core.ResetMihomoAPI()
				editor.Reset(cfg2)
				reloadRps()
				refreshCards()
				showSuccess(kit.T("rules.provider.refresh_success"), kit.Tf("rules.provider.refreshed", map[string]any{"Name": name}))
			})
		}()
	}

	deleteRp = func(idx int) {
		if idx < 0 || idx >= len(ruleProviders) {
			return
		}
		name := ruleProviders[idx].Name
		go func() {
			client, err := core.GetIPCClient()
			if err != nil {
				appDo(app, func() {
					showError(kit.T("rules.provider.delete_failed"), err.Error())
				})
				return
			}
			if err := client.IPCDeleteRuleProvider(name); err != nil {
				appDo(app, func() {
					showError(kit.T("rules.provider.delete_failed"), err.Error())
				})
				return
			}
			cfg2, _ := client.IPCGetConfig()
			appDo(app, func() {
				if cfg2 != nil {
					cfg = cfg2
					core.SyncConfigFromServer(cfg2)
					core.ResetMihomoAPI()
					editor.Reset(cfg2)
				}
				reloadRps()
				// 焦点按标识记录，normalize 会把它收敛到真实存在的条目上，
				// 无需再手动修正下标。
				refreshCards()
			})
		}()
	}

	// refreshCards 重绘规则订阅列表。
	//
	// 连续滚动：只构建可视区内的卡片；force=false 时先比较渲染签名，
	// 内容与滚动位置完全一致则直接返回，避免闪烁与无谓的控件重建。
	refreshCardsForce = func(force bool) {
		keys := ruleProviderKeys(ruleProviders)
		state.normalize(keys)
		state.clampScroll(len(ruleProviders), visibleRows)

		start := state.scrollTop
		end := min(start+visibleRows, len(ruleProviders))

		texts := make([]string, 0, end-start)
		for i := start; i < end; i++ {
			texts = append(texts, ruleProviderCardText(&ruleProviders[i]))
		}
		sig := listSignature(texts, state.scrollTop, visibleRows, state.cursorKey)
		if !force && sig == state.lastSig {
			return
		}
		state.lastSig = sig

		listFlex.Clear()

		if len(ruleProviders) == 0 {
			empty := tview.NewTextView().
				SetTextAlign(tview.AlignCenter).
				SetText("\n" + kit.T("rules.provider.empty"))
			listFlex.AddItem(empty, 0, 1, false)
			statusBar.SetText(fmt.Sprintf(kit.T("rules.scroll_status"), 0, 0, 0))
			return
		}

		statusBar.SetText(fmt.Sprintf(kit.T("rules.scroll_status"), start+1, end, len(ruleProviders)))

		for i := start; i < end; i++ {
			idx := i
			rp := &ruleProviders[idx]
			focused := state.cursorKey == ruleProviderKey(rp)

			info := tview.NewTextView().SetText(texts[i-start]).SetDynamicColors(true)
			refreshBtn := widget.NewButton("↻")
			refreshBtn.SetSelectedFunc(func() {
				refreshRp(idx)
			})
			deleteBtn := widget.NewButton("✕")
			deleteBtn.SetSelectedFunc(func() {
				deleteRp(idx)
			})
			policyBtn := widget.NewButton(kit.T("rules.column.policy"))
			policyBtn.SetSelectedFunc(func() {
				si := cfg.FindRuleProviderByName(rp.Name)
				if si < 0 {
					return
				}
				currentPg := rp.ProxyGroup
				if currentPg == "" {
					currentPg = "Auto"
				}
				modal := widget.NewModal().
					SetText(kit.Tf("rules.provider.select_policy", map[string]any{"Name": rp.Name, "Current": currentPg})).
					AddButtons([]string{"Auto", "DIRECT", "REJECT", kit.T("common.cancel")}).
					SetDoneFunc(func(buttonIndex int, buttonLabel string) {
						pages.HidePage("policy_modal")
						pages.RemovePage("policy_modal")
						if buttonIndex == 3 {
							return
						}
						// 乐观更新：先改本地副本让卡片立刻显示新策略，提交在后台
						// 完成。此前要等一次完整 IPC（含热重载内核）才看到变化，
						// 点完像没点上。
						editor.Apply(func(fresh *core.Config) {
							if ri := fresh.FindRuleProviderByName(rp.Name); ri >= 0 {
								fresh.RuleProviderSubscriptions[ri].ProxyGroup = buttonLabel
							}
						})
						showSuccess(kit.T("rules.provider.update_success"), kit.Tf("rules.provider.policy_set", map[string]any{"Policy": buttonLabel}))
					})
				pages.AddPage("policy_modal", modal, true, true)
			})
			// 按钮纵向堆叠：固定 1 行高度 + 1 行间隔，宽度由外层列宽决定，
			// 胶囊在其中按文字长度居中。
			btnFlex := tview.NewFlex().SetDirection(tview.FlexRow).
				AddItem(refreshBtn, 1, 0, true).
				AddItem(nil, 1, 0, false).
				AddItem(deleteBtn, 1, 0, true).
				AddItem(nil, 1, 0, false).
				AddItem(policyBtn, 1, 0, true)
			card := tview.NewFlex().
				AddItem(info, 0, 1, false).
				AddItem(btnFlex, ruleProviderButtonColumnWidth(), 0, true)
			card.SetBorder(true)
			// 高亮：焦点用强调色粗边框，只表达「当前落点」。
			if focused {
				card.SetBorderColor(kit.ColorAccent)
				card.SetBorderAttributes(tcell.AttrBold)
			}
			listFlex.AddItem(card, cardHeight, 0, false)
		}
	}
	refreshCards = func() { refreshCardsForce(false) }

	// ruleProviderCardText 生成一张规则订阅卡片的正文。
	// 抽成函数是为了让渲染签名能直接复用这段文本。
	//
	// 名称/URL/策略组名都来自外部，含 `[HK]` 之类的方括号时必须转义，
	// 否则会被 tview 当成样式标签吞掉或把后续文字叠在一起。
	ruleProviderCardText = func(rp *core.RuleProviderSubscription) string {
		pg := rp.ProxyGroup
		if pg == "" {
			pg = "Auto"
		}
		statusText := "[green]" + kit.T("rules.provider.last_refresh_success") + "[-]"
		if rp.LastError != "" {
			statusText = "[red]" + kit.Tf("rules.provider.last_refresh_failed", map[string]any{"Error": core.RedactURLInText(rp.LastError)}) + "[-]"
		}
		return kit.Tf("rules.provider.details", map[string]any{
			"Name": kit.SanitizeDisplayText(rp.Name), "Behavior": rp.Behavior, "Format": rp.Format, "Interval": rp.Interval,
			"URL": core.RedactURL(rp.URL), "UpdatedAt": rp.UpdatedAt, "Policy": pg, "Status": statusText,
		})
	}

	importBtn.SetSelectedFunc(func() {
		url := strings.TrimSpace(urlInput.GetText())
		if url == "" {
			showError(kit.T("rules.provider.import_failed"), kit.T("rules.provider.url_required"))
			return
		}
		if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
			showError(kit.T("rules.provider.import_failed"), kit.T("rules.provider.url_invalid"))
			return
		}
		_, behavior := behaviorDropdown.GetCurrentOption()
		if behavior == "" {
			behavior = "classical"
		}
		_, proxyGroup := proxyGroupDropdown.GetCurrentOption()
		if proxyGroup == "" {
			proxyGroup = "Auto"
		}
		go func() {
			client, err := core.GetIPCClient()
			if err != nil {
				appDo(app, func() {
					showError(kit.T("rules.provider.import_failed"), err.Error())
				})
				return
			}
			req := core.RuleProviderImportRequest{
				URL:        url,
				Behavior:   behavior,
				ProxyGroup: proxyGroup,
			}
			if err := client.IPCImportRuleProvider(req); err != nil {
				appDo(app, func() {
					showError(kit.T("rules.provider.import_failed"), err.Error())
				})
				return
			}
			cfg2, _ := client.IPCGetConfig()
			appDo(app, func() {
				if cfg2 != nil {
					cfg = cfg2
					core.SyncConfigFromServer(cfg2)
					core.ResetMihomoAPI()
					editor.Reset(cfg2)
				}
				reloadRps()
				urlInput.SetText("")
				// 新导入的规则订阅在末尾：焦点与视口一起带过去。
				state.focusLast(ruleProviderKeys(ruleProviders), visibleRows)
				refreshCards()
				showSuccess(kit.T("rules.provider.import_success"), kit.Tf("rules.provider.imported", map[string]any{"Name": ruleProviders[len(ruleProviders)-1].Name}))
			})
		}()
	})

	page := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(toolbar, 3, 0, false).
		AddItem(nil, 1, 0, false).
		AddItem(scrollArea, 0, 1, false).
		AddItem(nil, 1, 0, false).
		AddItem(bottomBar, 1, 0, false)

	// 页面级键盘捕获：与代理页/订阅页同一套语义——
	// 方向键/翻页/Home/End 移动焦点并让视口跟随，Enter 刷新该规则订阅。
	page.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if app.GetFocus() != page {
			return event
		}
		keys := ruleProviderKeys(ruleProviders)
		switch event.Key() {
		case tcell.KeyTab:
			app.SetFocus(urlInput)
			return nil
		case tcell.KeyDown:
			if state.moveBy(1, visibleRows, keys) {
				refreshCards()
			}
			return nil
		case tcell.KeyUp:
			if state.moveBy(-1, visibleRows, keys) {
				refreshCards()
			}
			return nil
		case tcell.KeyPgDn:
			moved := false
			for i := 0; i < visibleRows; i++ {
				if !state.moveBy(1, visibleRows, keys) {
					break
				}
				moved = true
			}
			if moved {
				refreshCards()
			}
			return nil
		case tcell.KeyPgUp:
			moved := false
			for i := 0; i < visibleRows; i++ {
				if !state.moveBy(-1, visibleRows, keys) {
					break
				}
				moved = true
			}
			if moved {
				refreshCards()
			}
			return nil
		case tcell.KeyHome:
			if len(keys) > 0 {
				state.cursorKey, state.cursorIdx, state.scrollTop = keys[0], 0, 0
				refreshCards()
			}
			return nil
		case tcell.KeyEnd:
			if len(keys) > 0 {
				state.focusLast(keys, visibleRows)
				refreshCards()
			}
			return nil
		case tcell.KeyEnter:
			if idx := state.focusIndex(keys); idx >= 0 {
				refreshRp(idx)
			}
			return nil
		}
		return event
	})

	// 滚轮滚动：与键盘 ↓/↑ 走同一条路径。
	page.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		switch action {
		case tview.MouseScrollUp, tview.MouseScrollDown:
			delta := 1
			if action == tview.MouseScrollUp {
				delta = -1
			}
			if state.moveBy(delta, visibleRows, ruleProviderKeys(ruleProviders)) {
				refreshCards()
			}
			// 始终消费：否则事件会漏给内层控件造成二次滚动。
			return tview.MouseConsumed, nil
		}
		return action, event
	})

	lastHeight := 0
	page.SetDrawFunc(func(screen tcell.Screen, x, y, width, height int) (int, int, int, int) {
		// toolbar 3 行 + 上下各 1 行空隙 + bottomBar 1 行 = 6 行固定开销。
		available := max(height-6, cardHeight)
		rows := max(available/cardHeight, 1)
		if height != lastHeight || rows != visibleRows {
			lastHeight = height
			visibleRows = rows
			// 尺寸变化会改变渲染签名，必须强制重绘。
			refreshCardsForce(true)
		}
		return x, y, width, height
	})

	// 编辑器在页面结构建好之后创建：它回调 refreshCards 重绘，
	// 而 refreshCards 读 editor.Snapshot()，两者互相引用。
	editor = newOptimisticConfig(app, func(*core.Config) {
		reloadRps()
		refreshCardsForce(true)
	}, func(err error) {
		showError(kit.T("rules.save_failed"), err.Error())
	})

	refreshCardsForce(true)
	return page
}

// builtInRuleKeys 用规则 ID 作为帧内标识。
//
// ID 在内置规则里唯一且不随排序变化，因此「上移/下移」后焦点仍跟着
// 同一条规则走，而不是跟着下标走（下标会在交换后指向别的规则）。
func builtInRuleKeys(cfg *core.Config) []string {
	keys := make([]string, len(cfg.BuiltInRules))
	for i := range cfg.BuiltInRules {
		keys[i] = cfg.BuiltInRules[i].ID
	}
	return keys
}

// ruleProviderKey 返回规则订阅的稳定标识（名称在其内部唯一）。
func ruleProviderKey(rp *core.RuleProviderSubscription) string {
	return rp.Name
}

// ruleProviderKeys 提取整份列表的标识，供滚动状态使用。
func ruleProviderKeys(rps []core.RuleProviderSubscription) []string {
	keys := make([]string, len(rps))
	for i := range rps {
		keys[i] = ruleProviderKey(&rps[i])
	}
	return keys
}

// ruleProviderButtonColumnWidth 返回规则订阅卡片右侧按钮区的列宽。
// 按当前语言下最宽的按钮计算，避免切换语言后截断。
func ruleProviderButtonColumnWidth() int {
	width := 0
	for _, label := range []string{"↻", "✕", kit.T("rules.column.policy")} {
		width = max(width, widget.NewButton(label).MinWidth())
	}
	return width
}

type customRuleType struct {
	kind        string
	placeholder string
	noResolve   bool
}

var customRuleTypes = []customRuleType{
	{kind: "DOMAIN", placeholder: "example.com"},
	{kind: "DOMAIN-SUFFIX", placeholder: "example.com"},
	{kind: "DOMAIN-KEYWORD", placeholder: "example"},
	{kind: "DOMAIN-WILDCARD", placeholder: "*.example.com"},
	{kind: "DOMAIN-REGEX", placeholder: "^example\\.com$"},
	{kind: "GEOSITE", placeholder: "youtube"},
	{kind: "IP-CIDR", placeholder: "1.1.1.1/32", noResolve: true},
	{kind: "IP-CIDR6", placeholder: "2001:db8::/32", noResolve: true},
	{kind: "GEOIP", placeholder: "CN"},
	{kind: "SRC-IP-CIDR", placeholder: "192.168.1.0/24"},
	{kind: "DST-PORT", placeholder: "443"},
	{kind: "SRC-PORT", placeholder: "7890"},
	{kind: "NETWORK", placeholder: kit.T("rules.custom.placeholder.network")},
	{kind: "PROCESS-NAME", placeholder: "chrome.exe"},
	{kind: "RULE-SET", placeholder: kit.T("rules.custom.placeholder.rule_set")},
}

func customRuleTypeLabels() []string {
	labels := make([]string, len(customRuleTypes))
	for i, ruleType := range customRuleTypes {
		labels[i] = ruleType.kind
	}
	return labels
}

// composeCustomRule 将表单中的类型、内容和策略组合为 mihomo 规则。
// no-resolve 是策略之后的可选参数，只对支持它的类型生效。
func composeCustomRule(kind, content, policy string, noResolve bool) (string, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return "", fmt.Errorf("%s", kit.T("rules.custom.error.content_required"))
	}
	if strings.Contains(content, ",") {
		return "", fmt.Errorf("%s", kit.T("rules.custom.error.content_only"))
	}
	if strings.Contains(content, "\n") || strings.Contains(content, "\r") {
		return "", fmt.Errorf("%s", kit.T("rules.custom.error.no_newlines"))
	}
	supported := false
	for _, ruleType := range customRuleTypes {
		if ruleType.kind == kind {
			supported = true
			noResolve = noResolve && ruleType.noResolve
			break
		}
	}
	if !supported {
		return "", fmt.Errorf("%s", kit.Tf("rules.custom.error.unsupported_type", map[string]any{"Type": kind}))
	}
	rule := kind + "," + content + "," + policy
	if noResolve {
		rule += ",no-resolve"
	}
	return rule, nil
}

// newCustomRulesPage manages custom rules on either side of built-in rules.
func newCustomRulesPage(app *tview.Application, pages *tview.Pages) tview.Primitive {
	showError := func(title, message string) {
		widget.ShowNoticeWithLevel(widget.ToastLevelError, app, pages, title, message)
	}
	input := tview.NewInputField().SetPlaceholder(customRuleTypes[0].placeholder)
	input.SetBorder(true).SetTitle(kit.T("rules.custom.content"))
	ruleType := tview.NewDropDown().SetOptions(customRuleTypeLabels(), nil).SetCurrentOption(0)
	ruleType.SetBorder(true).SetTitle(kit.T("rules.column.type"))
	noResolve := tview.NewCheckbox().SetLabel("no-resolve")
	noResolve.SetBorder(true).SetTitle("DNS")
	noResolveRow := tview.NewFlex().AddItem(noResolve, 0, 0, false)
	form := tview.NewFlex()
	updateType := func(index int) {
		selected := customRuleTypes[index]
		input.SetPlaceholder(selected.placeholder)
		noResolve.SetChecked(false)
		width := 0
		if selected.noResolve {
			width = 16
		}
		form.ResizeItem(noResolveRow, width, 0)
		noResolveRow.ResizeItem(noResolve, width, 0)
	}
	ruleType.SetSelectedFunc(func(_ string, index int) { updateType(index) })
	policy := tview.NewDropDown().SetOptions(core.PolicyList, nil).SetCurrentOption(0)
	policy.SetBorder(true).SetTitle(kit.T("rules.column.policy"))
	position := tview.NewDropDown().SetOptions([]string{kit.T("rules.custom.position.before"), kit.T("rules.custom.position.after")}, nil).SetCurrentOption(0)
	position.SetBorder(true).SetTitle(kit.T("rules.custom.position"))
	add := widget.NewButton(kit.T("rules.custom.add"))
	list := tview.NewFlex().SetDirection(tview.FlexRow)

	// 提交器：先乐观更新本地并立刻重绘，写入由后台串行完成。
	//
	// 历史行为是「点一下 → 等一次完整 IPC（含 daemon 生成配置 + 热重载内核）
	// → 才刷新界面」，一次上移要卡好几秒，连着点几下更是每次都要等一轮。
	// 见 config_commit.go 的说明。
	var editor *optimisticConfig

	// 连续滚动 + 滚轮/方向键：规则多了以后 Flex 不会自己滚，新加的条目
	// 会落在可视区之外，表现为「点了添加但列表里没有」。
	state := &listViewState{}
	visibleRows := 1 // 由绘制函数按实际高度修正
	var rows []string
	var refresh func(force bool)
	scrollBar := widget.NewScrollBar(
		func() (total, top, height int) {
			return len(rows), state.scrollTop, visibleRows
		},
		func(top int) {
			state.scrollTo(top, visibleRows, rows)
			refresh(true)
		},
	)
	scrollArea := tview.NewFlex().
		AddItem(list, 0, 1, false).
		AddItem(scrollBar, 1, 0, false)

	// render 重建可视区内的行。
	//
	// rows 是「行标识」：标题行、规则行（按 group+正文唯一）、空提示。
	// 只构建可视窗口内的行，规则再多也不会一次性创建全部控件。
	render := func(cfg *core.Config) {
		rows = rows[:0]
		if len(cfg.PreCustomRules) == 0 && len(cfg.PostCustomRules) == 0 {
			rows = append(rows, "empty")
		} else {
			if len(cfg.PreCustomRules) > 0 {
				rows = append(rows, "title:pre")
				for _, r := range cfg.PreCustomRules {
					rows = append(rows, "rule:pre:"+r)
				}
			}
			if len(cfg.PostCustomRules) > 0 {
				rows = append(rows, "title:post")
				for _, r := range cfg.PostCustomRules {
					rows = append(rows, "rule:post:"+r)
				}
			}
		}
		state.normalize(rows)
		state.clampScroll(len(rows), visibleRows)

		list.Clear()
		if len(rows) == 0 {
			return
		}
		if rows[0] == "empty" {
			list.AddItem(tview.NewTextView().
				SetTextAlign(tview.AlignCenter).
				SetText("\n"+kit.T("rules.custom.empty")), 0, 1, false)
			return
		}
		start := state.scrollTop
		end := min(start+visibleRows, len(rows))
		for _, key := range rows[start:end] {
			if title, ok := strings.CutPrefix(key, "title:"); ok {
				label := kit.T("rules.custom.pre_rules")
				if title == "post" {
					label = kit.T("rules.custom.post_rules")
				}
				list.AddItem(tview.NewTextView().SetText("[::b] "+label).SetDynamicColors(true), 1, 0, false)
				continue
			}
			post := strings.HasPrefix(key, "rule:post:")
			rule := strings.TrimPrefix(strings.TrimPrefix(key, "rule:pre:"), "rule:post:")
			// 正文里可能有方括号或中文标点，必须归一化后再交给 tview。
			info := tview.NewTextView().SetText("   " + kit.CleanDisplayText(rule))
			up := widget.NewButton("↑")
			down := widget.NewButton("↓")
			del := widget.NewButton("✕")
			up.SetSelectedFunc(func() { moveRule(editor, post, rule, -1) })
			down.SetSelectedFunc(func() { moveRule(editor, post, rule, 1) })
			del.SetSelectedFunc(func() {
				widget.ShowConfirmModal(app, pages, kit.T("rules.custom.confirm_delete"), kit.CleanDisplayText(rule), func() {
					removeRule(editor, post, rule)
				})
			})
			list.AddItem(tview.NewFlex().
				AddItem(info, 0, 1, false).
				AddItem(up, up.MinWidth(), 0, false).
				AddItem(down, down.MinWidth(), 0, false).
				AddItem(del, del.MinWidth(), 0, false), 1, 0, false)
		}
	}
	refresh = func(force bool) {
		if !force {
			// 乐观更新本身就是全量重绘，这里无需脏检查；保留 force 参数
			// 只是为了与滚动条回调的签名对齐。
			_ = force
		}
		render(editor.Snapshot())
	}
	editor = newOptimisticConfig(app, render, func(err error) {
		showError(kit.T("rules.save_failed"), err.Error())
	})

	add.SetSelectedFunc(func() {
		_, kind := ruleType.GetCurrentOption()
		_, pg := policy.GetCurrentOption()
		rule, err := composeCustomRule(kind, input.GetText(), pg, noResolve.IsChecked())
		if err != nil {
			showError(kit.T("rules.custom.add_failed"), err.Error())
			return
		}
		pos, _ := position.GetCurrentOption()
		editor.Apply(func(c *core.Config) {
			if pos == 1 {
				c.PostCustomRules = append(c.PostCustomRules, rule)
			} else {
				c.PreCustomRules = append(c.PreCustomRules, rule)
			}
		})
		input.SetText("")
		// 新规则可能落在可视区之外（列表已滚动或有前置标题），
		// 不把视口带过去就会表现为「点了添加但列表里没有」。
		state.focusLast(rows, visibleRows)
		render(editor.Snapshot())
	})
	form.AddItem(ruleType, 21, 0, true).
		AddItem(input, 0, 1, false).
		AddItem(policy, 14, 0, false).
		AddItem(position, 12, 0, false).
		AddItem(noResolveRow, 0, 0, false).
		AddItem(add, 8, 0, false)
	updateType(0)

	page := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(form, 3, 0, false).
		AddItem(scrollArea, 0, 1, false)

	// 滚轮/方向键滚列表；规则行不是可聚焦控件，这里只滚动视口。
	page.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		switch action {
		case tview.MouseScrollUp, tview.MouseScrollDown:
			delta := 1
			if action == tview.MouseScrollUp {
				delta = -1
			}
			if state.moveBy(delta, visibleRows, rows) {
				render(editor.Snapshot())
			}
			// 始终消费：避免事件漏给内层控件造成双重滚动。
			return tview.MouseConsumed, nil
		}
		return action, event
	})

	// 可视行数按实际高度修正：form 3 行 + 空隙 1 行。
	lastHeight := 0
	page.SetDrawFunc(func(screen tcell.Screen, x, y, width, height int) (int, int, int, int) {
		rows_ := max(height-4, 1)
		if height != lastHeight || rows_ != visibleRows {
			lastHeight = height
			visibleRows = rows_
			render(editor.Snapshot())
		}
		return x, y, width, height
	})

	render(core.GlobalConfig())
	return page
}

// newBuiltInRulesPage exposes enabled state, priority and editable built-in settings.
// Flex itself is not scrollable, so cards are explicitly paginated to keep every rule reachable.
func newBuiltInRulesPage(app *tview.Application, pages *tview.Pages) tview.Primitive {
	showError := func(title, message string) {
		widget.ShowNoticeWithLevel(widget.ToastLevelError, app, pages, title, message)
	}
	// 视图状态：连续滚动 + 按标识记录的焦点（与订阅页同一套模型）。
	state := &listViewState{}
	visibleRows := 3 // 可视区能放下的卡片行数，由绘制函数按终端高度修正
	cardHeight := 4  // 每张卡片占 4 行（2 行内容 + 边框）
	lastHeight := 0

	list := tview.NewFlex().SetDirection(tview.FlexRow)
	restoreAll := widget.NewButton(kit.T("rules.builtin.restore_all"))

	statusBar := tview.NewTextView().
		SetDynamicColors(true).
		SetText("")

	refresh := func() {}
	var refreshForce func(force bool)
	var builtInKeys func(cfg *core.Config) []string

	// 编辑器与 currentCfg 都先声明，滚动条回调（先于 refresh 定义）要用到。
	//
	// 提交器：内置规则的启用/排序/恢复同样是"改配置"，此前每点一次都要等
	// 一次完整 IPC（生成配置 + 热重载）才刷新界面，表现为上移/下移要等
	// 好几秒。改为乐观更新 + 后台串行提交（见 config_commit.go）。
	var editor *optimisticConfig
	// currentCfg 返回本页应显示的配置：编辑器副本优先（乐观更新已经落在
	// 它上面，而 core.GlobalConfig() 要等后台提交成功后才跟上）。
	currentCfg := func() *core.Config {
		if editor != nil {
			return editor.Snapshot()
		}
		return core.GlobalConfig()
	}
	// 滚动条独立占一列，卡片宽度计算不必为它让位。
	scrollBar := widget.NewScrollBar(
		func() (total, top, height int) {
			return len(currentCfg().BuiltInRules), state.scrollTop, visibleRows
		},
		func(top int) {
			state.scrollTo(top, visibleRows, builtInKeys(currentCfg()))
			refresh()
		},
	)
	scrollArea := tview.NewFlex().
		AddItem(list, 0, 1, false).
		AddItem(scrollBar, 1, 0, false)

	builtInKeys = builtInRuleKeys

	// builtInCardText 生成一张内置规则卡片的正文。
	// 抽成函数是为了让渲染签名能直接复用它（正文没变就不重绘）。
	builtInCardText := func(e core.BuiltInRule) string {
		stateText := kit.T("rules.builtin.enabled")
		if !e.Enabled {
			stateText = kit.T("rules.builtin.disabled")
		}
		summary := e.Rule
		if e.Kind == core.BuiltInRuleProvider {
			summary = fmt.Sprintf("%s → %s", e.URL, e.ProxyGroup)
		}
		if e.Kind == core.BuiltInRuleMatch {
			summary = "MATCH," + e.ProxyGroup
		}
		// 名称/URL/策略组名都来自用户输入，可能含 `[HK]` 之类的方括号：
		// 不转义会被 tview 当作样式标签，导致文字被吞或后续内容叠在一起。
		return fmt.Sprintf(
			"[%s] %s · %s\n%s",
			stateText,
			kit.SanitizeDisplayText(e.Name),
			kit.SanitizeDisplayText(string(e.Kind)),
			kit.SanitizeDisplayText(summary),
		)
	}

	// refreshForce 重绘内置规则列表。
	//
	// 连续滚动：只构建可视区内的卡片；force=false 时先比较渲染签名，
	// 内容与滚动位置完全一致则直接返回。
	refreshForce = func(force bool) {
		cfg := currentCfg()
		keys := builtInKeys(cfg)
		state.normalize(keys)
		state.clampScroll(len(cfg.BuiltInRules), visibleRows)

		start := state.scrollTop
		end := min(start+visibleRows, len(cfg.BuiltInRules))

		texts := make([]string, 0, end-start)
		for i := start; i < end; i++ {
			texts = append(texts, builtInCardText(cfg.BuiltInRules[i]))
		}
		sig := listSignature(texts, state.scrollTop, visibleRows, state.cursorKey)
		if !force && sig == state.lastSig {
			return
		}
		state.lastSig = sig

		list.Clear()

		if len(cfg.BuiltInRules) == 0 {
			list.AddItem(tview.NewTextView().SetText(kit.T("rules.builtin.empty")), 0, 1, false)
			statusBar.SetText(fmt.Sprintf(kit.T("rules.scroll_status"), 0, 0, 0))
			return
		}

		statusBar.SetText(fmt.Sprintf(kit.T("rules.scroll_status"), start+1, end, len(cfg.BuiltInRules)))

		for i := start; i < end; i++ {
			e := cfg.BuiltInRules[i]
			focused := state.cursorKey == e.ID

			text := tview.NewTextView().SetDynamicColors(true).SetText(texts[i-start])
			toggle, edit, reset := widget.NewButton(kit.T("rules.builtin.toggle")), widget.NewButton(kit.T("rules.builtin.edit")), widget.NewButton(kit.T("rules.builtin.restore"))
			up, down := widget.NewButton("↑"), widget.NewButton("↓")
			if e.Kind == core.BuiltInRuleMatch {
				toggle.SetDisabled(true)
				up.SetDisabled(true)
				down.SetDisabled(true)
			}
			// 所有改动按 ID 定位，不按下标：列表每次重绘都会重建控件，
			// 而连点可能发生在重绘之前，闭包里的下标那时已经指向别的规则。
			toggle.SetSelectedFunc(func() {
				updateBuiltInRule(editor, e.ID, func(rule *core.BuiltInRule) { rule.Enabled = !rule.Enabled })
			})
			reset.SetSelectedFunc(func() {
				updateBuiltInRule(editor, e.ID, func(rule *core.BuiltInRule) {
					for _, v := range core.DefaultBuiltInRules() {
						if v.ID == e.ID {
							*rule = v
							break
						}
					}
				})
			})
			up.SetSelectedFunc(func() { moveBuiltInRule(editor, e.ID, -1) })
			down.SetSelectedFunc(func() { moveBuiltInRule(editor, e.ID, 1) })
			edit.SetSelectedFunc(func() {
				showBuiltInRuleEditor(app, pages, e, func(updated core.BuiltInRule) {
					updateBuiltInRule(editor, e.ID, func(rule *core.BuiltInRule) { *rule = updated })
				})
			})
			// 按钮按自身最小宽度排列；外层按总和留列。
			buttons := tview.NewFlex().
				AddItem(toggle, toggle.MinWidth(), 0, false).
				AddItem(edit, edit.MinWidth(), 0, false).
				AddItem(up, up.MinWidth(), 0, false).
				AddItem(down, down.MinWidth(), 0, false).
				AddItem(reset, reset.MinWidth(), 0, false)
			buttonsWidth := toggle.MinWidth() + edit.MinWidth() + up.MinWidth() + down.MinWidth() + reset.MinWidth()
			card := tview.NewFlex().AddItem(text, 0, 1, false).AddItem(buttons, buttonsWidth, 0, false)
			card.SetBorder(true)
			// 高亮：焦点用强调色粗边框，只表达「当前落点」。
			if focused {
				card.SetBorderColor(kit.ColorAccent)
				card.SetBorderAttributes(tcell.AttrBold)
			}
			list.AddItem(card, cardHeight, 0, false)
		}
	}
	refresh = func() { refreshForce(false) }

	// 编辑器在 refresh 定义之后创建：它回调 refresh 重绘，而 refresh 自身
	// 读 editor.Snapshot()，两者互相引用，必须先建好 refresh。
	editor = newOptimisticConfig(app, func(cfg *core.Config) {
		refreshForce(true)
	}, func(err error) {
		showError(kit.T("rules.save_failed"), err.Error())
	})

	restoreAll.SetSelectedFunc(func() {
		widget.ShowConfirmModal(app, pages, kit.T("rules.builtin.restore_all"), kit.T("rules.builtin.restore_confirm"), func() {
			editor.Apply(func(c *core.Config) {
				c.BuiltInRules = core.DefaultBuiltInRules()
				c.BuiltInRulesInitialized = true
			})
			state.scrollTop = 0
			state.cursorKey = ""
		})
	})

	toolbar := tview.NewFlex().
		AddItem(restoreAll, restoreAll.MinWidth(), 0, true).
		AddItem(nil, 0, 1, false)

	page := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(toolbar, 1, 0, true).
		AddItem(nil, 1, 0, false).
		AddItem(scrollArea, 0, 1, false).
		AddItem(nil, 1, 0, false).
		AddItem(statusBar, 1, 0, false)

	// 键盘/滚轮：方向键/翻页/Home/End 移动焦点并让视口跟随，Enter 切换启用状态。
	page.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if app.GetFocus() != page {
			return event
		}
		cfg := currentCfg()
		keys := builtInKeys(cfg)
		switch event.Key() {
		case tcell.KeyDown:
			if state.moveBy(1, visibleRows, keys) {
				refresh()
			}
			return nil
		case tcell.KeyUp:
			if state.moveBy(-1, visibleRows, keys) {
				refresh()
			}
			return nil
		case tcell.KeyPgDn:
			moved := false
			for i := 0; i < visibleRows; i++ {
				if !state.moveBy(1, visibleRows, keys) {
					break
				}
				moved = true
			}
			if moved {
				refresh()
			}
			return nil
		case tcell.KeyPgUp:
			moved := false
			for i := 0; i < visibleRows; i++ {
				if !state.moveBy(-1, visibleRows, keys) {
					break
				}
				moved = true
			}
			if moved {
				refresh()
			}
			return nil
		case tcell.KeyHome:
			if len(keys) > 0 {
				state.cursorKey, state.cursorIdx, state.scrollTop = keys[0], 0, 0
				refresh()
			}
			return nil
		case tcell.KeyEnd:
			if len(keys) > 0 {
				state.focusLast(keys, visibleRows)
				refresh()
			}
			return nil
		case tcell.KeyEnter:
			if idx := state.focusIndex(keys); idx >= 0 && cfg.BuiltInRules[idx].Kind != core.BuiltInRuleMatch {
				id := cfg.BuiltInRules[idx].ID
				updateBuiltInRule(editor, id, func(rule *core.BuiltInRule) { rule.Enabled = !rule.Enabled })
			}
			return nil
		}
		return event
	})

	page.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		switch action {
		case tview.MouseScrollUp, tview.MouseScrollDown:
			delta := 1
			if action == tview.MouseScrollUp {
				delta = -1
			}
			if state.moveBy(delta, visibleRows, builtInKeys(currentCfg())) {
				refresh()
			}
			return tview.MouseConsumed, nil
		}
		return action, event
	})

	page.SetDrawFunc(func(screen tcell.Screen, x, y, width, height int) (int, int, int, int) {
		// toolbar 1 行 + 上下各 1 行空隙 + statusBar 1 行 = 4 行固定开销。
		available := max(height-4, cardHeight)
		rows := max(available/cardHeight, 1)
		if height != lastHeight || rows != visibleRows {
			lastHeight = height
			visibleRows = rows
			// 尺寸变化会改变渲染签名，必须强制重绘。
			refreshForce(true)
		}
		return x, y, width, height
	})

	refreshForce(true)
	return page
}

func showBuiltInRuleEditor(app *tview.Application, pages *tview.Pages, entry core.BuiltInRule, done func(core.BuiltInRule)) {
	showError := func(title, message string) {
		widget.ShowNoticeWithLevel(widget.ToastLevelError, app, pages, title, message)
	}
	widget.ShowOverlay(app, pages, "builtin_editor", kit.T("rules.builtin.editor_title"), func(close func()) (tview.Primitive, tview.Primitive) {
		form := widget.NewForm()
		content := tview.NewInputField().SetLabel(kit.T("rules.builtin.rule") + " ").SetText(entry.Rule)
		url := tview.NewInputField().SetLabel("URL ").SetText(entry.URL)
		behavior := tview.NewInputField().SetLabel(kit.T("rules.builtin.behavior") + " ").SetText(entry.Behavior)
		format := tview.NewInputField().SetLabel(kit.T("rules.builtin.format") + " ").SetText(entry.Format)
		interval := tview.NewInputField().SetLabel(kit.T("rules.builtin.interval") + " ").SetText(fmt.Sprintf("%d", entry.Interval))
		group := tview.NewInputField().SetLabel(kit.T("rules.column.policy") + " ").SetText(entry.ProxyGroup)
		if entry.Kind == core.BuiltInRuleLiteral {
			form.AddFormItem(content)
		} else if entry.Kind == core.BuiltInRuleProvider {
			form.AddFormItem(url).AddFormItem(behavior).AddFormItem(format).AddFormItem(interval)
		}
		form.AddFormItem(group)
		form.AddButton(kit.T("common.save"), func() {
			entry.Rule, entry.URL, entry.Behavior, entry.Format, entry.ProxyGroup = content.GetText(), url.GetText(), behavior.GetText(), format.GetText(), group.GetText()
			if _, err := fmt.Sscanf(interval.GetText(), "%d", &entry.Interval); entry.Kind == core.BuiltInRuleProvider && err != nil {
				showError(kit.T("rules.builtin.invalid_input"), kit.T("rules.builtin.interval_positive"))
				return
			}
			close()
			done(entry)
		}).AddButton(kit.T("common.cancel"), close)
		return form, form
	})
}
