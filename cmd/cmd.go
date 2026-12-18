package cmd

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"

	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/view"
)

// Version 通过 core.Version 统一维护

// RunTUI 启动 TUI 客户端
func RunTUI(dir string, standalone bool) {
	if dir != "" {
		core.SetCustomConfigDir(dir)
	}
	if err := view.Run(standalone); err != nil {
		fmt.Fprintln(os.Stderr, Tf("cli.error.tui_failed", map[string]any{"Error": err.Error()}))
		os.Exit(1)
	}
}

// RunServer 启动 IPC 服务
func RunServer(args []string, globalDir string) {
	serverFlags := newLocalizedFlagSet("server", flag.ContinueOnError)
	serverDir := serverFlags.String("d", "", T("cli.usage.flag.d"))
	usage := func() { printCommandUsage(T("cli.usage.server_usage")) }
	if code, done := flagParseExit(serverFlags.Parse(args), usage); done {
		os.Exit(code)
	}

	if *serverDir != "" {
		core.SetCustomConfigDir(*serverDir)
	} else if globalDir != "" {
		core.SetCustomConfigDir(globalDir)
	}

	if err := core.RunDaemon(); err != nil {
		if errors.Is(err, http.ErrServerClosed) {
			return
		}
		fmt.Fprintln(os.Stderr, Tf("cli.error.server_failed", map[string]any{"Error": err.Error()}))
		os.Exit(1)
	}
}

// RunInstallService 安装 systemd 服务。
// args 可含 --kernel-was-running=true|false，供 install.sh 在 stop 前传入快照。
func RunInstallService(dir string, args []string) {
	if dir != "" {
		core.SetCustomConfigDir(dir)
	}
	fs := newLocalizedFlagSet("install_service", flag.ContinueOnError)
	kernelHint := fs.String("kernel-was-running", "", T("cli.usage.flag_default_kernel_hint"))
	usage := func() { printCommandUsage(T("cli.usage.install_service_usage")) }
	if code, done := flagParseExit(fs.Parse(args), usage); done {
		os.Exit(code)
	}
	if err := InstallServiceWithKernelHint(*kernelHint); err != nil {
		fmt.Fprintln(os.Stderr, Tf("cli.error.install_service_failed", map[string]any{"Error": err.Error()}))
		os.Exit(1)
	}
}

// RunGrantOperator 将指定用户加入 root daemon 的订阅管理授权组。
func RunGrantOperator(userName string) {
	if err := AddIPCOperator(userName); err != nil {
		fmt.Fprintln(os.Stderr, Tf("cli.error.grant_operator_failed", map[string]any{"Error": err.Error()}))
		os.Exit(1)
	}
	fmt.Println(Tf("cli.ok.grant_operator_success", map[string]any{"User": userName}))
	fmt.Println(T("cli.ok.grant_operator_relogin"))
	fmt.Println(T("cli.ok.grant_operator_newgrp"))
}

// RunUninstallService 卸载 systemd 服务
func RunUninstallService() {
	if err := UninstallService(); err != nil {
		fmt.Fprintln(os.Stderr, Tf("cli.error.uninstall_failed", map[string]any{"Error": err.Error()}))
		os.Exit(1)
	}
}

