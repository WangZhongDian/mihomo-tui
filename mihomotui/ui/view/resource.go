package view

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/rivo/tview"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
	"mihomotui/mihomotui/ui/widget"
)

// NewResourcePage is the dedicated management page for downloadable runtime
// resources. Settings intentionally contains configuration only.
func NewResourcePage(app *tview.Application) tview.Primitive {
	pages := tview.NewPages()

	kernel := newKernelResourceView(app)
	external := newExternalResourceView(app)
	pageByName := map[string]tview.Primitive{"kernel": kernel, "external": external}
	pages.AddPage("kernel", kernel, true, true)
	pages.AddPage("external", external, true, false)
	// Pages does not automatically give focus to a child after SwitchToPage.
	// Without this explicit delegation, the external-resource URL field looks
	// editable but key presses stay on the hidden tab/page container.
	pages.Focus(func(p tview.Primitive) { app.SetFocus(p) })
	tabBar := widget.NewTabBar()
	var switchPage func(name string)
	tabBar.Add(kit.T("resources.kernel.tab"), func() { switchPage("kernel") })
	tabBar.Add(kit.T("resources.external.tab"), func() { switchPage("external") })
	switchPage = func(name string) {
		pages.SwitchToPage(name)
		if target := pageByName[name]; target != nil {
			app.SetFocus(target)
		}
		if name == "kernel" {
			tabBar.SetActive(0)
		} else {
			tabBar.SetActive(1)
		}
	}
	tabBar.SetActive(0)
	return tview.NewFlex().SetDirection(tview.FlexRow).AddItem(tabBar, 1, 0, true).AddItem(pages, 0, 1, true)
}

