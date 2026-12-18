package main

import (
	"fmt"
	"os"
	"strings"

	"mihomotui/cmd"
	"mihomotui/mihomotui/i18n"
)

// mainFlags 是全局参数解析结果。
type mainFlags struct {
	dir        string
	standalone bool
}

// parseGlobalArgs 解析放在子命令之前的全局选项；返回子命令起点。
//
// 不直接用 flag 包：它把 `-h` 与解析错误写成硬编码的英文并自动 exit 2，
// 无法本地化，也会在 `mihomo-tui start --tun` 这类子命令参数上误报。
func parseGlobalArgs(args []string) (mainFlags, []string, error) {
	var out mainFlags
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "-h" || arg == "--help" {
			return out, args[i:], nil
		}
		switch {
		case arg == "-d" || arg == "--d":
			if i+1 >= len(args) {
				return out, nil, fmt.Errorf("%s", i18n.Tf("cli.error.flag_needs_argument", map[string]any{"Arg": arg}))
			}
			i++
			out.dir = args[i]
		case strings.HasPrefix(arg, "-d="):
			out.dir = strings.TrimPrefix(arg, "-d=")
		case strings.HasPrefix(arg, "--d="):
			out.dir = strings.TrimPrefix(arg, "--d=")
		case arg == "-standalone" || arg == "--standalone":
			out.standalone = true
		case arg == "-standalone=true" || arg == "--standalone=true":
			out.standalone = true
		case arg == "-standalone=false" || arg == "--standalone=false":
			out.standalone = false
		case strings.HasPrefix(arg, "-"):
			return out, nil, fmt.Errorf("%s", i18n.Tf("cli.error.unknown_argument", map[string]any{"Arg": arg}))
		default:
			return out, args[i:], nil
		}
	}
	return out, nil, nil
}

func main() {
	cmd.InitCLILanguage()

	flags, rest, err := parseGlobalArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		cmd.PrintUsage()
		os.Exit(2)
	}

	if len(rest) == 0 {
		cmd.RunTUI(flags.dir, flags.standalone)
		return
	}
	switch rest[0] {
	case "-h", "--help", "help":
		cmd.PrintUsage()
	case "server":
		cmd.RunServer(rest[1:], flags.dir)
	case "start":
		cmd.RunMihomoAction("start", rest[1:])
	case "stop":
		cmd.RunMihomoAction("stop", rest[1:])
	case "restart":
		cmd.RunMihomoAction("restart", rest[1:])
	case "status":
		if cmd.CheckNoArgs(rest[1:], "cli.usage.cmd.status") {
			return
		}
		cmd.RunMihomoStatus()
	case "subscription":
		if len(rest) >= 2 && (rest[1] == "-h" || rest[1] == "--help") {
			fmt.Fprintln(os.Stderr, i18n.T("cli.usage.subscription.usage"))
			fmt.Fprintln(os.Stderr, i18n.T("cli.usage.subscription.options"))
			for _, id := range []string{
				"cli.usage.subscription.option.url",
				"cli.usage.subscription.option.file",
				"cli.usage.subscription.option.stdin",
				"cli.usage.subscription.option.name",
				"cli.usage.subscription.option.proxy",
			} {
				fmt.Fprintln(os.Stderr, i18n.T(id))
			}
			return
		}
		if len(rest) < 2 || rest[1] != "import" {
			fmt.Fprintln(os.Stderr, i18n.T("cli.usage.subscription.usage"))
			os.Exit(1)
		}
		cmd.RunSubscriptionImport(rest[2:], flags.dir)
	case "install_service":
		cmd.RunInstallService(flags.dir, rest[1:])
	case "uninstall":
		if cmd.CheckNoArgs(rest[1:], "cli.usage.cmd.uninstall") {
			return
		}
		cmd.RunUninstallService()
	case "grant_operator":
		if len(rest) >= 2 && (rest[1] == "-h" || rest[1] == "--help") {
			fmt.Fprintln(os.Stderr, i18n.T("cli.usage.grant_operator.usage"))
			return
		}
		if len(rest) != 2 {
			fmt.Fprintln(os.Stderr, i18n.T("cli.usage.grant_operator.usage"))
			os.Exit(1)
		}
		cmd.RunGrantOperator(rest[1])
	case "cleanup":
		cmd.RunCleanup(rest[1:])
	case "tun_diagnose":
		if cmd.CheckNoArgs(rest[1:], "cli.usage.cmd.tun_diagnose") {
			return
		}
		cmd.RunTUNDiagnose()
	case "tun_debug":
		cmd.RunTUNDebug(flags.dir, rest[1:])
	case "doctor":
		if cmd.CheckNoArgs(rest[1:], "cli.usage.cmd.doctor") {
			return
		}
		cmd.RunDoctor()
	case "unsetshell":
		if cmd.CheckNoArgs(rest[1:], "cli.usage.cmd.unsetshell") {
			return
		}
		cmd.RunUnsetShellEnv()
	case "version":
		if cmd.CheckNoArgs(rest[1:], "cli.usage.cmd.version") {
			return
		}
		cmd.RunVersion()
	default:
		fmt.Fprintf(os.Stderr, "%s\n\n", i18n.Tf("cli.error.unknown_command", map[string]any{"Command": rest[0]}))
		cmd.PrintUsage()
		os.Exit(1)
	}
}