// RunDoctor 输出系统代理注入的逐项诊断，帮助定位"开了但没生效"。
// 只读：不修改任何文件或环境变量。
func RunDoctor() {
	diag := core.DiagnoseSystemProxy()
	fmt.Println(T("cli.doctor.title"))
	fmt.Println()
	fmt.Println(Tf("cli.doctor.config_dir", map[string]any{"Dir": diag.ConfigDir}))
	fmt.Println(Tf("cli.doctor.current_user", map[string]any{"UID": os.Geteuid(), "Home": core.SystemProxyTargetHomeForDisplay()}))
	if sudoUser := os.Getenv("SUDO_USER"); sudoUser != "" {
		fmt.Println(Tf("cli.doctor.sudo_user", map[string]any{"User": sudoUser}))
	}
	prefState := T("common.disabled")
	if diag.PreferenceEnabled {
		prefState = T("common.enabled")
	}
	fmt.Println(Tf("cli.doctor.preference", map[string]any{"State": prefState}))
	fmt.Println(Tf("cli.doctor.ports", map[string]any{"HTTP": diag.HTTPPort, "Socks": diag.SocksPort}))
	listenState := T("cli.doctor.listening_no")
	if diag.PortListening {
		listenState = T("cli.doctor.listening_yes")
	}
	fmt.Println(Tf("cli.doctor.listening", map[string]any{"State": listenState}))
	fmt.Println()
	fmt.Println(T("cli.doctor.shell_files"))
	for _, f := range diag.ShellFiles {
		state := T("cli.doctor.shell_state.none")
		switch {
		case !f.Exists:
			state = T("cli.doctor.shell_state.missing")
		case f.HasBlk && f.HasHTTP:
			state = T("cli.doctor.shell_state.matched")
		case f.HasBlk:
			state = T("cli.doctor.shell_state.mismatch")
		}
		marker := " "
		if f.LoginEntry {
			marker = "*"
		}
		fmt.Printf("  %s %-40s %s\n", marker, f.Path, state)
	}
	fmt.Println(T("cli.doctor.login_entry_note"))
	if diag.UnitExecStop != "" {
		fmt.Println()
		fmt.Println(Tf("cli.doctor.unit_exec_stop", map[string]any{"Line": diag.UnitExecStop}))
	}
	fmt.Println()
	fmt.Println(T("cli.doctor.session_vars"))
	for _, v := range diag.SessionVars {
		if v.Set {
			fmt.Printf("  %-12s = %s\n", v.Name, v.Value)
		} else {
			fmt.Printf("  %-12s = %s\n", v.Name, T("cli.doctor.session_var_unset"))
		}
	}
	if len(diag.Notes) > 0 {
		fmt.Println()
		fmt.Println(T("cli.doctor.notes"))
		for _, note := range diag.Notes {
			fmt.Println("  ! " + note)
		}
	}
}

// RunUnsetShellEnv 输出一段 shell 代码，用于清除当前终端里残留的代理环境变量。
//
// 为什么需要它：进程无法修改其他已运行 shell 的环境变量（Unix 限制），
// 而注入块被删除后 `source ~/.bashrc` 也不会 unset 已有变量。
// 这里的做法是把 unset 语句打印出来，由用户的 shell 自己 eval 执行。
//
// 用法: eval "$(mihomo-tui unsetshell)"
func RunUnsetShellEnv() {
	fmt.Println(T("cli.unsetshell.usage_comment"))
	fmt.Println("unset http_proxy https_proxy HTTP_PROXY HTTPS_PROXY ALL_PROXY all_proxy")
	fmt.Println(T("cli.unsetshell.keep_note"))
}

// RunVersion 输出版本信息
func RunVersion() {
	fmt.Println(Tf("cli.version", map[string]any{"Version": core.Version}))
}

// RunTUNDiagnose 输出 TUN 路由修复的 dry-run 计划，不会修改系统网络。
func RunTUNDiagnose() {
	commands, err := core.DescribeTUNRouting()
	if err != nil {
		fmt.Fprintln(os.Stderr, Tf("cli.error.tun_diagnose_failed", map[string]any{"Error": err.Error()}))
		os.Exit(1)
	}
	fmt.Println(T("cli.tun_diagnose.title"))
	for _, command := range commands {
		fmt.Println("  " + command)
	}
}

// RunTUNDebug 输出 TUN 预检和拟执行命令；只有 --apply 才会真实修改网络状态。
func RunTUNDebug(dir string, args []string) {
	flags := newLocalizedFlagSet("tun_debug", flag.ContinueOnError)
	apply := flags.Bool("apply", false, T("cli.usage.flag_default_apply"))
	usage := func() { printCommandUsage(T("cli.usage.tun_debug_usage")) }
	if code, done := flagParseExit(flags.Parse(args), usage); done {
		os.Exit(code)
	}
	if *apply && os.Geteuid() != 0 {
		fmt.Println(T("cli.error.tun_debug_root"))
		os.Exit(1)
	}
	if *apply {
		if dir != "" {
			core.SetCustomConfigDir(dir)
		} else if core.GetCustomConfigDir() == "" {
			core.SetCustomConfigDir("/var/lib/mihomo-tui")
		}
	}
	if err := core.InitConsoleLogger(os.Stdout, "debug"); err != nil {
		fmt.Println(Tf("cli.error.tun_debug_logger", map[string]any{"Error": err.Error()}))
		os.Exit(1)
	}
	if *apply {
		fmt.Println(T("cli.tun_debug.title_apply"))
	} else {
		fmt.Println(T("cli.tun_debug.title_readonly"))
	}
	if err := core.DebugTUNRouting(os.Stdout, *apply); err != nil {
		fmt.Println(Tf("cli.error.tun_debug_failed", map[string]any{"Error": err.Error()}))
		os.Exit(1)
	}
	if *apply {
		fmt.Println(T("cli.ok.tun_debug_applied"))
	}
}

