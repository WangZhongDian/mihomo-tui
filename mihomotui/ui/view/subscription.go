package view

import (
	"fmt"
	"os"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
	"mihomotui/mihomotui/ui/widget"
)

// Subscription 订阅数据模型
type Subscription struct {
	ID                 string
	Name               string
	URL                string
	UpdatedAt          string
	LastSuccessAt      string
	LastFailureAt      string
	LastError          string
	UsedGB             float64
	TotalGB            float64
	UploadBytes        int64
	DownloadBytes      int64
	TotalBytes         int64
	RemainingBytes     int64
	ExpireAt           string
	MetadataAvailable  bool
	MetadataStatus     string
	FailureCount       int
	CacheFile          string
	CacheAvailable     bool
	Disabled           bool
	SourceType         core.SubscriptionSource
	UseLocalProxy      bool
	UserAgent          string
	FetchProxyStrategy core.SubscriptionFetchProxyStrategy
}

// subscriptionButtonColumnWidth 返回订阅卡片右侧按钮区的列宽。
//
// 三个按钮（编辑/刷新/删除）纵向堆叠，每行一个胶囊。列宽必须按当前语言
// 下最宽的按钮算：中文「✎ 编辑」比英文「✎ Edit」窄，写死数字在切换语言
// 或改文案时就会出现截断。
func subscriptionButtonColumnWidth() int {
	labels := []string{
		kit.T("subscription.edit_button"),
		kit.T("subscription.refresh_button"),
		kit.T("subscription.delete_button"),
	}
	width := 0
	for _, label := range labels {
		button := widget.NewButton(label)
		width = max(width, button.MinWidth())
	}
	return width
}

