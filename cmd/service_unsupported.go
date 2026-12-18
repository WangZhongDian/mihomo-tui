//go:build !linux

package cmd

import "fmt"

// InstallService 非 Linux 平台不支持安装 systemd 服务
func InstallService() error {
	return fmt.Errorf("%s", T("cli.error.unsupported_install_service"))
}

// InstallServiceWithKernelHint 非 Linux 平台不支持安装 systemd 服务
func InstallServiceWithKernelHint(string) error {
	return fmt.Errorf("%s", T("cli.error.unsupported_install_service"))
}

// UninstallService 非 Linux 平台不支持卸载 systemd 服务
func UninstallService() error {
	return fmt.Errorf("%s", T("cli.error.unsupported_uninstall"))
}

// AddIPCOperator 非 Linux 平台不支持 root daemon 的 Unix 组授权。
func AddIPCOperator(string) error {
	return fmt.Errorf("%s", T("cli.error.unsupported_grant_operator"))
}