// RunCleanup 清理环境。默认同时清理系统代理环境变量和 TUN 路由规则；
// --tun-only 只清理 TUN 路由规则（systemd ExecStop 使用，不动用户 shell 配置）。
func RunCleanup(args []string) {
	fs := newLocalizedFlagSet("cleanup", flag.ContinueOnError)
	tunOnly := fs.Bool("tun-only", false, T("cli.usage.flag_default_tun_only"))
	usage := func() { printCommandUsage(T("cli.usage.cleanup_usage")) }
	if code, done := flagParseExit(fs.Parse(args), usage); done {
		os.Exit(code)
	}

	if os.Geteuid() == 0 && core.GetCustomConfigDir() == "" {
		core.SetCustomConfigDir("/var/lib/mihomo-tui")
	}
	if *tunOnly {
		core.CleanupTUNRoutingOnly()
		fmt.Println(T("cli.ok.cleanup_tun_only"))
		return
	}
	core.CleanupEnvironment()
	fmt.Println(T("cli.ok.cleanup_all"))
}

// RunSubscriptionImport 从 URL、文件或 stdin 导入订阅正文；不会执行用户提供的 shell 命令。
func RunSubscriptionImport(args []string, globalDir string) {
	fs := newLocalizedFlagSet("subscription import", flag.ContinueOnError)
	name := fs.String("name", "", T("cli.usage.flag_default_sub_name"))
	urlValue := fs.String("url", "", T("cli.usage.flag_default_sub_url"))
	fileValue := fs.String("file", "", T("cli.usage.flag_default_sub_file"))
	stdin := fs.Bool("stdin", false, T("cli.usage.flag_default_sub_stdin"))
	useProxy := fs.Bool("via-local-proxy", false, T("cli.usage.flag_default_sub_proxy"))
	usage := func() { printCommandUsage(T("cli.usage.subscription.usage")) }
	if code, done := flagParseExit(fs.Parse(args), usage); done {
		os.Exit(code)
	}
	if globalDir != "" {
		core.SetCustomConfigDir(globalDir)
	}
	if (*urlValue != "" && (*fileValue != "" || *stdin)) || (*fileValue != "" && *stdin) || (*urlValue == "" && *fileValue == "" && !*stdin) {
		fmt.Fprintln(os.Stderr, T("cli.error.subscription_source_required"))
		os.Exit(2)
	}
	client, err := core.GetIPCClient()
	if err != nil {
		fmt.Fprintln(os.Stderr, Tf("cli.error.ipc_connect", map[string]any{"Error": err.Error()}))
		os.Exit(1)
	}
	if *urlValue != "" {
		err = client.IPCImportSubscriptionWithRequest(core.SubscriptionImportRequest{Name: *name, URL: *urlValue, SourceType: core.SubscriptionSourceURL, UseLocalProxy: *useProxy})
	} else {
		var data []byte
		if *stdin {
			data, err = io.ReadAll(os.Stdin)
		} else {
			data, err = os.ReadFile(*fileValue)
		}
		if err == nil {
			source := *fileValue
			if *stdin {
				source = "stdin"
			}
			err = client.IPCImportSubscriptionContent(*name, source, core.SubscriptionSourceFile, string(data), false)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, Tf("cli.error.import_failed", map[string]any{"Error": err.Error()}))
		os.Exit(1)
	}
	fmt.Println(T("cli.ok.import_success"))
}

// ipcClientOrExit 连接已运行的 IPC 守护进程；失败时打印提示并退出。
func ipcClientOrExit() *core.IPCClient {
	if err := core.IPCProbeDaemon(); err != nil {
		if core.IsIPCPermissionError(err) {
			fmt.Fprintln(os.Stderr, Tf("cli.error.ipc_connect", map[string]any{"Error": err.Error()}))
		} else {
			fmt.Fprintln(os.Stderr, Tf("cli.error.ipc_connect_hint", map[string]any{"Error": err.Error()}))
		}
		os.Exit(1)
	}
	client, err := core.GetIPCClient()
	if err != nil {
		fmt.Fprintln(os.Stderr, Tf("cli.error.ipc_connect", map[string]any{"Error": err.Error()}))
		os.Exit(1)
	}
	return client
}

