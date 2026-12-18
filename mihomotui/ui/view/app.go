package view

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/i18n"
	"mihomotui/mihomotui/ui/kit"
	"mihomotui/mihomotui/ui/widget"
)

var embeddedDaemonStarted bool

// Run 启动 TUI 应用主循环。
func Run(standalone bool) error {
	// 主题必须在任何 tview 组件创建之前应用：tview.Styles 只在
	// NewBox/NewButton/... 的构造函数里被读取，晚了就会留下一半默认色的控件。
	//
	// 先按真彩色装上，再探测终端实际色深：NewScreen 只解析 terminfo，
	// 不碰终端（Init 才操作），所以可以在这里安全地提前探测。
	// 8/16 色终端（典型是 Web 终端，TERM=xterm 只有 8 色）必须换成 ANSI
	// 调色板，否则十六进制色会被压成同一个 black，边框与背景无法区分。
	kit.ApplyTheme()
	applyDetectedColorDepth()
	if err := ensureDaemon(standalone); err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("startup.connect_error", map[string]any{"Error": err.Error()}))
		os.Exit(1)
	}
	if err := syncConfig(); err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("startup.sync_error", map[string]any{"Error": err.Error()}))
		os.Exit(1)
	}
	if changed, skipped, err := core.ReconcileSystemProxyEnvIfUsable(); err != nil {
		core.Warnf("系统代理环境变量对账失败: %v", err)
	} else if changed {
		if skipped {
			core.Infof("已按偏好清理系统代理环境变量注入")
		} else {
			core.Infof("已按偏好重建系统代理环境变量注入")
		}
	}

	// 鼠标悬停需要"移动上报"，因此不能关掉 tcell 的 MouseMotionEvents
	// （关了就没有任何悬停事件）。性能靠下面的节流解决：
	// 移动事件只更新状态，重绘由 60ms 窗口合并，不再逐事件整屏重画。
	app := tview.NewApplication().EnableMouse(true).EnablePaste(true)
	// 终端不支持备用屏幕时，tcell 的每帧清屏 + 全屏重绘会落在主屏幕的
	// 滚动缓冲里（而不是覆盖同一个备用缓冲区）。1Panel 这类 xterm.js Web
	// 终端会迅速填满滚动缓冲，随后插入「输出已截断，仅显示最后 N 行」的
	// 横幅：横幅把光标挤偏，下一帧从错误位置继续画，表现为画面突然被打乱。
	// 这里只做自检与日志提示，真正的兜底是 uiQueue 的限频（见 ui_queue.go）。
	if !kit.SupportsAltScreen() {
		core.Warnf("当前终端不支持备用屏幕（TERM=%s）：界面会按帧追加到滚动缓冲，建议改设为 TERM=xterm-256color", os.Getenv("TERM"))
	}
	// 按钮的悬停高亮 / 忙碌转圈需要一次重绘，而按钮自己拿不到 Application；
	// 这里把重绘入口注入进去（幂等，重复调用只覆盖同一个回调）。
	//
	// 必须走 appDo 而不是 app.QueueUpdateDraw：SetBusy 在点击回调（事件
	// 循环内）里就会触发重绘，而 QueueUpdateDraw 会阻塞等待事件循环——
	// 也就是等自己，界面会永久卡死（见 ui_queue.go）。
	widget.SetRedrawRequest(func() { appDo(app, func() {}) })
	// 结果提示条画在所有控件之上（右下角），不抢焦点、不吃事件。
	widget.InstallToast(app)
	// 指针从一个布局区域直接移到另一个区域时，原容器收不到后续移动事件，
	// 悬停高亮会留在原地。应用层拦截一次移动做兜底清理。
	widget.InstallHoverTracking(app)
	root := tview.NewPages()
	root.Focus(func(p tview.Primitive) { app.SetFocus(p) })
	var mainLayout tview.Primitive
	startMain := func() {
		i18n.SetLanguage(core.EffectiveLanguage())
		if mainLayout == nil {
			mainLayout = newMainLayout(app)
			root.AddPage("main", mainLayout, true, true)
		}
		app.SetFocus(root)
	}
	if core.NeedsLanguageSetup() {
		root.AddPage("language", newLanguageSetupPage(app, startMain), true, true)
	} else {
		startMain()
	}

	// 统一处理信号退出，避免终端停留在备用屏幕和鼠标上报状态。
	var (
		sigCh   = make(chan os.Signal, 1)
		sigStop = make(chan struct{})
	)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer func() {
		signal.Stop(sigCh)
		close(sigStop)
	}()
	go func() {
		select {
		case sig, ok := <-sigCh:
			if !ok {
				return
			}
			core.Infof("收到退出信号 %s，正在还原终端并退出", sig)
			app.Stop()
			time.AfterFunc(2*time.Second, func() {
				kit.TerminalRestore()
				os.Exit(0)
			})
		case <-sigStop:
		}
	}()

	err := app.SetRoot(root, true).Run()
	// 提示条的定时器与重绘回调都指向已停止的应用，退出时必须清掉，
	// 否则进程收尾期间还会往旧屏幕写内容。
	widget.ClearToast()
	kit.TerminalRestore()
	if embeddedDaemonStarted {
		if client, cerr := core.GetIPCClient(); cerr == nil {
			_ = client.IPCShutdownDaemon()
		}
	}
	return err
}

