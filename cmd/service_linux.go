//go:build linux

package cmd

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"text/template"

	"mihomotui/mihomotui/core"
)

// installBinaryAtomically replaces target without truncating its current inode.
// This makes repeated installs safe even when a recently stopped systemd process
// still has the previous executable mapped in memory.
func installBinaryAtomically(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".mihomo-tui-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	completed := false
	defer func() {
		if !completed {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0755); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return err
	}
	completed = true
	// Best-effort directory sync makes the rename durable; unsupported filesystems
	// should not turn an otherwise successful install into a failure.
	if dir, err := os.Open(filepath.Dir(target)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

// InstallService 将当前程序安装为 systemd 系统服务。
// 需要 root 权限执行。
// 若安装前 mihomo 内核正在运行，安装完成后会尝试通过 IPC 恢复启动内核。
// 可通过环境变量 MIHOMO_TUI_KERNEL_WAS_RUNNING=0|1 覆盖探测结果
// （install.sh 在 stop 前设置，避免状态丢失）。
func InstallService() error {
	return InstallServiceWithKernelHint("")
}

// InstallServiceWithKernelHint 与 InstallService 相同，但允许 CLI 传入内核快照 hint。
func InstallServiceWithKernelHint(kernelHint string) error {
	// 1. 检查 root 权限
	if os.Geteuid() != 0 {
		return fmt.Errorf("%s", T("cli.error.service_root"))
	}

	// 2. 在 stop 之前快照内核是否在跑（服务停后内核会被 cgroup 一并杀掉）。
	kernelWasRunning := core.ResolveKernelWasRunning(kernelHint)
	if kernelWasRunning {
		core.Infof("安装前检测到 mihomo 内核正在运行，完成后将尝试恢复")
		fmt.Println(T("cli.service.kernel_running_before"))
	}

	// 3. 若服务正在运行，先停止内核与 TUN 路由（保留用户 shell 中的系统代理注入）
	if output, _ := exec.Command("systemctl", "is-active", "mihomo-tui").CombinedOutput(); strings.TrimSpace(string(output)) == "active" {
		core.Infof("检测到服务正在运行，先停止...")
		if output, err := exec.Command("systemctl", "stop", "mihomo-tui").CombinedOutput(); err != nil {
			return fmt.Errorf("%s", Tf("cli.error.service_stop_existing", map[string]any{"Error": err.Error(), "Output": string(output)}))
		}
		core.Infof("已停止现有服务")
		// 兜底清理 TUN 规则（ExecStop 可能未触发）。
		// 注意：这里刻意不清理系统代理环境变量——升级会把用户的系统代理抹掉。
		core.CleanupTUNRoutingOnly()
	}

	// 4. 确保 root daemon 的 IPC 授权组存在：mihomo-tui 仅允许读取状态，
	// mihomo-tui-operator 可以管理订阅；系统级操作仍由 daemon 的 peer credential 限制。
	if err := ensureIPCAuthorizationGroups(); err != nil {
		return err
	}
	if userName := os.Getenv("SUDO_USER"); userName != "" && userName != "root" {
		if err := AddIPCOperator(userName); err != nil {
			return err
		}
		fmt.Println(Tf("cli.service.sudo_group_verified", map[string]any{"User": userName}))
		fmt.Println(T("cli.service.sudo_group_relogin"))
		fmt.Println(T("cli.service.sudo_group_newgrp"))
	}

	// 5. 获取当前可执行文件路径
	execPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("%s", Tf("cli.error.service_exec_path", map[string]any{"Error": err.Error()}))
	}

	// 6. 确定目标安装路径
	targetPath := "/usr/local/bin/mihomo-tui"

	// 如果当前路径不是目标路径，则复制
	if execPath != targetPath {
		// 不能直接 O_TRUNC 覆盖目标文件：旧 daemon 即使尚未完全退出，
		// Linux 也会返回 ETXTBSY（text file busy）。同目录临时文件 + rename
		// 是原子替换，允许正在执行旧 inode 的进程自然退出。
		if err := installBinaryAtomically(execPath, targetPath); err != nil {
			return fmt.Errorf("%s", Tf("cli.error.service_copy_binary", map[string]any{"Path": targetPath, "Error": err.Error()}))
		}
		core.Infof("已原子替换可执行文件: %s", targetPath)
	}

	// 7. 以 root 用户运行服务
	runUser := "root"

	// 8. 生成 systemd unit 文件
	unitPath := "/etc/systemd/system/mihomo-tui.service"
	tmpl, err := template.New("unit").Parse(ServiceUnitTemplate)
	if err != nil {
		return fmt.Errorf("%s", Tf("cli.error.service_template", map[string]any{"Error": err.Error()}))
	}

	f, err := os.Create(unitPath)
	if err != nil {
		return fmt.Errorf("%s", Tf("cli.error.service_create_unit", map[string]any{"Path": unitPath, "Error": err.Error()}))
	}
	defer f.Close()

	data := struct {
		ExecPath string
		User     string
	}{
		ExecPath: targetPath,
		User:     runUser,
	}
	if err := tmpl.Execute(f, data); err != nil {
		return fmt.Errorf("%s", Tf("cli.error.service_render_unit", map[string]any{"Error": err.Error()}))
	}
	core.Infof("已写入服务文件: %s", unitPath)

	// 9. daemon-reload
	if output, err := exec.Command("systemctl", "daemon-reload").CombinedOutput(); err != nil {
		return fmt.Errorf("%s", Tf("cli.error.service_daemon_reload", map[string]any{"Error": err.Error(), "Output": string(output)}))
	}
	core.Infof("已执行 systemctl daemon-reload")

	// 10. enable 服务
	if output, err := exec.Command("systemctl", "enable", "mihomo-tui").CombinedOutput(); err != nil {
		return fmt.Errorf("%s", Tf("cli.error.service_enable", map[string]any{"Error": err.Error(), "Output": string(output)}))
	}
	core.Infof("已执行 systemctl enable mihomo-tui")

	// 11. 启动服务
	if output, err := exec.Command("systemctl", "start", "mihomo-tui").CombinedOutput(); err != nil {
		return fmt.Errorf("%s", Tf("cli.error.service_start", map[string]any{"Error": err.Error(), "Output": string(output)}))
	}
	core.Infof("已执行 systemctl start mihomo-tui")

	// 12. 若安装前内核在跑，等待 daemon 就绪后恢复启动内核。
	// 恢复失败不使安装整体失败：服务已可用，用户可稍后手动启动内核。
	if kernelWasRunning {
		if err := core.RestoreKernelIfNeeded(true); err != nil {
			core.Warnf("恢复 mihomo 内核失败: %v", err)
			fmt.Println(Tf("cli.service.restore_failed", map[string]any{"Error": err.Error()}))
			fmt.Println(T("cli.service.restore_failed_hint"))
		} else {
			fmt.Println(T("cli.service.restored"))
		}
	}

	fmt.Println(T("cli.service.install_success"))
	fmt.Println(Tf("cli.service.unit_file", map[string]any{"Path": unitPath}))
	fmt.Println(Tf("cli.service.run_user", map[string]any{"User": runUser}))
	fmt.Println(Tf("cli.service.exec_file", map[string]any{"Path": targetPath}))
	if kernelWasRunning {
		fmt.Println(T("cli.service.kernel_restore_note"))
	}
	fmt.Println("")
	fmt.Println(T("cli.service.manage_commands"))
	fmt.Println(T("cli.service.manage_start"))
	fmt.Println(T("cli.service.manage_stop"))
	fmt.Println(T("cli.service.manage_restart"))
	fmt.Println(T("cli.service.manage_status"))
	return nil
}

// ensureIPCAuthorizationGroups 创建 root daemon 使用的最小权限 IPC 授权组。
// mihomo-tui 组成员可读取不含敏感信息的状态；mihomo-tui-operator 组成员可管理订阅。
func ensureIPCAuthorizationGroups() error {
	for _, groupName := range []string{"mihomo-tui", "mihomo-tui-operator"} {
		if _, err := user.LookupGroup(groupName); err == nil {
			continue
		}
		if output, err := exec.Command("groupadd", "--system", groupName).CombinedOutput(); err != nil {
			// groupadd 可能与其他安装过程并发；再次查询确认即可。
			if _, lookupErr := user.LookupGroup(groupName); lookupErr == nil {
				continue
			}
			return fmt.Errorf("%s", Tf("cli.error.group_create", map[string]any{"Group": groupName, "Error": err.Error(), "Output": string(output)}))
		}
		core.Infof("已创建 IPC 授权组: %s", groupName)
	}
	return nil
}

// AddIPCReader 将指定用户加入只读 IPC 授权组。
func AddIPCReader(userName string) error {
	return addIPCUserToGroups(userName, "mihomo-tui")
}

// AddIPCOperator 将指定用户加入可管理订阅的 IPC 授权组。
func AddIPCOperator(userName string) error {
	return addIPCUserToGroups(userName, "mihomo-tui", "mihomo-tui-operator")
}

func addIPCUserToGroups(userName string, groups ...string) error {
	if userName == "" {
		return fmt.Errorf("%s", T("cli.error.user_required"))
	}
	if os.Geteuid() != 0 {
		return fmt.Errorf("%s", T("cli.error.group_root_required"))
	}
	if err := ensureIPCAuthorizationGroups(); err != nil {
		return err
	}
	if _, err := user.Lookup(userName); err != nil {
		return fmt.Errorf("%s", Tf("cli.error.user_not_found", map[string]any{"User": userName, "Error": err.Error()}))
	}
	if output, err := exec.Command("usermod", "-aG", strings.Join(groups, ","), userName).CombinedOutput(); err != nil {
		return fmt.Errorf("%s", Tf("cli.error.group_add_failed", map[string]any{"User": userName, "Error": err.Error(), "Output": string(output)}))
	}
	if err := verifyIPCGroupMembership(userName, groups...); err != nil {
		return err
	}
	core.Infof("已授予 IPC 权限: user=%s groups=%s", userName, strings.Join(groups, ","))
	return nil
}

// verifyIPCGroupMembership 确认组数据库已经写入。usermod 返回 0 但 NSS/组数据库未更新时，
// 不能继续向用户报告“授权成功”，否则后续排查会非常困难。
func verifyIPCGroupMembership(userName string, groups ...string) error {
	output, err := exec.Command("id", "-nG", userName).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s", Tf("cli.error.group_verify_failed", map[string]any{"User": userName, "Error": err.Error(), "Output": string(output)}))
	}
	memberships := make(map[string]bool)
	for _, name := range strings.Fields(string(output)) {
		memberships[name] = true
	}
	for _, groupName := range groups {
		if !memberships[groupName] {
			return fmt.Errorf("%s", Tf("cli.error.group_membership_missing", map[string]any{"User": userName, "Groups": groupName}))
		}
	}
	return nil
}

