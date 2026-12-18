package cmd

import (
	"fmt"
	"os"

	"mihomotui/mihomotui/i18n"
)

// PrintUsage 输出本地化的命令帮助。
func PrintUsage() {
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.title"))
	fmt.Fprintln(os.Stderr, "")
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.usage"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd.tui"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd.server"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd.start"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd.stop"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd.restart"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd.status"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd.subscription"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd.install_service"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd.install_service_desc"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd.uninstall"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd.grant_operator"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd.cleanup"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd.tun_diagnose"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd.tun_debug"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd.doctor"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd.unsetshell"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd.unsetshell_usage"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd.version"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd.help"))
	fmt.Fprintln(os.Stderr, "")
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.options"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.flag.d"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.flag.standalone"))
	fmt.Fprintln(os.Stderr, "")
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.start_modes"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.mode.kernel"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.mode.system"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.mode.tun"))
	fmt.Fprintln(os.Stderr, "")
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.subscription.options"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.subscription.option.url"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.subscription.option.file"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.subscription.option.stdin"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.subscription.option.name"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.subscription.option.proxy"))
}