func newMainLayout(app *tview.Application) tview.Primitive {
	homePage, _ := NewDashboard(app)
	proxyPage := NewProxyPage(app)
	subPage := NewSubscriptionPage(app)
	poolPage := NewSubscriptionPoolPage(app)
	connPage := NewConnectionsPage(app)
	rulesPage := NewRulesPage(app)
	logsPage := NewLogsPage(app)
	resourcePage := NewResourcePage(app)
	settingsPage := NewSettingsPage(app)

	pages := tview.NewPages()
	pages.Focus(func(p tview.Primitive) { app.SetFocus(p) })
	pages.SetBackgroundColor(tview.Styles.PrimitiveBackgroundColor)
	pages.AddPage("home", homePage, true, true)
	pages.AddPage("proxy", proxyPage, true, false)
	pages.AddPage("subscription", subPage, true, false)
	pages.AddPage("subscription-pools", poolPage, true, false)
	pages.AddPage("connections", connPage, true, false)
	pages.AddPage("rules", rulesPage, true, false)
	pages.AddPage("logs", logsPage, true, false)
	pages.AddPage("resources", resourcePage, true, false)
	pages.AddPage("settings", settingsPage, true, false)

	pageMap := map[string]tview.Primitive{
		"home": homePage, "proxy": proxyPage, "subscription": subPage,
		"subscription-pools": poolPage, "connections": connPage,
		"rules": rulesPage, "logs": logsPage, "resources": resourcePage, "settings": settingsPage,
	}
	var currentPage string
	switchPage := func(page string) func() {
		return func() {
			if currentPage != "" && currentPage != page {
				if p, ok := pageMap[currentPage].(kit.Page); ok {
					p.Stop()
				}
				SetPageVisible(currentPage, false)
			}
			currentPage = page
			SetPageVisible(page, true)
			pages.SwitchToPage(page)
			if p, ok := pageMap[page].(kit.Shower); ok {
				p.OnShow()
			}
		}
	}

	navList := tview.NewList().
		AddItem(" "+i18n.T("nav.home"), "", 0, switchPage("home")).
		AddItem(" "+i18n.T("nav.proxy"), "", 0, switchPage("proxy")).
		AddItem(" "+i18n.T("nav.subscription"), "", 0, switchPage("subscription")).
		AddItem(" "+i18n.T("nav.pools"), "", 0, switchPage("subscription-pools")).
		AddItem(" "+i18n.T("nav.connections"), "", 0, switchPage("connections")).
		AddItem(" "+i18n.T("nav.rules"), "", 0, switchPage("rules")).
		AddItem(" "+i18n.T("nav.logs"), "", 0, switchPage("logs")).
		AddItem(" "+i18n.T("nav.resources"), "", 0, switchPage("resources")).
		AddItem(" "+i18n.T("nav.settings"), "", 0, switchPage("settings"))
	navList.SetBorder(true).SetTitle(" " + i18n.T("nav.menu") + " ").SetTitleAlign(tview.AlignCenter)
	// 导航选中项默认是"亮白底 + 深色字"，在深色界面上是一条刺眼的白条。
	// 改成与按钮焦点态同源的强调色填充，保持全界面统一。
	navList.SetSelectedStyle(tcell.StyleDefault.Background(kit.ColorAccent).Foreground(kit.OnColor(kit.ColorAccent)))
	navList.SetSelectedFocusOnly(false)
	navList.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyTab {
			app.SetFocus(pages)
			return nil
		}
		return event
	})

	mainLayout := tview.NewFlex().AddItem(navList, 22, 1, true).AddItem(pages, 0, 4, true)
	app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyEsc && app.GetFocus() != navList {
			app.SetFocus(navList)
			return nil
		}
		return event
	})
	app.SetFocus(navList)
	return mainLayout
}