func newKernelResourceView(app *tview.Application) tview.Primitive {
	modalHost := tview.NewPages()
	table := tview.NewTable().SetSelectable(true, true).SetFixed(1, 0)
	table.SetBorder(true).SetTitle(" " + kit.T("resources.kernel.versions_title") + " ")
	meta := tview.NewTextView().SetDynamicColors(true)
	status := tview.NewTextView().SetDynamicColors(true)
	refresh := widget.NewButton(kit.T("resources.kernel.refresh_versions"))
	latest := widget.NewButton(kit.T("resources.kernel.update_latest"))
	manualImport := widget.NewButton(kit.T("resources.kernel.scan_manual"))
	// 版本列表首次加载与"刷新版本列表"都要访问 GitHub，几秒内没有反馈
	// 用户会以为点空了。状态栏右侧挂一个转圈说明正在做什么。
	busyInd := newBusyIndicator(app)
	var versions []core.MihomoVersionInfo
	var canManage bool
	var manualPath string
	busy := false
	var load func(showBusy bool)
	var selectVersion func(row, col int)

	setStatus := func(text string) { status.SetText(text) }
	assetURL := func(version string) string {
		for _, info := range versions {
			if info.Version == version {
				return info.AssetURL
			}
		}
		return ""
	}
	var showManualHelp func(version, downloadURL string, cause error)
	showManualHelp = func(version, downloadURL string, cause error) {
		path := manualPath
		if path == "" {
			path = core.ManualMihomoImportPath()
		}
		text := "[red::b]" + kit.T("resources.kernel.operation_failed") + "[-]\n" + cause.Error() + "\n\n"
		if version != "" {
			text += kit.Tf("resources.kernel.target_version", map[string]any{"Version": version}) + "\n"
		}
		if downloadURL != "" {
			text += kit.Tf("resources.kernel.manual_download_url", map[string]any{"URL": core.RedactURL(downloadURL)}) + "\n"
		}
		text += kit.Tf("resources.kernel.manual_help", map[string]any{"Path": path})
		modal := widget.NewModal().SetText(text).AddButtons([]string{kit.T("resources.scan_local"), kit.T("common.close")})
		modal.SetDoneFunc(func(index int, _ string) {
			modalHost.RemovePage("kernel-manual-help")
			app.SetFocus(table)
			if index != 0 || !canManage || busy {
				return
			}
			busy = true
			busyInd.Begin(kit.T("resources.kernel.busy_importing"))
			go func() {
				defer busyInd.End()
				client, err := core.GetIPCClient()
				var imported *core.MihomoVersionInfo
				if err == nil {
					imported, err = client.IPCImportManualMihomo()
				}
				appDo(app, func() {
					busy = false
					if err != nil {
						setStatus(" [red]●[-] " + kit.Tf("resources.kernel.scan_manual_failed", map[string]any{"Error": err.Error()}))
						showManualHelp(version, downloadURL, err)
					} else {
						setStatus(" [green]●[-] " + kit.Tf("resources.kernel.manual_imported", map[string]any{"Version": imported.Version}))
						load(false)
					}
				})
			}()
		})
		modalHost.RemovePage("kernel-manual-help")
		modalHost.AddPage("kernel-manual-help", modal, true, true)
		app.SetFocus(modal)
	}

	pollDownload := func(client *core.IPCClient, version string, row int, activate bool) {
		// 下载可能持续几十秒，表格里的百分比之外再在状态栏给一个转圈，
		// 保证用户切到别的列/滚动后仍知道后台在跑。
		busyInd.Begin(kit.Tf("resources.kernel.busy_downloading", map[string]any{"Version": version}))
		go func() {
			defer busyInd.End()
			var err error
			for {
				time.Sleep(250 * time.Millisecond)
				p, e := client.IPCGetMihomoUpgradeProgress()
				if e != nil {
					err = e
					break
				}
				appDo(app, func() {
					text := "[yellow::b]" + kit.Tf("resources.kernel.download_percent", map[string]any{"Percent": p.Percent}) + "[-]"
					if p.TotalBytes <= 0 && p.DownloadedBytes > 0 {
						text = "[yellow::b]" + kit.Tf("resources.kernel.downloaded_size", map[string]any{"Size": core.FormatSize(p.DownloadedBytes)}) + "[-]"
					}
					if p.Status == "extracting" {
						text = "[yellow::b]" + kit.T("resources.kernel.extracting") + "[-]"
					}
					if p.Status == "done" {
						text = "[green::b]" + kit.T("resources.kernel.downloaded") + "[-]"
					}
					table.SetCell(row, 3, tview.NewTableCell(text))
					setStatus(" [yellow]●[-] " + p.Message)
				})
				if p.Status == "done" {
					break
				}
				if p.Status == "error" {
					err = fmt.Errorf("%s", p.Message)
					break
				}
			}
			if err == nil && activate {
				err = client.IPCActivateMihomoVersion(version)
			}
			appDo(app, func() {
				busy = false
				if err != nil {
					setStatus(" [red]●[-] " + kit.Tf("resources.operation_failed", map[string]any{"Error": err.Error()}))
					showManualHelp(version, assetURL(version), err)
				} else if activate {
					setStatus(" [green]●[-] " + kit.Tf("resources.kernel.switched", map[string]any{"Version": version}))
					load(false)
				} else {
					setStatus(" [green]●[-] " + kit.Tf("resources.kernel.download_activate", map[string]any{"Version": version}))
					load(false)
				}
			})
		}()
	}

	// load 重新读取版本列表。showBusy=true 时状态栏右侧显示转圈，
	// 用于"用户主动点刷新"这类有明确等待预期的操作；操作完成后顺手重读
	// 数据（下载/切换/删除成功后）则保持安静，不要再来一次转圈。
	load = func(showBusy bool) {
		if showBusy {
			busyInd.Begin(kit.T("resources.kernel.busy_loading_versions"))
		}
		go func() {
			defer func() {
				if showBusy {
					busyInd.End()
				}
			}()
			client, err := core.GetIPCClient()
			if err != nil {
				appDo(app, func() {
					setStatus(" [red]●[-] " + kit.Tf("resources.ipc_failed", map[string]any{"Error": err.Error()}))
				})
				return
			}
			info, infoErr := client.IPCGetDaemonInfo()
			result, err := client.IPCGetMihomoVersions()
			appDo(app, func() {
				if infoErr == nil {
					canManage = info.CanManageMihomo
					refresh.SetDisabled(!canManage)
					latest.SetDisabled(!canManage)
					manualImport.SetDisabled(!canManage)
				}
				table.Clear()
				for col, text := range []string{kit.T("resources.kernel.column.version"), kit.T("resources.kernel.column.published"), kit.T("resources.kernel.column.status"), kit.T("resources.kernel.column.action"), kit.T("common.delete")} {
					table.SetCell(0, col, tview.NewTableCell("[::b]"+text).SetSelectable(false))
				}
				if err != nil {
					setStatus(" [red]●[-] " + kit.Tf("resources.kernel.read_failed", map[string]any{"Error": err.Error()}))
					return
				}
				versions = result.Versions
				manualPath = result.ManualImportPath
				meta.SetText(kit.Tf("resources.kernel.meta", map[string]any{"Source": result.Source, "CheckedAt": result.CheckedAt, "Path": manualPath, "LastError": func() string {
					if result.LastError != "" {
						return "\n[yellow]" + kit.T("resources.kernel.last_refresh_failed") + "[-]" + result.LastError
					}
					return ""
				}()}))
				for i, v := range versions {
					row := i + 1
					state := kit.T("resources.kernel.not_downloaded")
					action := "[::b]" + kit.T("resources.kernel.download")
					remove := ""
					if v.Active {
						state = "[green]" + kit.T("resources.kernel.in_use") + "[-]"
						action = "[gray]—[-]"
					} else if v.Downloaded {
						state = "[blue]" + kit.T("resources.kernel.downloaded") + "[-]"
						action = "[::b]" + kit.T("resources.kernel.activate")
						remove = "[red::b]" + kit.T("common.delete") + "[-]"
					}
					if v.Prerelease {
						state += " · " + kit.T("resources.kernel.prerelease")
					}
					if v.Manual {
						state += " · " + kit.T("resources.kernel.manual")
					}
					if !canManage && !v.Active {
						action = "[gray]" + kit.T("resources.kernel.root_only") + "[-]"
						remove = ""
					}
					table.SetCell(row, 0, tview.NewTableCell("v"+v.Version))
					table.SetCell(row, 1, tview.NewTableCell(v.PublishedAt))
					table.SetCell(row, 2, tview.NewTableCell(state))
					actionCell := tview.NewTableCell(action)
					if !v.Active {
						actionCell.SetClickedFunc(func() bool { selectVersion(row, 3); return true })
					}
					deleteCell := tview.NewTableCell(remove)
					if remove != "" {
						deleteCell.SetClickedFunc(func() bool { selectVersion(row, 4); return true })
					}
					table.SetCell(row, 3, actionCell)
					table.SetCell(row, 4, deleteCell)
				}
			})
		}()
	}
	selectVersion = func(row, col int) {
		if row <= 0 || row > len(versions) || busy {
			return
		}
		if !canManage {
			setStatus(" [yellow]●[-] " + kit.T("resources.kernel.view_only"))
			return
		}
		v := versions[row-1]
		client, err := core.GetIPCClient()
		if err != nil {
			setStatus(" [red]●[-] " + kit.Tf("resources.ipc_failed", map[string]any{"Error": err.Error()}))
			return
		}
		switch col {
		case 3:
			if v.Active {
				return
			}
			busy = true
			if v.Downloaded {
				busyInd.Begin(kit.Tf("resources.kernel.busy_activating", map[string]any{"Version": v.Version}))
				go func() {
					defer busyInd.End()
					err := client.IPCActivateMihomoVersion(v.Version)
					appDo(app, func() {
						busy = false
						if err != nil {
							setStatus(" [red]●[-] " + kit.Tf("resources.kernel.activate_failed", map[string]any{"Error": err.Error()}))
						} else {
							setStatus(" [green]●[-] " + kit.Tf("resources.kernel.switched", map[string]any{"Version": v.Version}))
						}
						load(false)
					})
				}()
			} else {
				table.SetCell(row, 3, tview.NewTableCell("[yellow::b]"+kit.Tf("resources.kernel.download_percent", map[string]any{"Percent": 0})+"[-]"))
				if err := client.IPCDownloadMihomoVersion(v.Version); err != nil {
					busy = false
					setStatus(" [red]●[-] " + kit.Tf("resources.kernel.download_failed", map[string]any{"Error": err.Error()}))
					showManualHelp(v.Version, v.AssetURL, err)
					return
				}
				pollDownload(client, v.Version, row, false)
			}
		case 4:
			if !v.Downloaded || v.Active {
				return
			}
			confirm := widget.NewModal().SetText(kit.Tf("resources.kernel.delete_confirm", map[string]any{"Version": v.Version})).AddButtons([]string{kit.T("common.delete"), kit.T("common.cancel")})
			confirm.SetDoneFunc(func(i int, _ string) {
				modalHost.RemovePage("kernel-delete-confirm")
				app.SetFocus(table)
				if i != 0 {
					return
				}
				busy = true
				busyInd.Begin(kit.Tf("resources.kernel.busy_deleting", map[string]any{"Version": v.Version}))
				go func() {
					defer busyInd.End()
					err := client.IPCDeleteMihomoVersion(v.Version)
					appDo(app, func() {
						busy = false
						if err != nil {
							setStatus(" [red]●[-] " + kit.Tf("resources.delete_failed", map[string]any{"Error": err.Error()}))
						} else {
							setStatus(" [green]●[-] " + kit.Tf("resources.kernel.deleted", map[string]any{"Version": v.Version}))
						}
						load(false)
					})
				}()
			})
			modalHost.RemovePage("kernel-delete-confirm")
			modalHost.AddPage("kernel-delete-confirm", confirm, true, true)
			app.SetFocus(confirm)
		}
	}
	table.SetSelectedFunc(selectVersion)
	refresh.SetSelectedFunc(func() {
		if !canManage || busy {
			return
		}
		busy = true
		busyInd.Begin(kit.T("resources.kernel.busy_refreshing_versions"))
		go func() {
			defer busyInd.End()
			client, err := core.GetIPCClient()
			if err == nil {
				_, err = client.IPCRefreshMihomoVersions()
			}
			appDo(app, func() {
				busy = false
				if err != nil {
					setStatus(" [red]●[-] " + kit.Tf("resources.refresh_failed", map[string]any{"Error": err.Error()}))
					showManualHelp("", "", err)
				}
				load(false)
			})
		}()
	})
	latest.SetSelectedFunc(func() {
		if !canManage || busy {
			return
		}
		for i, v := range versions {
			if !v.Prerelease {
				table.Select(i+1, 3)
				selectVersion(i+1, 3)
				return
			}
		}
		setStatus(" [yellow]●[-] " + kit.T("resources.kernel.refresh_first"))
	})
	manualImport.SetSelectedFunc(func() {
		showManualHelp("", "", fmt.Errorf("%s", kit.T("resources.kernel.manual_scan_hint")))
	})
	buttons := tview.NewFlex().AddItem(refresh, 0, 1, true).AddItem(latest, 0, 1, false).AddItem(manualImport, 0, 1, false)
	// 状态栏左侧是进度/结果文本，右侧是转圈与"正在做什么"。
	statusBar := busyInd.Attach(tview.NewFlex().
		AddItem(status, 0, 1, false))
	root := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(meta, 3, 0, false).AddItem(table, 0, 1, true).AddItem(statusBar, 1, 0, false).AddItem(buttons, 1, 0, false)
	modalHost.AddPage("kernel-content", root, true, true)
	// 构造期读取保持静默：页面还没显示，转圈也无从被看见，
	// 而此刻往队列里塞更新会阻塞（测试里没有事件循环消费它）。
	load(false)
	return modalHost
}

