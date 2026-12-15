package view

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/rivo/tview"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
	"mihomotui/mihomotui/ui/widget"
)

// applyFailureText 把"已保存但运行时未生效"的原因转成面向用户的说明。
func applyFailureText(report *core.SubscriptionPoolUpdateResponse) string {
	reason := strings.TrimSpace(report.ApplyError)
	if reason == "" {
		reason = kit.T("pools.runtime_config_generation_failed")
	}
	stage := strings.TrimSpace(report.ApplyStage)
	if stage == "" {
		stage = "unknown"
	}
	return kit.Tf("pools.apply_failure", map[string]any{"Stage": stage, "Reason": reason})
}

// NewSubscriptionPoolPage 提供订阅池、主备顺序及活动源的专门管理界面。
func NewSubscriptionPoolPage(app *tview.Application) tview.Primitive {
	pages := tview.NewPages()
	pages.Focus(func(p tview.Primitive) { app.SetFocus(p) })
	list := tview.NewFlex().SetDirection(tview.FlexRow)
	list.SetBorder(true).SetTitle(kit.T("pools.list_title"))
	status := tview.NewTextView().SetDynamicColors(true)
	add := widget.NewButton(kit.T("pools.new_button"))
	refresh := widget.NewButton(kit.T("pools.refresh_list_button"))
	// 读取订阅池要往返 daemon + 重新应用运行时配置，几秒内没有反馈
	// 用户会以为刷新没生效。
	busyInd := newBusyIndicator(app)
	statusBar := busyInd.Attach(tview.NewFlex().
		AddItem(status, 0, 1, false))
	toolbar := tview.NewFlex().AddItem(add, 16, 0, true).AddItem(refresh, refresh.MinWidth()+2, 0, false).AddItem(statusBar, 0, 1, false)
	base := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(toolbar, 3, 0, false).AddItem(list, 0, 1, true)
	pages.AddPage("base", base, true, true)

	var cfg *core.Config
	var render func()
	showModal := func(title, text string) {
		modal := widget.NewModal().SetText(title + "\n\n" + text).AddButtons([]string{kit.T("common.confirm")}).SetDoneFunc(func(int, string) { pages.RemovePage("modal"); app.SetFocus(pages); app.SetFocus(add) })
		pages.RemovePage("modal")
		pages.AddPage("modal", modal, true, true)
		app.SetFocus(modal)
	}
	load := func(done func(error)) {
		go func() {
			client, err := core.GetIPCClient()
			if err != nil {
				appDo(app, func() { done(err) })
				return
			}
			fresh, err := client.IPCGetConfig()
			if err == nil {
				pools, poolErr := client.IPCGetSubscriptionPools()
				if poolErr != nil {
					err = poolErr
				} else {
					fresh.SubscriptionPools = pools
				}
			}
			appDo(app, func() {
				if err == nil {
					cfg = fresh
					core.SyncConfigFromServer(fresh)
				}
				done(err)
			})
		}()
	}

	poolRequest := func(members []string, active string, name string, mode core.SubscriptionPoolMode, enabled bool, interval int) core.SubscriptionPoolRequest {
		return core.SubscriptionPoolRequest{Name: name, Mode: mode, Members: members, ActiveMemberID: active, Enabled: enabled, RefreshInterval: interval}
	}
	var showEditor func(existing *core.SubscriptionPool)
	showEditor = func(existing *core.SubscriptionPool) {
		if cfg == nil {
			showModal(kit.T("pools.edit_unavailable"), kit.T("pools.data_not_loaded"))
			return
		}
		var nameField *tview.InputField
		widget.ShowOverlay(app, pages, "pool-editor", kit.T("pools.editor_title"), func(close func()) (tview.Primitive, tview.Primitive) {
			name, enabled, interval := kit.T("pools.new_default_name"), true, 3600
			mode := core.SubscriptionPoolModeFailover
			members := []string{}
			active := ""
			if existing != nil {
				name = existing.Name
				enabled = existing.Enabled
				interval = existing.RefreshInterval
				mode = existing.Mode
				if mode == "" {
					mode = core.SubscriptionPoolModeFailover
				}
				members = append(members, existing.Members...)
				active = existing.ActiveMemberID
			}
			form := widget.NewForm().SetButtonsAlign(tview.AlignRight)
			nameField = tview.NewInputField().SetLabel(kit.T("pools.name_label")).SetText(name)
			modeDropdown := tview.NewDropDown().SetLabel(kit.T("pools.mode_label"))
			modeOptions := []string{kit.T("pools.mode_failover_option"), kit.T("pools.mode_merge_option")}
			modeIndex := 0
			if mode == core.SubscriptionPoolModeMerge {
				modeIndex = 1
			}
			modeDropdown.SetOptions(modeOptions, func(_ string, index int) {
				if index == 1 {
					mode = core.SubscriptionPoolModeMerge
				} else {
					mode = core.SubscriptionPoolModeFailover
				}
			}).SetCurrentOption(modeIndex)
			intervalField := tview.NewInputField().SetLabel(kit.T("pools.refresh_seconds_label")).SetText(strconv.Itoa(interval))
			enabledBox := tview.NewCheckbox().SetLabel(kit.T("pools.enable_label")).SetChecked(enabled)
			form.AddFormItem(nameField).AddFormItem(modeDropdown).AddFormItem(intervalField).AddFormItem(enabledBox)
			memberList := tview.NewList().ShowSecondaryText(false)
			memberList.SetBorder(true).SetTitle(kit.T("pools.member_order_title"))
			var rebuildMembers func()
			memberName := func(id string) string {
				// 仅用于展示：名称可能含国旗 emoji 或方括号标签语法。
				if i := cfg.FindSubscriptionByID(id); i >= 0 {
					return kit.SanitizeDisplayText(cfg.Subscriptions[i].Name)
				}
				return kit.SanitizeDisplayText(id)
			}
			rebuildMembers = func() {
				memberList.Clear()
				for i, id := range members {
					name := memberName(id)
					if si := cfg.FindSubscriptionByID(id); si >= 0 && cfg.Subscriptions[si].Disabled {
						name += kit.T("pools.member_disabled_suffix")
					}
					memberList.AddItem(fmt.Sprintf("%d. %s", i+1, name), "", 0, nil)
				}
			}
			rebuildMembers()
			selector := tview.NewDropDown().SetLabel(kit.T("pools.add_member_label"))
			// 下拉菜单只显示尚未加入此池的订阅。
			options, optionIDs := []string{kit.T("pools.select_source")}, []string{""}
			for _, sub := range cfg.Subscriptions {
				alreadyInPool := false
				for _, id := range members {
					if id == sub.ID {
						alreadyInPool = true
						break
					}
				}
				if alreadyInPool {
					continue
				}
				options = append(options, kit.SanitizeDisplayText(sub.Name))
				optionIDs = append(optionIDs, sub.ID)
			}
			selector.SetOptions(options, nil)
			selector.SetCurrentOption(0)
			addMember := widget.NewButton(kit.T("pools.add_member_button")).SetSelectedFunc(func() {
				idx, _ := selector.GetCurrentOption()
				if idx <= 0 {
					return
				}
				id := optionIDs[idx]
				members = append(members, id)
				if active == "" {
					active = id
				}
				rebuildMembers()
				// 添加后刷新下拉菜单，把新成员从选项里移除。
				newOptions, newOptionIDs := []string{kit.T("pools.select_source")}, []string{""}
				for _, sub := range cfg.Subscriptions {
					inPool := false
					for _, mid := range members {
						if mid == sub.ID {
							inPool = true
							break
						}
					}
					if !inPool {
						newOptions = append(newOptions, kit.SanitizeDisplayText(sub.Name))
						newOptionIDs = append(newOptionIDs, sub.ID)
					}
				}
				options, optionIDs = newOptions, newOptionIDs
				selector.SetOptions(options, nil)
				selector.SetCurrentOption(0)
			})
			up := widget.NewButton(kit.T("pools.move_up")).SetSelectedFunc(func() {
				i := memberList.GetCurrentItem()
				if i > 0 && i < len(members) {
					members[i-1], members[i] = members[i], members[i-1]
					rebuildMembers()
					memberList.SetCurrentItem(i - 1)
				}
			})
			down := widget.NewButton(kit.T("pools.move_down")).SetSelectedFunc(func() {
				i := memberList.GetCurrentItem()
				if i >= 0 && i < len(members)-1 {
					members[i+1], members[i] = members[i], members[i+1]
					rebuildMembers()
					memberList.SetCurrentItem(i + 1)
				}
			})
			activate := widget.NewButton(kit.T("pools.set_active")).SetSelectedFunc(func() {
				i := memberList.GetCurrentItem()
				if i >= 0 && i < len(members) {
					active = members[i]
					rebuildMembers()
				}
			})
			remove := widget.NewButton(kit.T("pools.remove_member")).SetSelectedFunc(func() {
				i := memberList.GetCurrentItem()
				if i >= 0 && i < len(members) {
					removed := members[i]
					members = append(members[:i], members[i+1:]...)
					if active == removed {
						active = ""
						if len(members) > 0 {
							active = members[0]
						}
					}
					rebuildMembers()
					// 移除后刷新下拉菜单，把该订阅加回选项。
					newOptions, newOptionIDs := []string{kit.T("pools.select_source")}, []string{""}
					for _, sub := range cfg.Subscriptions {
						inPool := false
						for _, mid := range members {
							if mid == sub.ID {
								inPool = true
								break
							}
						}
						if !inPool {
							newOptions = append(newOptions, kit.SanitizeDisplayText(sub.Name))
							newOptionIDs = append(newOptionIDs, sub.ID)
						}
					}
					options, optionIDs = newOptions, newOptionIDs
					selector.SetOptions(options, nil)
					selector.SetCurrentOption(0)
				}
			})
			toggleDisable := widget.NewButton(kit.T("pools.toggle_disabled")).SetSelectedFunc(func() {
				i := memberList.GetCurrentItem()
				if i < 0 || i >= len(members) {
					return
				}
				id := members[i]
				si := cfg.FindSubscriptionByID(id)
				if si < 0 {
					return
				}
				newDisabled := !cfg.Subscriptions[si].Disabled
				go func() {
					client, err := core.GetIPCClient()
					if err == nil {
						sub := cfg.Subscriptions[si]
						disabled := newDisabled
						err = client.IPCUpdateSubscription(sub.ID, core.SubscriptionUpdateRequest{
							Name:               sub.Name,
							URL:                sub.URL,
							UseLocalProxy:      sub.UseLocalProxy,
							UserAgent:          sub.UserAgent,
							FetchProxyStrategy: sub.FetchProxyStrategy,
							Disabled:           &disabled,
						})
					}
					appDo(app, func() {
						if err != nil {
							showModal(kit.T("pools.toggle_failed"), err.Error())
							return
						}
						cfg.Subscriptions[si].Disabled = newDisabled
						rebuildMembers()
					})
				}()
			})
			memberActions := tview.NewFlex().
				AddItem(addMember, 8, 0, false).
				AddItem(nil, 1, 0, false).
				AddItem(up, 8, 0, false).
				AddItem(nil, 1, 0, false).
				AddItem(down, 8, 0, false).
				AddItem(nil, 1, 0, false).
				AddItem(activate, 12, 0, false).
				AddItem(nil, 1, 0, false).
				AddItem(remove, 8, 0, false).
				AddItem(nil, 1, 0, false).
				AddItem(toggleDisable, 12, 0, false)
			save := widget.NewButton(kit.T("pools.save_button"))
			cancel := widget.NewButton(kit.T("pools.cancel_button")).SetSelectedFunc(close)
			save.SetSelectedFunc(func() {
				parsed, err := strconv.Atoi(strings.TrimSpace(intervalField.GetText()))
				if err != nil || parsed <= 0 {
					showModal(kit.T("pools.save_failed"), kit.T("pools.invalid_refresh_interval"))
					return
				}
				if enabledBox.IsChecked() && len(members) == 0 {
					showModal(kit.T("pools.save_failed"), kit.T("pools.member_required"))
					return
				}
				req := poolRequest(members, active, strings.TrimSpace(nameField.GetText()), mode, enabledBox.IsChecked(), parsed)
				go func() {
					client, err := core.GetIPCClient()
					var report *core.SubscriptionPoolUpdateResponse
					if err == nil {
						if existing == nil {
							report, err = client.IPCCreateSubscriptionPool(req)
						} else {
							report, err = client.IPCUpdateSubscriptionPool(existing.ID, req)
						}
					}
					appDo(app, func() {
						if err != nil {
							showModal(kit.T("pools.save_failed"), err.Error())
							return
						}
						close()
						load(func(e error) {
							if e != nil {
								showModal(kit.T("pools.sync_failed"), e.Error())
								return
							}
							render()
							if report != nil && !report.Applied {
								showModal(kit.T("pools.saved_not_applied"), applyFailureText(report))
							}
						})
					})
				}()
			})
			actionBar := tview.NewFlex().SetDirection(tview.FlexColumn).AddItem(nil, 0, 1, false).AddItem(save, 12, 0, true).AddItem(cancel, 12, 0, false)
			right := tview.NewFlex().SetDirection(tview.FlexRow).
				AddItem(form, 6, 0, true).
				AddItem(selector, 1, 0, false).
				AddItem(memberActions, 1, 0, false).
				AddItem(memberList, 0, 1, false).
				AddItem(actionBar, 1, 0, false)
			editor := tview.NewFlex().AddItem(right, 0, 1, true)
			return editor, nameField
		})
	}

	render = func() {
		list.Clear()
		if cfg == nil || len(cfg.SubscriptionPools) == 0 {
			empty := tview.NewTextView().SetTextAlign(tview.AlignCenter).SetText(kit.T("pools.empty"))
			list.AddItem(empty, 0, 1, false)
			return
		}
		for i := range cfg.SubscriptionPools {
			pool := cfg.SubscriptionPools[i]
			availability := cfg.PoolAvailability(pool)
			activeName, cache := kit.T("pools.none"), kit.T("pools.none")
			state := kit.T("pools.state_disabled")
			if si := cfg.FindSubscriptionByID(pool.ActiveMemberID); si >= 0 {
				sub := cfg.Subscriptions[si]
				activeName = kit.SanitizeDisplayText(sub.Name)
				if core.SubscriptionCacheAvailable(sub) {
					cache = kit.T("pools.cache_available")
				} else {
					cache = kit.T("pools.cache_missing")
				}
				state = kit.T("pools.state_normal")
				if sub.FailureCount > 0 {
					state = kit.Tf("pools.consecutive_failures", map[string]any{"Count": sub.FailureCount})
				}
			}
			if pool.Degraded {
				state = kit.T("pools.state_degraded")
			}
			reason := strings.TrimSpace(pool.LastSwitchReason)
			if reason == "" {
				reason = kit.T("pools.none")
			}
			modeText := kit.T("pools.mode_failover")
			if pool.Mode == core.SubscriptionPoolModeMerge {
				modeText = kit.T("pools.mode_merge")
				activeName = fmt.Sprintf(kit.T("pools.merge_participation"), availability.Available, availability.Total)
				cache = fmt.Sprintf(kit.T("pools.merge_cache"), availability.Available, availability.Total)
			}
			// 池被禁用时成员完全不参与运行，必须在卡片上直接说明，
			// 否则只会看到"保存成功"和内核里过期的旧节点。
			runHint := ""
			if !pool.Enabled {
				runHint = kit.T("pools.disabled_run_hint")
			}
			skippedText := ""
			if len(availability.Skipped) > 0 {
				parts := make([]string, 0, len(availability.Skipped))
				for _, s := range availability.Skipped {
					name := kit.SanitizeDisplayText(s.Name)
					if name == "" {
						name = kit.SanitizeDisplayText(s.ID)
					}
					parts = append(parts, name+"("+s.Reason+")")
				}
				skippedText = kit.Tf("pools.skipped", map[string]any{"Members": strings.Join(parts, kit.T("pools.member_separator"))})
			}
			content := fmt.Sprintf(kit.T("pools.card_info"),
				kit.SanitizeDisplayText(pool.Name), state, modeText, activeName, cache, len(pool.Members), pool.RefreshInterval, pool.LastSwitchAt, reason, runHint, skippedText)
			info := tview.NewTextView().SetDynamicColors(true).SetWrap(true).SetText(content)
			p := pool
			edit := widget.NewButton(kit.T("pools.edit_button")).SetSelectedFunc(func() { showEditor(&p) })
			flush := widget.NewButton(kit.T("pools.refresh_button"))
			flush.SetSelectedFunc(func() {
				flush.SetBusy(true)
				busyInd.Begin(kit.Tf("pools.busy_refreshing", map[string]any{"Name": kit.SanitizeDisplayText(p.Name)}))
				go func() {
					defer flush.SetBusy(false)
					defer busyInd.End()
					c, e := core.GetIPCClient()
					if e == nil {
						e = c.IPCRefreshSubscriptionPool(p.ID)
					}
					appDo(app, func() {
						if e != nil {
							showModal(kit.T("pools.refresh_failed"), e.Error())
							return
						}
						load(func(err error) {
							if err != nil {
								showModal(kit.T("pools.sync_failed"), err.Error())
							} else {
								render()
							}
						})
					})
				}()
			})
			deleteBtn := widget.NewButton(kit.T("pools.delete_button"))
			deleteBtn.SetSelectedFunc(func() {
				deleteBtn.SetBusy(true)
				busyInd.Begin(kit.Tf("pools.busy_deleting", map[string]any{"Name": kit.SanitizeDisplayText(p.Name)}))
				go func() {
					defer deleteBtn.SetBusy(false)
					defer busyInd.End()
					c, e := core.GetIPCClient()
					var report *core.SubscriptionPoolUpdateResponse
					if e == nil {
						report, e = c.IPCDeleteSubscriptionPool(p.ID)
					}
					appDo(app, func() {
						if e != nil {
							showModal(kit.T("pools.delete_failed"), e.Error())
							return
						}
						load(func(err error) {
							if err != nil {
								showModal(kit.T("pools.sync_failed"), err.Error())
								return
							}
							render()
							if report != nil && !report.Applied {
								showModal(kit.T("pools.deleted_not_applied"), applyFailureText(report))
							}
						})
					})
				}()
			})
			buttonRow := tview.NewFlex().SetDirection(tview.FlexColumn).
				AddItem(edit, 8, 0, true).
				AddItem(nil, 2, 0, false).
				AddItem(flush, 8, 0, false).
				AddItem(nil, 2, 0, false).
				AddItem(deleteBtn, deleteBtn.MinWidth(), 0, false)
			card := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(info, 0, 1, false).AddItem(buttonRow, 1, 0, true)
			card.SetBorder(true)
			list.AddItem(card, 8, 0, false)
		}
	}
	add.SetSelectedFunc(func() { showEditor(nil) })
	refresh.SetSelectedFunc(func() {
		refresh.SetBusy(true)
		busyInd.Begin(kit.T("pools.busy_loading"))
		load(func(err error) {
			loadingDone := func() {
				// load 的回调已经在 UI 线程里，直接收起忙碌态。
				refresh.SetBusy(false)
				busyInd.End()
			}
			if err != nil {
				loadingDone()
				showModal(kit.T("pools.refresh_failed"), err.Error())
				return
			}
			render()
			loadingDone()
		})
	})
	load(func(err error) {
		if err != nil {
			status.SetText(kit.Tf("pools.load_failed", map[string]any{"Error": err.Error()}))
			return
		}
		status.SetText("")
		render()
	})
	return &poolPage{Primitive: pages, reload: func() {
		load(func(err error) {
			if err == nil {
				render()
			}
		})
	}}
}

// poolPage 包装订阅池页面，实现 kit.Shower 接口：每次切换到该页面时自动刷新，
// 避免订阅删除后池成员显示过期的缓存数据。
type poolPage struct {
	tview.Primitive
	reload func()
}

func (p *poolPage) OnShow() { p.reload() }