func printMihomoStatus(status *core.MihomoStatusResponse) {
	if status == nil {
		fmt.Println(T("cli.status.unknown"))
		return
	}
	if status.Running {
		fmt.Println(T("cli.status.running"))
		if status.PID > 0 {
			fmt.Println(Tf("cli.status.pid", map[string]any{"PID": status.PID}))
		}
		if status.RunningVersion != "" {
			fmt.Println(Tf("cli.status.version", map[string]any{"Version": status.RunningVersion}))
		}
		if status.VersionAt != "" {
			fmt.Println(Tf("cli.status.version_at", map[string]any{"Time": status.VersionAt}))
		}
		return
	}
	fmt.Println(T("cli.status.stopped"))
}

// MihomoActionMode 标识 start/stop/restart 要控制的对象。
type MihomoActionMode string

const (
	MihomoModeKernel MihomoActionMode = "kernel"
	MihomoModeSystem MihomoActionMode = "system"
	MihomoModeTUN    MihomoActionMode = "tun"
)

// ParseMihomoActionModes 解析 start/stop/restart 的 --kernel/--system/--tun 选项。
// 未指定任何选项时默认只控制内核（保持历史行为）。
func ParseMihomoActionModes(args []string) ([]MihomoActionMode, error) {
	var kernel, system, tun bool
	for _, arg := range args {
		switch arg {
		case "--kernel", "-kernel":
			kernel = true
		case "--system", "-system":
			system = true
		case "--tun", "-tun":
			tun = true
		default:
			return nil, fmt.Errorf("%s", Tf("cli.error.unknown_argument", map[string]any{"Arg": arg}))
		}
	}
	if !kernel && !system && !tun {
		return []MihomoActionMode{MihomoModeKernel}, nil
	}
	modes := make([]MihomoActionMode, 0, 3)
	if kernel {
		modes = append(modes, MihomoModeKernel)
	}
	if system {
		modes = append(modes, MihomoModeSystem)
	}
	if tun {
		modes = append(modes, MihomoModeTUN)
	}
	return modes, nil
}

// RunMihomoAction 执行 start/stop/restart，并按 --kernel/--system/--tun 组合控制对应对象。
func RunMihomoAction(action string, args []string) {
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			printCommandUsage(Tf("cli.usage.action_usage", map[string]any{"Action": action}))
			return
		}
	}
	modes, err := ParseMihomoActionModes(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		printCommandUsage(Tf("cli.usage.action_usage", map[string]any{"Action": action}))
		os.Exit(2)
	}
	// 控制内核或 TUN 时先检查 IPC 连接：没有守护进程时不要先去改本机 shell 状态，
	// 与历史 start/stop/restart 的失败行为保持一致（守护进程不可用则整体失败）。
	if containsMihomoMode(modes, MihomoModeKernel) || containsMihomoMode(modes, MihomoModeTUN) {
		_ = ipcClientOrExit()
	}
	switch action {
	case "start":
		for _, mode := range modes {
			runMihomoStartMode(mode)
		}
	case "stop":
		for _, mode := range modes {
			runMihomoStopMode(mode)
		}
	case "restart":
		for _, mode := range modes {
			runMihomoRestartMode(mode)
		}
	}
}

func containsMihomoMode(modes []MihomoActionMode, want MihomoActionMode) bool {
	for _, mode := range modes {
		if mode == want {
			return true
		}
	}
	return false
}

func runMihomoStartMode(mode MihomoActionMode) {
	switch mode {
	case MihomoModeKernel:
		runMihomoStartKernel()
	case MihomoModeSystem:
		runSystemProxyEnable()
	case MihomoModeTUN:
		runTunEnable()
	}
}

func runMihomoStopMode(mode MihomoActionMode) {
	switch mode {
	case MihomoModeKernel:
		runMihomoStopKernel()
	case MihomoModeSystem:
		runSystemProxyDisable()
	case MihomoModeTUN:
		runTunDisable()
	}
}

func runMihomoRestartMode(mode MihomoActionMode) {
	switch mode {
	case MihomoModeKernel:
		runMihomoRestartKernel()
	case MihomoModeSystem:
		runSystemProxyEnable()
	case MihomoModeTUN:
		runTunRestart()
	}
}