func newExternalResourceView(app *tview.Application) tview.Primitive {
	modalHost := tview.NewPages()
	// Do not put editable URL fields and action buttons in the same table/grid
	// row. On narrow terminals tview gives every zero-width grid column a share
	// of the remaining width, causing action cells to visually cover the URL.
	// Each resource therefore uses a compact card: status, full-width URL, then
	// a separate action row. The URL field always owns an entire line.
	content := tview.NewFlex().SetDirection(tview.FlexRow)
	content.SetBorder(true).SetTitle(" " + kit.T("resources.external.tab") + " ")
	status := tview.NewTextView().SetDynamicColors(true)
	refresh := widget.NewButton(kit.T("resources.external.refresh_status"))
	inputs := map[string]*tview.InputField{}
	stateViews := map[string]*tview.TextView{}
	pathViews := map[string]*tview.TextView{}
	saveButtons := map[string]*widget.Button{}
	updateButtons := map[string]*widget.Button{}
	scanButtons := map[string]*widget.Button{}
	resetButtons := map[string]*widget.Button{}
	resources := map[string]core.ExternalResourceInfo{}
	// dirtyURLs preserves a user edit across background status refreshes.  It
	// must not rely on HasFocus(): the first URL field intentionally receives
	// focus when the page opens, and using HasFocus previously skipped the first
	// server value entirely, leaving GeoIP visually blank.
	dirtyURLs := map[string]bool{}
	syncingURLs := false
	var canManage bool
	busy := map[string]bool{}
	// 外部资源页的读取（IPC 探测文件状态）与强制更新都可能要几秒，
	// 同样在状态栏右侧给一个转圈。
	busyInd := newBusyIndicator(app)
	var load func(showBusy bool)

	for _, key := range []string{"geoip", "geosite"} {
		name := "GeoIP"
		if key == "geosite" {
			name = "GeoSite"
		}
		stateViews[key] = tview.NewTextView().SetDynamicColors(true).SetWrap(false)
		pathViews[key] = tview.NewTextView().SetDynamicColors(true).SetWrap(true)
		inputs[key] = tview.NewInputField().SetLabel(kit.T("resources.external.download_url") + ": ").SetFieldWidth(0)
		inputs[key].SetChangedFunc(func(_ string) {
			if !syncingURLs {
				dirtyURLs[key] = true
			}
		})
		saveButtons[key] = widget.NewButton(kit.T("resources.external.save_url"))
		updateButtons[key] = widget.NewButton(kit.T("resources.external.force_update"))
		scanButtons[key] = widget.NewButton(kit.T("resources.scan_local"))
		resetButtons[key] = widget.NewButton(kit.T("resources.external.restore_url"))

		header := tview.NewTextView().SetDynamicColors(true).SetText("[::b]" + name + "[-]  ")
		header.SetBorderPadding(0, 0, 1, 0)
		infoLine := tview.NewFlex().
			AddItem(header, 12, 0, false).
			AddItem(stateViews[key], 0, 1, false)
		urlLine := tview.NewFlex().AddItem(inputs[key], 0, 1, true)
		// 按钮之间用 2 格空隙隔开，避免一片蓝色连在一起。
		actions := tview.NewFlex().
			AddItem(saveButtons[key], 14, 0, false).
			AddItem(nil, 2, 0, false).
			AddItem(updateButtons[key], 16, 0, false).
			AddItem(nil, 2, 0, false).
			AddItem(scanButtons[key], 20, 0, false).
			AddItem(nil, 2, 0, false).
			AddItem(resetButtons[key], 18, 0, false).
			AddItem(tview.NewBox(), 0, 1, false)
		card := tview.NewFlex().SetDirection(tview.FlexRow).
			AddItem(infoLine, 1, 0, false).
			AddItem(urlLine, 1, 0, true).
			AddItem(nil, 1, 0, false).
			AddItem(actions, 1, 0, false).
			AddItem(nil, 1, 0, false).
			AddItem(pathViews[key], 2, 0, false)
		card.SetBorder(true).SetTitle(" " + name + " ")
		content.AddItem(card, 8, 0, key == "geoip")
	}

	var showManualHelp func(key string, cause error)
	showManualHelp = func(key string, cause error) {
		info, ok := resources[key]
		if !ok {
			return
		}
		text := "[red::b]" + kit.Tf("resources.external.validation_failed", map[string]any{"Name": info.Name}) + "[-]\n" + cause.Error() + "\n\n"
		text += kit.Tf("resources.external.download_address", map[string]any{"URL": core.RedactURL(info.URL)}) + "\n"
		text += kit.Tf("resources.external.manual_download", map[string]any{"Name": info.Name, "Path": info.Path}) + "\n\n"
		text += kit.Tf("resources.external.manual_requirements", map[string]any{"Filename": filepath.Base(info.Path)})
		modal := widget.NewModal().SetText(text).AddButtons([]string{kit.T("resources.scan_local"), kit.T("common.close")})
		modal.SetDoneFunc(func(index int, _ string) {
			modalHost.RemovePage("external-manual-help")
			app.SetFocus(inputs[key])
			if index != 0 || !canManage || busy[key] {
				return
			}
			busy[key] = true
			busyInd.Begin(kit.Tf("resources.external.busy_scanning", map[string]any{"Name": info.Name}))
			go func() {
				defer busyInd.End()
				client, err := core.GetIPCClient()
				if err == nil {
					_, err = client.IPCScanExternalResource(key)
				}
				appDo(app, func() {
					busy[key] = false
					if err != nil {
						status.SetText(" [red]●[-] " + kit.Tf("resources.external.scan_failed", map[string]any{"Error": err.Error()}))
						showManualHelp(key, err)
					} else {
						status.SetText(" [green]●[-] " + kit.Tf("resources.external.manual_recognized", map[string]any{"Name": info.Name}))
						load(false)
					}
				})
			}()
		})
		modalHost.RemovePage("external-manual-help")
		modalHost.AddPage("external-manual-help", modal, true, true)
		app.SetFocus(modal)
	}

	load = func(showBusy bool) {
		if showBusy {
			busyInd.Begin(kit.T("resources.external.busy_loading"))
		}
		go func() {
			defer func() {
				if showBusy {
					busyInd.End()
				}
			}()
			client, err := core.GetIPCClient()
			if err != nil {
				appDo(app, func() {
					status.SetText(" [red]●[-] " + kit.Tf("resources.ipc_failed", map[string]any{"Error": err.Error()}))
				})
				return
			}
			info, infoErr := client.IPCGetDaemonInfo()
			list, listErr := client.IPCCheckExternalResources()
			appDo(app, func() {
				canManage = infoErr == nil && info != nil && info.CanManageResources
				for _, key := range []string{"geoip", "geosite"} {
					saveButtons[key].SetDisabled(!canManage || busy[key])
					updateButtons[key].SetDisabled(!canManage || busy[key])
					scanButtons[key].SetDisabled(!canManage || busy[key])
					resetButtons[key].SetDisabled(!canManage || busy[key])
				}
				if listErr != nil {
					status.SetText(" [red]●[-] " + kit.Tf("resources.external.read_failed", map[string]any{"Error": listErr.Error()}))
					return
				}
				resources = map[string]core.ExternalResourceInfo{}
				for _, resource := range list {
					resources[resource.Key] = resource
					state := "[red]" + kit.T("resources.external.missing") + "[-]"
					if resource.Valid {
						state = "[green]" + kit.T("resources.external.available") + "[-] " + core.FormatSize(resource.Size)
					} else if resource.Exists {
						state = "[yellow]" + kit.T("resources.external.invalid") + "[-]"
					}
					if !resource.ModTime.IsZero() {
						state += "  [gray]" + kit.T("resources.external.last_updated") + "[-]" + resource.ModTime.Local().Format("2006-01-02 15:04:05")
					}
					if resource.LastError != "" {
						state += "\n[yellow]" + kit.T("resources.external.last_issue") + "[-]" + resource.LastError
					}
					if view := stateViews[resource.Key]; view != nil {
						view.SetText(state)
					}
					if view := pathViews[resource.Key]; view != nil {
						view.SetText("[gray]" + kit.T("resources.external.local_path") + "[-]" + resource.Path)
					}
					// Always hydrate a clean input, including the initially focused
					// GeoIP field. Only retain text when the user has an unsaved edit.
					if input := inputs[resource.Key]; input != nil && !dirtyURLs[resource.Key] {
						syncingURLs = true
						input.SetText(resource.URL)
						syncingURLs = false
					}
				}
			})
		}()
	}

	for _, key := range []string{"geoip", "geosite"} {
		key := key
		saveButtons[key].SetSelectedFunc(func() {
			if !canManage || busy[key] {
				return
			}
			busy[key] = true
			saveButtons[key].SetBusy(true)
			busyInd.Begin(kit.Tf("resources.external.busy_saving", map[string]any{"Name": key}))
			value := inputs[key].GetText()
			go func() {
				defer busyInd.End()
				defer saveButtons[key].SetBusy(false)
				client, err := core.GetIPCClient()
				if err == nil {
					err = client.IPCSetExternalResourceURL(key, value)
				}
				appDo(app, func() {
					busy[key] = false
					if err != nil {
						status.SetText(" [red]●[-] " + kit.Tf("resources.external.save_failed", map[string]any{"Error": err.Error()}))
					} else {
						status.SetText(" [green]●[-] " + kit.T("resources.external.saved"))
					}
					load(false)
				})
			}()
		})
		updateButtons[key].SetSelectedFunc(func() {
			if !canManage || busy[key] {
				return
			}
			busy[key] = true
			updateButtons[key].SetBusy(true)
			status.SetText(" [yellow]●[-] " + kit.Tf("resources.external.updating", map[string]any{"Name": key}))
			busyInd.Begin(kit.Tf("resources.external.busy_downloading", map[string]any{"Name": key}))
			go func() {
				defer busyInd.End()
				defer updateButtons[key].SetBusy(false)
				client, err := core.GetIPCClient()
				if err == nil {
					_, err = client.IPCUpdateExternalResource(key)
				}
				appDo(app, func() {
					busy[key] = false
					if err != nil {
						status.SetText(" [red]●[-] " + kit.Tf("resources.external.update_failed", map[string]any{"Error": err.Error()}))
						load(false)
						showManualHelp(key, err)
						return
					}
					status.SetText(" [green]●[-] " + kit.T("resources.external.updated"))
					load(false)
				})
			}()
		})
		scanButtons[key].SetSelectedFunc(func() {
			showManualHelp(key, fmt.Errorf("%s", kit.T("resources.external.manual_scan_hint")))
		})
		resetButtons[key].SetSelectedFunc(func() {
			if !canManage || busy[key] {
				return
			}
			defaultURL := core.DefaultGeoIPDownloadURL
			resourceName := "GeoIP"
			if key == "geosite" {
				defaultURL = core.DefaultGeoSiteDownloadURL
				resourceName = "GeoSite"
			}
			confirm := widget.NewModal().
				SetText(kit.Tf("resources.external.restore_confirm", map[string]any{"Name": resourceName})).
				AddButtons([]string{kit.T("resources.external.restore_default"), kit.T("common.cancel")})
			confirm.SetDoneFunc(func(index int, _ string) {
				modalHost.RemovePage("external-reset-url-confirm")
				app.SetFocus(inputs[key])
				if index != 0 {
					return
				}
				busy[key] = true
				resetButtons[key].SetBusy(true)
				busyInd.Begin(kit.Tf("resources.external.busy_saving", map[string]any{"Name": resourceName}))
				go func() {
					defer busyInd.End()
					defer resetButtons[key].SetBusy(false)
					client, err := core.GetIPCClient()
					if err == nil {
						err = client.IPCSetExternalResourceURL(key, defaultURL)
					}
					appDo(app, func() {
						busy[key] = false
						if err != nil {
							status.SetText(" [red]●[-] " + kit.Tf("resources.external.restore_failed", map[string]any{"Error": err.Error()}))
						} else {
							dirtyURLs[key] = false
							syncingURLs = true
							inputs[key].SetText(defaultURL)
							syncingURLs = false
							status.SetText(" [green]●[-] " + kit.Tf("resources.external.restored", map[string]any{"Name": resourceName}))
						}
						load(false)
					})
				}()
			})
			modalHost.RemovePage("external-reset-url-confirm")
			modalHost.AddPage("external-reset-url-confirm", confirm, true, true)
			app.SetFocus(confirm)
		})
	}
	refresh.SetSelectedFunc(func() { load(true) })
	statusBar := busyInd.Attach(tview.NewFlex().
		AddItem(status, 0, 1, false))
	root := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(content, 0, 1, true).AddItem(statusBar, 1, 0, false).AddItem(refresh, 1, 0, false)
	modalHost.AddPage("external-content", root, true, true)
	// modalHost is the primitive selected by the resource-page tab. Delegate
	// initial and restored focus to the first URL field so it is immediately
	// editable; tview otherwise leaves focus on Pages, which consumes no text.
	modalHost.Focus(func(_ tview.Primitive) { app.SetFocus(inputs["geoip"]) })
	load(false)
	return modalHost
}