// IPCOperatorGroupGID 返回操作组 GID，用于诊断和测试。
func IPCOperatorGroupGID() (int, error) {
	group, err := user.LookupGroup("mihomo-tui-operator")
	if err != nil {
		return 0, err
	}
	gid, err := strconv.Atoi(group.Gid)
	if err != nil {
		return 0, err
	}
	return gid, nil
}

// UninstallService 卸载 systemd 系统服务
// 需要 root 权限执行
func UninstallService() error {
	// 1. 检查 root 权限
	if os.Geteuid() != 0 {
		return fmt.Errorf("%s", T("cli.error.uninstall_root"))
	}

	unitPath := "/etc/systemd/system/mihomo-tui.service"
	binPath := "/usr/local/bin/mihomo-tui"

	// 2. 若服务正在运行，先停止并清理环境
	if output, _ := exec.Command("systemctl", "is-active", "mihomo-tui").CombinedOutput(); strings.TrimSpace(string(output)) == "active" {
		core.Infof("检测到服务正在运行，先停止...")
		if output, err := exec.Command("systemctl", "stop", "mihomo-tui").CombinedOutput(); err != nil {
			return fmt.Errorf("%s", Tf("cli.error.uninstall_stop_existing", map[string]any{"Error": err.Error(), "Output": string(output)}))
		}
		core.Infof("已停止服务")
	}
	// 手动清理环境（systemd stop 已触发 ExecStop 的 TUN 清理，这里补做一次兜底）。
	// 卸载是显式移除产品的动作，因此连同用户 shell 中的系统代理注入一起清理。
	core.CleanupEnvironment()

	// 3. disable 服务
	if _, err := os.Stat(unitPath); err == nil {
		if output, err := exec.Command("systemctl", "disable", "mihomo-tui").CombinedOutput(); err != nil {
			return fmt.Errorf("%s", Tf("cli.error.uninstall_disable", map[string]any{"Error": err.Error(), "Output": string(output)}))
		}
		core.Infof("已执行 systemctl disable mihomo-tui")
	}

	// 4. 删除服务文件
	if _, err := os.Stat(unitPath); err == nil {
		if err := os.Remove(unitPath); err != nil {
			return fmt.Errorf("%s", Tf("cli.error.uninstall_remove_unit", map[string]any{"Path": unitPath, "Error": err.Error()}))
		}
		core.Infof("已删除服务文件: %s", unitPath)
	}

	// 5. 删除可执行文件
	if _, err := os.Stat(binPath); err == nil {
		if err := os.Remove(binPath); err != nil {
			return fmt.Errorf("%s", Tf("cli.error.uninstall_remove_binary", map[string]any{"Path": binPath, "Error": err.Error()}))
		}
		core.Infof("已删除可执行文件: %s", binPath)
	}

	// 6. daemon-reload
	if output, err := exec.Command("systemctl", "daemon-reload").CombinedOutput(); err != nil {
		return fmt.Errorf("%s", Tf("cli.error.service_daemon_reload", map[string]any{"Error": err.Error(), "Output": string(output)}))
	}
	core.Infof("已执行 systemctl daemon-reload")

	fmt.Println(T("cli.ok.uninstall_success"))
	return nil
}