// runMihomoStartKernel 通过 IPC 启动 mihomo 内核。
// root 守护进程下该操作需要 root 权限（与 TUI/IPC 鉴权一致）。
func runMihomoStartKernel() {
	client := ipcClientOrExit()
	if err := client.IPCStartMihomo(); err != nil {
		fmt.Fprintln(os.Stderr, Tf("cli.error.kernel_start_failed", map[string]any{"Error": err.Error()}))
		if core.IsIPCPermissionError(err) {
			fmt.Fprintln(os.Stderr, T("cli.error.root_hint_start"))
		}
		os.Exit(1)
	}
	fmt.Println(T("cli.ok.kernel_started"))
	// 内核起来后端口已监听，按偏好对账：偏好为开启时补齐注入块。
	// 端口尚未就绪时 ReconcileSystemProxyEnvIfUsable 会跳过，避免注入死端口。
	if _, skipped, rerr := core.ReconcileSystemProxyEnvIfUsable(); rerr != nil {
		core.Warnf("启动后对账系统代理环境变量失败: %v", rerr)
	} else if skipped {
		fmt.Println(T("cli.warn.system_proxy_reconcile_start"))
	}
	if status, err := client.IPCGetMihomoStatus(); err == nil {
		printMihomoStatus(status)
	}
}

// runMihomoStopKernel 通过 IPC 停止 mihomo 内核。
// 停内核后代理端口不再监听，因此同步关闭系统代理，避免新开终端拿到指向死端口的变量。
func runMihomoStopKernel() {
	client := ipcClientOrExit()
	if err := client.IPCStopMihomo(); err != nil {
		fmt.Fprintln(os.Stderr, Tf("cli.error.kernel_stop_failed", map[string]any{"Error": err.Error()}))
		if core.IsIPCPermissionError(err) {
			fmt.Fprintln(os.Stderr, T("cli.error.root_hint_stop"))
		}
		os.Exit(1)
	}
	fmt.Println(T("cli.ok.kernel_stopped"))

	// 系统代理是本用户的本地偏好，必须在客户端（而非 root daemon）侧关闭。
	disabled, derr := core.DisableSystemProxyOnKernelStop()
	if derr != nil {
		fmt.Fprintln(os.Stderr, Tf("cli.error.system_proxy_auto_disable", map[string]any{"Error": derr.Error()}))
		fmt.Fprintln(os.Stderr, T("cli.error.system_proxy_manual_disable"))
	} else if disabled {
		fmt.Println(T("cli.ok.system_proxy_auto_disabled"))
		fmt.Println(core.SystemProxyClearHint())
	}
}

// runMihomoRestartKernel 通过 IPC 重启 mihomo 内核；若当前未运行则直接启动。
func runMihomoRestartKernel() {
	client := ipcClientOrExit()
	if err := client.IPCRestartMihomo(); err != nil {
		fmt.Fprintln(os.Stderr, Tf("cli.error.kernel_restart_failed", map[string]any{"Error": err.Error()}))
		if core.IsIPCPermissionError(err) {
			fmt.Fprintln(os.Stderr, T("cli.error.root_hint_restart"))
		}
		os.Exit(1)
	}
	fmt.Println(T("cli.ok.kernel_restarted"))
	// 内核重启后端口重新监听，按偏好对账一次：若此前因停内核被关闭则保持关闭，
	// 若仍开启则确保注入块端口与当前配置一致。端口未就绪时自动跳过。
	if _, skipped, rerr := core.ReconcileSystemProxyEnvIfUsable(); rerr != nil {
		core.Warnf("重启后对账系统代理环境变量失败: %v", rerr)
	} else if skipped {
		fmt.Println(T("cli.warn.system_proxy_reconcile_restart"))
	}
	if status, err := client.IPCGetMihomoStatus(); err == nil {
		printMihomoStatus(status)
	}
}

