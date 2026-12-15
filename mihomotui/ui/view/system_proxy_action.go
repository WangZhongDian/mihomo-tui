package view

import (
	"fmt"

	"github.com/rivo/tview"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
	"mihomotui/mihomotui/ui/widget"
)

// ToggleSystemProxy 统一处理「系统代理」开关（首页网络设置卡片与设置页共用）：
//
//  1. 开启前检查本地代理端口是否在监听——内核没启动时注入代理，会让所有
//     走 http_proxy 的程序连接失败，所以先确认再让用户决定；
//  2. 幂等写入 shell 配置块；
//  3. 同步当前会话（systemctl --user set-environment / dbus-update-activation-environment），
//     让新开的终端与桌面应用无需 source 即可生效；
//  4. 保存本用户的 system_proxy 偏好，并提示当前终端如何立即生效。
//
// onDone 在流程结束（成功、失败或用户取消）后调用，调用方据此把控件
// 刷新回真实状态。pages 用于承载弹窗，必须是当前可见的 Pages 容器。
func ToggleSystemProxy(app *tview.Application, pages *tview.Pages, enable bool, onDone func()) {
	if app == nil || pages == nil {
		// 调用方通常已在按钮上进入忙碌态，必须回调一次收尾，否则转圈永远不停。
		if onDone != nil {
			onDone()
		}
		return
	}

	apply := func() {
		go func() {
			cfg := core.GlobalConfig()
			err := cfg.SetSystemProxyEnv(enable)
			if err == nil {
				// 会话注入是增强项：失败只告警，不回滚已写入的 shell 配置。
				if serr := core.SyncSystemProxySession(enable); serr != nil {
					core.Warnf("同步系统代理到当前会话失败: %v", serr)
				}
				if perr := core.SetSystemProxyPreference(enable); perr != nil {
					err = fmt.Errorf("%s: %w", kit.T("system_proxy.action.preference_save_failed"), perr)
				}
			}
			appDo(app, func() {
				if onDone != nil {
					onDone()
				}
				if err != nil {
					core.Warnf("系统代理设置失败: %v", err)
					// 错误链可能很长，交给 ShowNoticeWithLevel 决定提示条还是弹窗。
					widget.ShowNoticeWithLevel(widget.ToastLevelError, app, pages, kit.T("system_proxy.action.failed"), err.Error())
					return
				}
				// 开启/关闭本身是"一句话结论"，用提示条即可；紧随其后的
				// 操作指引（source / unset 命令）是多行内容，必须完整可读，
				// 仍用窗——截断成一行会给出残缺的命令。
				if enable {
					core.Infof("系统代理已开启")
					widget.ShowToast(widget.ToastLevelSuccess, kit.T("system_proxy.action.enabled"))
					widget.ShowAlertModal(app, pages, kit.T("system_proxy.action.enabled"), core.SystemProxySessionHint())
					return
				}
				core.Infof("系统代理已关闭")
				widget.ShowToast(widget.ToastLevelSuccess, kit.T("system_proxy.action.disabled"))
				widget.ShowAlertModal(app, pages, kit.T("system_proxy.action.disabled"), core.SystemProxyClearHint())
			})
		}()
	}

	if !enable {
		apply()
		return
	}

	// 开启前做端口自检：端口不通时注入只会让网络看起来"更坏"。
	cfg := core.GlobalConfig()
	httpPort, _ := core.SystemProxyPorts(cfg)
	go func() {
		alive := core.ProxyPortListening(httpPort)
		appDo(app, func() {
			if alive {
				apply()
				return
			}
			widget.ShowModal(app, pages, kit.T("system_proxy.action.port_not_listening"),
				kit.Tf("system_proxy.action.port_not_listening_message", map[string]any{"Port": httpPort}),
				[]string{kit.T("system_proxy.action.enable_anyway"), kit.T("common.cancel")}, func(buttonIndex int, _ string) {
					if buttonIndex == 0 {
						apply()
						return
					}
					if onDone != nil {
						onDone()
					}
				})
		})
	}()
}