func newLanguageSetupPage(app *tview.Application, done func()) tview.Primitive {
	if core.DetectSystemLanguage() == i18n.SimplifiedChinese {
		i18n.SetLanguage(i18n.SimplifiedChinese)
	} else {
		i18n.SetLanguage(i18n.English)
	}
	pages := tview.NewPages()
	pages.Focus(func(p tview.Primitive) { app.SetFocus(p) })
	status := tview.NewTextView().SetTextAlign(tview.AlignCenter).SetDynamicColors(true)
	form := widget.NewForm()
	selected := 0
	if i18n.Language() == i18n.English {
		selected = 1
	}
	form.AddDropDown(i18n.T("startup.select_language"), []string{"简体中文", "English"}, selected, nil).
		AddButton(i18n.T("common.confirm"), func() {
			index, _ := form.GetFormItem(0).(*tview.DropDown).GetCurrentOption()
			language := i18n.SimplifiedChinese
			if index == 1 {
				language = i18n.English
			}
			if err := core.SetLanguagePreference(language); err != nil {
				status.SetText("[red]" + kit.SanitizeDisplayText(i18n.Tf("startup.save_language_failed", map[string]any{"Error": err.Error()})) + "[-]")
				return
			}
			done()
		})
	form.SetBorder(true).SetTitle(" " + i18n.T("startup.language_prompt") + " ")
	layout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(nil, 0, 1, false).
		AddItem(form, 5, 0, true).
		AddItem(tview.NewTextView().SetText(i18n.T("startup.language_hint")).SetTextAlign(tview.AlignCenter), 2, 0, false).
		AddItem(status, 1, 0, false).
		AddItem(nil, 0, 1, false)
	centered := tview.NewFlex().AddItem(nil, 0, 1, false).AddItem(layout, 76, 0, true).AddItem(nil, 0, 1, false)
	pages.AddPage("language", centered, true, true)
	return pages
}

// syncConfig 从服务端同步配置到本地（保留本地路径字段，避免跨用户绝对路径污染）
func syncConfig() error {
	client, err := core.GetIPCClient()
	if err != nil {
		return fmt.Errorf("创建 IPC 客户端失败: %w", err)
	}
	cfg, err := client.IPCGetConfig()
	if err != nil {
		return fmt.Errorf("获取配置失败: %w", err)
	}
	local := core.GlobalConfig()
	localMihomoConfigPath := local.MihomoConfigPath
	localMihomoBinaryPath := local.MihomoBinaryPath
	localLogDir := local.LogDir
	core.SetGlobalConfig(*cfg)
	restored := core.GlobalConfig()
	restored.MihomoConfigPath = localMihomoConfigPath
	restored.MihomoBinaryPath = localMihomoBinaryPath
	restored.LogDir = localLogDir
	core.SetGlobalConfig(*restored)
	_ = core.InitLogger(restored.LogDir, restored.LogLevel)
	core.ResetMihomoAPI()
	return nil
}

// ensureDaemon 确保 IPC 服务端已启动；standalone 允许自动启动嵌入式服务端。
func ensureDaemon(standalone bool) error {
	if err := core.IPCProbeDaemon(); err == nil {
		core.Infof("已连接到独立服务端（分体模式）")
		return nil
	} else if core.IsIPCPermissionError(err) {
		return err
	}
	if !standalone {
		return fmt.Errorf("未检测到 IPC 服务端，请先运行: mihomo-tui server\n或添加 --standalone 参数启动一体模式")
	}
	execPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("获取可执行文件路径失败: %w", err)
	}
	args := []string{"server"}
	if customDir := core.GetCustomConfigDir(); customDir != "" {
		args = append(args, "-d", customDir)
	}
	cmd := exec.Command(execPath, args...)
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.Env = append(os.Environ(), "MIHOMO_TUI_LAUNCH_MODE=embedded")
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动服务端失败: %w", err)
	}
	if err := core.IPCWaitForDaemon(5 * time.Second); err != nil {
		return fmt.Errorf("等待服务端就绪失败: %w", err)
	}
	embeddedDaemonStarted = true
	core.Infof("已启动嵌入式服务端（一体模式）")
	return nil
}