// runSystemProxyEnable 开启当前用户的系统代理：写入 shell 注入块、同步会话并保存偏好。
// 端口参数优先取 daemon 配置（root daemon 下的内核端口在服务端设置里），
// 取不到时回退到本地缓存配置。
func runSystemProxyEnable() {
	cfg := core.GlobalConfig()
	if client, err := core.GetIPCClient(); err == nil {
		if serverCfg, err := client.IPCGetConfig(); err == nil && serverCfg != nil {
			cfg = serverCfg
		}
	}
	httpPort, _ := core.SystemProxyPorts(cfg)
	if !core.ProxyPortListening(httpPort) {
		fmt.Println(Tf("cli.warn.system_proxy_port_not_listening", map[string]any{"Port": httpPort}))
	}
	if err := cfg.SetSystemProxyEnv(true); err != nil {
		fmt.Fprintln(os.Stderr, Tf("cli.error.mode_system_failed", map[string]any{"Error": err.Error()}))
		os.Exit(1)
	}
	if err := core.ApplySystemProxyToSession(cfg); err != nil {
		core.Warnf("同步系统代理到当前会话失败: %v", err)
	}
	if err := core.SetSystemProxyPreference(true); err != nil {
		fmt.Fprintln(os.Stderr, Tf("cli.error.mode_system_proxy_save_failed", map[string]any{"Error": err.Error()}))
		os.Exit(1)
	}
	fmt.Println(T("cli.ok.system_proxy_enabled"))
	fmt.Println(core.SystemProxySessionHint())
}

// runSystemProxyDisable 关闭当前用户的系统代理：清理 shell 注入块、会话与偏好。
func runSystemProxyDisable() {
	cfg := core.GlobalConfig()
	if err := cfg.SetSystemProxyEnv(false); err != nil {
		fmt.Fprintln(os.Stderr, Tf("cli.error.mode_system_failed", map[string]any{"Error": err.Error()}))
		os.Exit(1)
	}
	if err := core.SyncSystemProxySession(false); err != nil {
		core.Warnf("清理系统代理会话变量失败: %v", err)
	}
	if err := core.SetSystemProxyPreference(false); err != nil {
		fmt.Fprintln(os.Stderr, Tf("cli.error.mode_system_proxy_save_failed", map[string]any{"Error": err.Error()}))
		os.Exit(1)
	}
	fmt.Println(T("cli.ok.system_proxy_disabled"))
	fmt.Println(core.SystemProxyClearHint())
}

// setTunConfigEnabled 提交 system.tun 配置并检查运行时应用结果。
func setTunConfigEnabled(enable bool) {
	if enable {
		if client, err := core.GetIPCClient(); err == nil {
			if info, infoErr := client.IPCGetDaemonInfo(); infoErr == nil && info != nil && !info.IsRoot {
				fmt.Fprintln(os.Stderr, T("cli.error.tun_requires_root"))
				os.Exit(1)
			}
		}
	}
	resp, err := core.MutateServerConfig(func(cfg *core.Config) {
		cfg.System.TUN = enable
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, Tf("cli.error.mode_tun_failed", map[string]any{"Error": err.Error()}))
		os.Exit(1)
	}
	if resp != nil && !resp.Applied {
		reason := resp.ApplyError
		if reason == "" {
			reason = resp.ApplyStage
		}
		fmt.Fprintln(os.Stderr, Tf("cli.error.mode_tun_apply_failed", map[string]any{"Reason": reason}))
		os.Exit(1)
	}
}

func runTunEnable() {
	setTunConfigEnabled(true)
	fmt.Println(T("cli.ok.tun_enabled"))
}

func runTunDisable() {
	setTunConfigEnabled(false)
	fmt.Println(T("cli.ok.tun_disabled"))
}

// runTunRestart 重新应用 TUN 模式：先停内核再按当前配置启动（内核启动前会
// 重新生成 mihomo 配置并在需要时重建 TUN 路由），比只提交 config 更可靠。
func runTunRestart() {
	client := ipcClientOrExit()
	if info, err := client.IPCGetDaemonInfo(); err == nil && info != nil && !info.IsRoot {
		fmt.Fprintln(os.Stderr, T("cli.error.tun_requires_root"))
		os.Exit(1)
	}
	if err := client.IPCRestartMihomo(); err != nil {
		fmt.Fprintln(os.Stderr, Tf("cli.error.kernel_restart_failed", map[string]any{"Error": err.Error()}))
		os.Exit(1)
	}
	if status, err := client.IPCGetMihomoStatus(); err == nil {
		printMihomoStatus(status)
	}
	fmt.Println(T("cli.ok.tun_restarted"))
}

// RunMihomoStatus 查询 mihomo 内核运行状态。
func RunMihomoStatus() {
	client := ipcClientOrExit()
	status, err := client.IPCGetMihomoStatus()
	if err != nil {
		fmt.Fprintln(os.Stderr, Tf("cli.error.kernel_status_failed", map[string]any{"Error": err.Error()}))
		os.Exit(1)
	}
	printMihomoStatus(status)
	if status != nil && !status.Running {
		os.Exit(3)
	}
}