// NewSubscriptionPage 创建订阅页面
func NewSubscriptionPage(app *tview.Application) tview.Primitive {
	cfg := core.GlobalConfig()

	// 从 globalConfig 加载订阅数据
	subscriptions := []Subscription{}
	reloadSubs := func() {
		subscriptions = make([]Subscription, 0, len(cfg.Subscriptions))
		for _, meta := range cfg.Subscriptions {
			subscriptions = append(subscriptions, Subscription{
				ID:            meta.ID,
				Name:          meta.Name,
				URL:           meta.URL,
				UpdatedAt:     meta.UpdatedAt,
				LastSuccessAt: meta.LastSuccessAt,
				LastFailureAt: meta.LastFailureAt,
				LastError:     meta.LastError,
				UsedGB:        meta.UsedGB,
				TotalGB:       meta.TotalGB,
				UploadBytes:   meta.UploadBytes, DownloadBytes: meta.DownloadBytes, TotalBytes: meta.TotalBytes,
				ExpireAt: meta.ExpireAt, MetadataAvailable: meta.MetadataAvailable, MetadataStatus: meta.MetadataStatus,
				FailureCount: meta.FailureCount,
				CacheFile:    meta.CacheFile,
				// 缓存是否可用与首页、订阅池页共用同一判定，避免同一条订阅
				// 在不同页面显示不同结论。
				CacheAvailable: core.SubscriptionCacheAvailable(meta),
				Disabled:       meta.Disabled,
				SourceType:     meta.SourceType,
				UseLocalProxy:  meta.UseLocalProxy, UserAgent: meta.UserAgent, FetchProxyStrategy: meta.FetchProxyStrategy,
			})
		}
	}
	reloadSubs()

	// Pages 容器，用于支持弹窗覆盖
	pages := tview.NewPages()
	pages.Focus(func(p tview.Primitive) { app.SetFocus(p) })

	// 结果提示：短文案走右下角提示条（不打断操作），长文案仍是弹窗。
	//
	// 订阅操作的结果（刷新成功/失败、导入成功）此前一律弹窗，用户每刷一次
	// 都要按一次确认，连续操作时非常烦人。需要用户选择的场景（删除确认）
	// 仍用 ShowConfirmModal，不走这里。
	showNotice := func(level widget.ToastLevel, title, message string) {
		widget.ShowNoticeWithLevel(level, app, pages, title, message)
	}
	// showError 用于失败提示：错误链可能很长，由 ShowNoticeWithLevel 决定
	// 是提示条还是弹窗。
	showError := func(title, message string) {
		showNotice(widget.ToastLevelError, title, message)
	}
	showSuccess := func(title, message string) {
		showNotice(widget.ToastLevelSuccess, title, message)
	}

	// 视图状态：连续滚动 + 按标识记录的焦点（见 subscription_state.go）。
	state := &listViewState{}
	visibleRows := 3 // 可视区能放下的卡片行数，由绘制函数按终端高度修正
	cardHeight := 8  // 每张卡片占用的行数（3 行内容 + 3 个按钮 + 间隔 + 边框）

	// 输入框
	inputField := tview.NewInputField().
		SetPlaceholder(kit.T("subscription.url_placeholder")).
		SetFieldBackgroundColor(tview.Styles.PrimitiveBackgroundColor)
	inputField.SetBorder(true)

	// 导入按钮
	importBtn := widget.NewButton(kit.T("subscription.import_button"))

	// 文件/粘贴导入按钮
	contentBtn := widget.NewButton(kit.T("subscription.content_button"))

	// 新建按钮
	newBtn := widget.NewButton(kit.T("subscription.new_button"))

	// 顶部工具栏：按钮之间用 2 格空隙隔开，避免挤在一起。
	toolbar := tview.NewFlex().
		AddItem(inputField, 0, 1, false).
		AddItem(nil, 2, 0, false).
		AddItem(importBtn, importBtn.MinWidth(), 0, false).
		AddItem(nil, 2, 0, false).
		AddItem(contentBtn, contentBtn.MinWidth(), 0, false).
		AddItem(nil, 2, 0, false).
		AddItem(newBtn, newBtn.MinWidth(), 0, false)

	// 订阅卡片列表容器 + 右侧滚动条（与代理页同一套模型）。
	listFlex := tview.NewFlex().SetDirection(tview.FlexRow)

	// 先声明闭包变量，避免循环引用（滚动条回调会用到 refreshCards）。
	refreshSub := func(idx int) {}
	deleteSub := func(idx int) {}
	editSub := func(idx int) {}
	refreshCards := func() {}
	var refreshCardsForce func(force bool)
	var subscriptionCardText func(sub *Subscription, cfg *core.Config) string

	// 滚动条独立占一列，卡片宽度计算不必为它让位。
	scrollBar := widget.NewScrollBar(
		func() (total, top, height int) {
			return len(subscriptions), state.scrollTop, visibleRows
		},
		func(top int) {
			state.scrollTo(top, visibleRows, subKeys(subscriptions))
			refreshCards()
		},
	)
	scrollArea := tview.NewFlex().
		AddItem(listFlex, 0, 1, false).
		AddItem(scrollBar, 1, 0, false)

	// 底部状态栏：显示可视范围与总数（不是页码——列表是连续滚动的）。
	statusBar := tview.NewTextView().
		SetDynamicColors(true).
		SetText("")

	// 操作进行中的转圈指示器 + 说明文字。
	//
	// 刷新订阅、导入订阅都是网络往返（几秒不等），此前点下去界面毫无反应，
	// 用户会怀疑没点上而反复点击。这里统一在状态栏右侧给出"正在做什么"。
	busy := newBusyIndicator(app)

	bottomBar := busy.Attach(tview.NewFlex().
		AddItem(statusBar, 0, 1, false))

	// 刷新指定订阅：由 daemon 实际请求远端订阅、更新元数据，并在激活时应用新配置。
	refreshSub = func(idx int) {
		if idx < 0 || idx >= len(subscriptions) {
			return
		}
		sub := subscriptions[idx]
		name := sub.Name
		identifier := sub.ID
		if identifier == "" {
			identifier = name // 兼容未迁移稳定 ID 的历史配置。
		}
		busy.Begin(kit.Tf("subscription.busy_refreshing", map[string]any{"Name": name}))
		go func() {
			defer busy.End()
			client, err := core.GetIPCClient()
			if err != nil {
				appDo(app, func() { showError(kit.T("subscription.refresh_failed"), err.Error()) })
				return
			}
			if err := client.IPCRefreshSubscription(identifier); err != nil {
				appDo(app, func() { showError(kit.T("subscription.refresh_failed"), err.Error()) })
				return
			}
			cfg2, err := client.IPCGetConfig()
			appDo(app, func() {
				if err != nil {
					showError(kit.T("subscription.refresh_sync_failed"), err.Error())
					return
				}
				cfg = cfg2
				core.SyncConfigFromServer(cfg2)
				core.ResetMihomoAPI()
				reloadSubs()
				refreshCards()
				showSuccess(kit.T("subscription.refresh_success"), kit.Tf("subscription.refreshed_name", map[string]any{"Name": name}))
			})
		}()
	}

	// 删除指定订阅（通过 IPC）
	deleteSub = func(idx int) {
		if idx < 0 || idx >= len(subscriptions) {
			return
		}
		sub := subscriptions[idx]
		name := sub.Name
		identifier := sub.ID
		if identifier == "" {
			identifier = name // 兼容未迁移稳定 ID 的历史配置。
		}
		busy.Begin(kit.Tf("subscription.busy_deleting", map[string]any{"Name": name}))
		go func() {
			defer busy.End()
			client, err := core.GetIPCClient()
			if err != nil {
				appDo(app, func() {
					showError(kit.T("subscription.delete_failed"), err.Error())
				})
				return
			}
			if err := client.IPCDeleteSubscription(identifier); err != nil {
				appDo(app, func() {
					showError(kit.T("subscription.delete_failed"), err.Error())
				})
				return
			}
			cfg2, _ := client.IPCGetConfig()
			appDo(app, func() {
				if cfg2 != nil {
					cfg = cfg2
					core.SyncConfigFromServer(cfg2)
					core.ResetMihomoAPI()
				}
				reloadSubs()
				state.normalize(subKeys(subscriptions))
				refreshCards()
				// 删除是不可逆操作：必须明确告知结果，否则卡片消失后
				// 用户无法分辨"已删除"与"界面崩了/刷新失败"。
				showSuccess(kit.T("subscription.delete_success"), name)
			})
		}()
	}

	// editSub 修改订阅显示名称；远程订阅还可修改 URL 与本地代理拉取开关。
	editSub = func(idx int) {
		if idx < 0 || idx >= len(subscriptions) {
			return
		}
		sub := subscriptions[idx]
		var nameField *tview.InputField
		widget.ShowOverlay(app, pages, "subscription-editor", kit.T("subscription.editor_title"), func(close func()) (tview.Primitive, tview.Primitive) {
			form := widget.NewForm().SetButtonsAlign(tview.AlignRight)
			nameField = tview.NewInputField().SetLabel(kit.T("subscription.name_label")).SetText(sub.Name)
			urlField := tview.NewInputField().SetLabel(kit.T("subscription.url_label")).SetText(sub.URL)
			strategyLabels := []string{kit.T("subscription.fetch_direct"), kit.T("subscription.fetch_local_mihomo"), kit.T("subscription.fetch_system")}
			strategyValues := []core.SubscriptionFetchProxyStrategy{core.SubscriptionFetchDirect, core.SubscriptionFetchLocalMihomo, core.SubscriptionFetchSystem}
			selectedStrategy := 0
			for i, value := range strategyValues {
				if sub.FetchProxyStrategy == value || (sub.FetchProxyStrategy == "" && sub.UseLocalProxy && value == core.SubscriptionFetchLocalMihomo) {
					selectedStrategy = i
				}
			}
			strategyField := tview.NewDropDown().SetLabel(kit.T("subscription.fetch_network_label")).SetOptions(strategyLabels, nil).SetCurrentOption(selectedStrategy)
			userAgentField := tview.NewInputField().SetLabel(kit.T("subscription.user_agent_label")).SetText(sub.UserAgent)
			// 对文件/粘贴导入，正文不可从 IPC 读回；只允许改名称，避免误以为能编辑缓存正文。
			isRemote := sub.SourceType == "" || sub.SourceType == core.SubscriptionSourceURL
			if !isRemote {
				urlField.SetDisabled(true)
				strategyField.SetDisabled(true)
				userAgentField.SetDisabled(true)
			}
			form.AddFormItem(nameField).AddFormItem(urlField).AddFormItem(strategyField).AddFormItem(userAgentField)
			save := widget.NewButton(kit.T("subscription.save_button"))
			cancel := widget.NewButton(kit.T("subscription.cancel_button")).SetSelectedFunc(close)
			save.SetSelectedFunc(func() {
				name, rawURL := strings.TrimSpace(nameField.GetText()), strings.TrimSpace(urlField.GetText())
				if name == "" {
					showError(kit.T("subscription.save_failed"), kit.T("subscription.name_required"))
					return
				}
				if isRemote && (!strings.HasPrefix(rawURL, "http://") && !strings.HasPrefix(rawURL, "https://")) {
					showError(kit.T("subscription.save_failed"), kit.T("subscription.remote_url_invalid"))
					return
				}
				strategyIndex, _ := strategyField.GetCurrentOption()
				strategy := strategyValues[strategyIndex]
				go func() {
					client, err := core.GetIPCClient()
					if err == nil {
						err = client.IPCUpdateSubscription(sub.ID, core.SubscriptionUpdateRequest{Name: name, URL: rawURL, UseLocalProxy: strategy == core.SubscriptionFetchLocalMihomo, FetchProxyStrategy: strategy, UserAgent: strings.TrimSpace(userAgentField.GetText())})
					}
					if err != nil {
						appDo(app, func() { showError(kit.T("subscription.save_failed"), err.Error()); app.SetFocus(nameField) })
						return
					}
					fresh, err := client.IPCGetConfig()
					appDo(app, func() {
						if err != nil {
							showError(kit.T("subscription.save_sync_failed"), err.Error())
							return
						}
						cfg = fresh
						core.SyncConfigFromServer(fresh)
						core.ResetMihomoAPI()
						reloadSubs()
						refreshCards()
						close()
						showSuccess(kit.T("subscription.save_success"), kit.T("subscription.save_success_message"))
					})
				}()
			})
			actions := tview.NewFlex().AddItem(nil, 0, 1, false).AddItem(save, 12, 0, true).AddItem(cancel, 12, 0, false)
			body := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(form, 6, 0, true).AddItem(tview.NewTextView().SetText(func() string {
				if isRemote {
					return kit.T("subscription.editor_remote_hint")
				}
				return kit.T("subscription.editor_local_hint")
			}()), 2, 0, false).AddItem(actions, 1, 0, false)
			return body, nameField
		})
	}

	// 刷新卡片列表
	//
	// 连续滚动：只构建可视范围内的卡片，订阅再多也不会一次性创建全部控件。
	// force=false 时先比较渲染签名，内容与滚动位置完全一致则直接返回，
	// 既避免闪烁，也保证「数据没变就不打扰用户」。
	refreshCardsForce = func(force bool) {
		state.normalize(subKeys(subscriptions))
		state.clampScroll(len(subscriptions), visibleRows)

		start := state.scrollTop
		end := min(start+visibleRows, len(subscriptions))

		// 先算好本屏每张卡片的正文，签名即由这些正文与滚动位置构成。
		texts := make([]string, 0, end-start)
		for i := start; i < end; i++ {
			texts = append(texts, subscriptionCardText(&subscriptions[i], cfg))
		}
		sig := listSignature(texts, state.scrollTop, visibleRows, state.cursorKey)
		if !force && sig == state.lastSig {
			return
		}
		state.lastSig = sig

		listFlex.Clear()

		if len(subscriptions) == 0 {
			empty := tview.NewTextView().
				SetTextAlign(tview.AlignCenter).
				SetText(kit.T("subscription.empty"))
			listFlex.AddItem(empty, 0, 1, false)
			statusBar.SetText(fmt.Sprintf(kit.T("subscription.scroll_status"), 0, 0, 0))
			return
		}

		statusBar.SetText(fmt.Sprintf(kit.T("subscription.scroll_status"), start+1, end, len(subscriptions)))

		for i := start; i < end; i++ {
			idx := i
			sub := &subscriptions[idx]
			ident := subIdent(sub)
			focused := ident == state.cursorKey

			info := tview.NewTextView().SetText(texts[i-start]).SetDynamicColors(true)

			// 编辑按钮
			editBtn := widget.NewButton(kit.T("subscription.edit_button"))
			editBtn.SetSelectedFunc(func() { editSub(idx) })

			// 刷新按钮
			refreshBtn := widget.NewButton(kit.T("subscription.refresh_button"))
			refreshBtn.SetSelectedFunc(func() {
				refreshSub(idx)
			})

			// 删除按钮
			deleteBtn := widget.NewButton(kit.T("subscription.delete_button"))
			deleteBtn.SetSelectedFunc(func() {
				// 删除会连同缓存正文一起丢失，且没有撤销入口：必须确认。
				// 这类"需要用户决策"的场景不能换成提示条。
				widget.ShowConfirmModal(app, pages, kit.T("subscription.confirm_delete"), kit.SanitizeDisplayText(sub.Name), func() {
					deleteSub(idx)
				})
			})

			// 按钮区：编辑 + 刷新 + 删除（按钮之间留 1 行空隙）
			btnFlex := tview.NewFlex().SetDirection(tview.FlexRow).
				AddItem(editBtn, 1, 0, true).
				AddItem(nil, 1, 0, false).
				AddItem(refreshBtn, 1, 0, true).
				AddItem(nil, 1, 0, false).
				AddItem(deleteBtn, 1, 0, true)

			// 卡片布局：左侧信息 + 右侧按钮区
			card := tview.NewFlex().
				AddItem(info, 0, 1, false).
				AddItem(btnFlex, subscriptionButtonColumnWidth(), 0, true)
			card.SetBorder(true)

			// 高亮：焦点用强调色粗边框，与代理页一致地只表达「当前落点」。
			if focused {
				card.SetBorderColor(kit.ColorAccent)
				card.SetBorderAttributes(tcell.AttrBold)
			}

			listFlex.AddItem(card, cardHeight, 0, false)
		}
	}
	refreshCards = func() { refreshCardsForce(false) }

	// subscriptionCardText 生成一张订阅卡片的正文（3 行）。
	//
	// 抽成函数是为了让渲染签名能直接复用这段文本：只要正文没变就不重绘。
	// 所有外部文本（订阅名、URL、订阅池名）都必须过 SanitizeDisplayText，
	// 否则含 `[...]` 的名称会被 tview 当成样式标签吞掉。
	subscriptionCardText = func(sub *Subscription, cfg *core.Config) string {
		// 计算进度条
		percent := 0.0
		percentText := "—"
		if sub.TotalGB > 0 {
			percent = sub.UsedGB / sub.TotalGB * 100
			percentText = fmt.Sprintf("%.0f%%", percent)
		}
		progressWidth := 20
		filled := min(int(percent/100*float64(progressWidth)), progressWidth)
		bar := strings.Repeat("━", filled) + strings.Repeat("─", progressWidth-filled)

		// 信息文本（3行）
		statusText := kit.T("subscription.cache_active")
		switch {
		case sub.CacheFile == "":
			statusText = kit.T("subscription.cache_pending")
		case !sub.CacheAvailable && !sub.Disabled:
			statusText = kit.T("subscription.cache_missing")
		}
		if sub.FailureCount > 0 {
			statusText = kit.Tf("subscription.consecutive_failures", map[string]any{"Count": sub.FailureCount})
		}
		if sub.LastError != "" {
			statusText = kit.Tf("subscription.last_refresh_error", map[string]any{"Error": core.RedactURLInText(sub.LastError)})
		}
		quotaText := kit.T("subscription.metadata_unavailable")
		if sub.MetadataAvailable {
			if sub.RemainingBytes > 0 && sub.TotalBytes == 0 {
				quotaText = fmt.Sprintf(kit.T("subscription.quota_remaining"), float64(sub.RemainingBytes)/(1024*1024*1024))
			} else {
				quotaText = fmt.Sprintf(kit.T("subscription.quota_usage"), sub.UsedGB, sub.TotalGB)
			}
			if sub.ExpireAt != "" {
				quotaText += kit.Tf("subscription.quota_expiry", map[string]any{"Date": sub.ExpireAt})
			}
		}
		// 计算该订阅已分配到哪些订阅池；未归入任何池即"未分配"，不参与运行。
		poolNames := []string{}
		for _, pool := range cfg.SubscriptionPools {
			for _, memberID := range pool.Members {
				if memberID == sub.ID {
					label := kit.SanitizeDisplayText(pool.Name)
					if pool.Mode == core.SubscriptionPoolModeMerge {
						label += kit.T("subscription.pool_merge_suffix")
					}
					if !pool.Enabled {
						label += kit.T("subscription.pool_disabled_suffix")
					}
					poolNames = append(poolNames, label)
					break
				}
			}
		}
		poolText := kit.T("subscription.pool_unassigned")
		if len(poolNames) > 0 {
			poolText = strings.Join(poolNames, ", ")
		}
		return fmt.Sprintf(
			kit.T("subscription.card_info"),
			// 订阅名由用户输入，可能含国旗 emoji 或方括号标签语法。
			kit.SanitizeDisplayText(sub.Name), quotaText, core.RedactURL(sub.URL), sub.UpdatedAt, percentText, core.ColorInfo, bar, statusText, poolText,
		)
	}

	// 导入按钮回调（通过 IPC）
	importBtn.SetSelectedFunc(func() {
		url := strings.TrimSpace(inputField.GetText())
		if url == "" {
			return
		}

		// URL 格式校验
		if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
			showError(kit.T("subscription.import_failed"), kit.T("subscription.import_url_invalid"))
			return
		}
		importBtn.SetBusy(true)

		busy.Begin(kit.T("subscription.busy_importing"))
		go func() {
			defer busy.End()
			defer importBtn.SetBusy(false)
			client, err := core.GetIPCClient()
			if err != nil {
				appDo(app, func() {
					showError(kit.T("subscription.import_failed"), err.Error())
				})
				return
			}
			if err := client.IPCImportSubscription(url); err != nil {
				appDo(app, func() {
					showError(kit.T("subscription.import_failed"), err.Error())
				})
				return
			}
			// 同步最新配置
			cfg2, _ := client.IPCGetConfig()
			appDo(app, func() {
				if cfg2 != nil {
					cfg = cfg2
					core.SyncConfigFromServer(cfg2)
					core.ResetMihomoAPI()
				}
				reloadSubs()
				inputField.SetText("")
				// 新导入的订阅在末尾：把焦点和视口一起带过去，
				// 用户不必自己滚到底部找新条目。
				state.focusLast(subKeys(subscriptions), visibleRows)
				refreshCards()
				if len(subscriptions) > 0 {
					showSuccess(kit.T("subscription.import_success"), kit.Tf("subscription.import_success_name", map[string]any{"Name": subscriptions[len(subscriptions)-1].Name}))
				} else {
					showSuccess(kit.T("subscription.import_success"), kit.T("subscription.import_success_generic"))
				}
			})
		}()
	})

	// 文件/粘贴导入：使用显式来源模式并将焦点固定到弹窗，避免粘贴落入背景 URL 输入框。
	contentBtn.SetSelectedFunc(func() {
		widget.ShowOverlay(app, pages, "content-import", kit.T("subscription.content_import_title"), func(close func()) (tview.Primitive, tview.Primitive) {
			form := widget.NewForm()
			nameField := tview.NewInputField().SetLabel(kit.T("subscription.name_label"))
			modeField := tview.NewDropDown().SetLabel(kit.T("subscription.source_label")).SetOptions([]string{kit.T("subscription.source_pasted"), kit.T("subscription.source_file")}, nil).SetCurrentOption(0)
			contentField := tview.NewTextArea().SetPlaceholder(kit.T("subscription.content_placeholder"))
			pathField := tview.NewInputField().SetLabel(kit.T("subscription.file_path_label")).SetPlaceholder("/path/to/subscription.yaml")
			pathField.SetDisabled(true)
			modeField.SetSelectedFunc(func(_ string, index int) {
				isFile := index == 1
				contentField.SetDisabled(isFile)
				pathField.SetDisabled(!isFile)
				if isFile {
					form.SetFocus(2)
					app.SetFocus(pathField)
				} else {
					form.SetFocus(1)
					app.SetFocus(contentField)
				}
			})
			form.AddFormItem(nameField).AddFormItem(contentField).AddFormItem(pathField).AddFormItem(modeField)
			submitting := false
			form.AddButton(kit.T("subscription.import"), func() {
				if submitting {
					return
				}
				name := strings.TrimSpace(nameField.GetText())
				selected, _ := modeField.GetCurrentOption()
				content := strings.TrimSpace(contentField.GetText())
				source, sourceType := "Pasted content", core.SubscriptionSourceContent
				if selected == 1 {
					path := strings.TrimSpace(pathField.GetText())
					if path == "" {
						showError(kit.T("subscription.import_failed"), kit.T("subscription.local_file_required"))
						return
					}
					data, err := os.ReadFile(path)
					if err != nil {
						showError(kit.T("subscription.read_file_failed"), err.Error())
						return
					}
					content, source, sourceType = string(data), path, core.SubscriptionSourceFile
				}
				if content == "" {
					showError(kit.T("subscription.import_failed"), kit.T("subscription.content_required"))
					return
				}
				submitting = true
				go func() {
					client, err := core.GetIPCClient()
					if err == nil {
						err = client.IPCImportSubscriptionContent(name, source, sourceType, content, false)
					}
					if err != nil {
						appDo(app, func() {
							submitting = false
							showError(kit.T("subscription.import_failed"), err.Error())
							app.SetFocus(contentField)
						})
						return
					}
					cfg2, syncErr := client.IPCGetConfig()
					appDo(app, func() {
						submitting = false
						if syncErr != nil {
							showError(kit.T("subscription.import_sync_failed"), syncErr.Error())
							app.SetFocus(contentField)
							return
						}
						cfg = cfg2
						core.SyncConfigFromServer(cfg2)
						core.ResetMihomoAPI()
						reloadSubs()
						refreshCards()
						close()
						showSuccess(kit.T("subscription.import_success"), kit.T("subscription.content_import_success"))
					})
				}()
			})
			form.AddButton(kit.T("common.cancel"), close)
			return form, contentField
		})
	})

	// 新建按钮回调（通过 IPC）
	newBtn.SetSelectedFunc(func() {
		go func() {
			client, err := core.GetIPCClient()
			if err != nil {
				appDo(app, func() {
					showError(kit.T("subscription.create_failed"), err.Error())
				})
				return
			}
			if err := client.IPCImportSubscriptionWithRequest(core.SubscriptionImportRequest{Name: kit.T("subscription.new_default_name"), Manual: true}); err != nil {
				appDo(app, func() { showError(kit.T("subscription.create_failed"), err.Error()) })
				return
			}
			cfg2, _ := client.IPCGetConfig()
			appDo(app, func() {
				if cfg2 != nil {
					cfg = cfg2
					core.SyncConfigFromServer(cfg2)
					core.ResetMihomoAPI()
				}
				reloadSubs()
				state.focusLast(subKeys(subscriptions), visibleRows)
				refreshCards()
			})
		}()
	})

	// 主布局：toolbar 与列表、列表与底部栏之间各留 1 行空隙。
	page := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(toolbar, 1, 0, false).
		AddItem(nil, 1, 0, false).
		AddItem(scrollArea, 0, 1, false).
		AddItem(nil, 1, 0, false).
		AddItem(bottomBar, 1, 0, false)

	// 页面级键盘捕获：与代理页同一套语义——
	// 方向键/翻页/Home/End 移动焦点并让视口跟随，Enter 执行该订阅的刷新。
	// 鼠标滚轮与滑条拖动在 refreshCards 之后挂到页面上（见下方 SetMouseCapture）。
	page.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if app.GetFocus() != page {
			return event
		}

		switch event.Key() {
		case tcell.KeyTab:
			app.SetFocus(inputField)
			return nil
		case tcell.KeyDown:
			if state.moveBy(1, visibleRows, subKeys(subscriptions)) {
				refreshCards()
			}
			return nil
		case tcell.KeyUp:
			if state.moveBy(-1, visibleRows, subKeys(subscriptions)) {
				refreshCards()
			}
			return nil
		case tcell.KeyPgDn:
			// 向下翻一屏：焦点跨一屏，视口随之滚动（与 ↓ 同一条路径）。
			// 不能只滚动视口而不动焦点，否则下一个 ↓ 会把视口拉回焦点处。
			moved := false
			for i := 0; i < visibleRows; i++ {
				if !state.moveBy(1, visibleRows, subKeys(subscriptions)) {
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
				if !state.moveBy(-1, visibleRows, subKeys(subscriptions)) {
					break
				}
				moved = true
			}
			if moved {
				refreshCards()
			}
			return nil
		case tcell.KeyHome:
			if len(subscriptions) > 0 {
				state.cursorKey = subIdent(&subscriptions[0])
				state.cursorIdx = 0
				state.scrollTop = 0
				refreshCards()
			}
			return nil
		case tcell.KeyEnd:
			if len(subscriptions) > 0 {
				state.focusLast(subKeys(subscriptions), visibleRows)
				refreshCards()
			}
			return nil
		case tcell.KeyEnter:
			// Enter 触发刷新当前焦点的订阅（与卡片上的「刷新」等价）。
			if idx := state.focusIndex(subKeys(subscriptions)); idx >= 0 {
				refreshSub(idx)
			}
			return nil
		}
		return event
	})

	// 滚轮滚动：与键盘 ↓/↑ 走同一条路径，因此滚一格和按一次 ↓ 效果一致。
	page.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		switch action {
		case tview.MouseScrollUp, tview.MouseScrollDown:
			delta := 1
			if action == tview.MouseScrollUp {
				delta = -1
			}
			if state.moveBy(delta, visibleRows, subKeys(subscriptions)) {
				refreshCards()
			}
			// 始终消费：否则事件会漏给内层控件造成二次滚动。
			return tview.MouseConsumed, nil
		}
		return action, event
	})

	// 自适应：根据终端高度动态计算可视行数。
	lastHeight, lastWidth := 0, 0
	page.SetDrawFunc(func(screen tcell.Screen, x, y, width, height int) (int, int, int, int) {
		// toolbar 1 行 + 上下各 1 行空隙 + bottomBar 1 行 = 4 行固定开销。
		available := max(height-4, cardHeight)
		rows := max(available/cardHeight, 1)

		if height != lastHeight || width != lastWidth || rows != visibleRows {
			lastHeight, lastWidth = height, width
			visibleRows = rows
			// 尺寸变化会改变渲染签名，必须强制重绘。
			refreshCardsForce(true)
		}

		// 注意：不要在这里采集卡片矩形——SetDrawFunc 早于子项布局，
		// 此时坐标全是 (0,0)。悬停反查由卡片自身绘制时回写。

		return x, y, width, height
	})

	refreshCardsForce(true)

	// 每次进入订阅页都从 daemon 回读，确保后台从运行中 provider 同步的额度
	// 不会一直停留在 TUI 启动时的旧快照。
	pages.SetFocusFunc(func() {
		go func() {
			client, err := core.GetIPCClient()
			if err != nil {
				return
			}
			latest, err := client.IPCGetConfig()
			if err != nil || latest == nil {
				return
			}
			appDo(app, func() {
				cfg = latest
				core.SyncConfigFromServer(latest)
				reloadSubs()
				refreshCards()
			})
		}()
	})

	pages.AddPage("main", page, true, true)
	return pages
}
