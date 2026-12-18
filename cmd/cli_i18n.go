package cmd

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/i18n"
)

// T translates a stable message ID using the active CLI language.
func T(id string) string { return i18n.T(id) }

// Tf translates a message with template data.
func Tf(id string, data any) string { return i18n.Tf(id, data) }

// InitCLILanguage selects the CLI message language from the same preference the
// TUI uses: an explicit saved preference, otherwise the operating-system locale.
// CLI commands never prompt (unlike the TUI's first-run language picker), so an
// uninitialized user simply follows the system language. MIHOMO_TUI_LANG can be
// set to override both.
func InitCLILanguage() {
	if override := strings.TrimSpace(os.Getenv("MIHOMO_TUI_LANG")); override != "" {
		if tag, ok := i18n.NormalizeLanguage(override); ok && tag != i18n.FollowSystem {
			i18n.SetLanguage(tag)
			return
		}
	}
	i18n.SetLanguage(core.EffectiveLanguage())
}

// localizeFlagError rewrites the Go flag package's built-in English parse
// errors using the active locale. Unknown error shapes are returned unchanged
// so no diagnostic information is lost.
func localizeFlagError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	switch {
	case strings.HasPrefix(msg, "flag provided but not defined: "):
		arg := strings.TrimSpace(strings.TrimPrefix(msg, "flag provided but not defined: "))
		return i18n.Tf("cli.error.unknown_argument", map[string]any{"Arg": arg})
	case strings.HasPrefix(msg, "flag needs an argument: "):
		arg := strings.TrimSpace(strings.TrimPrefix(msg, "flag needs an argument: "))
		return i18n.Tf("cli.error.flag_needs_argument", map[string]any{"Arg": arg})
	case strings.HasPrefix(msg, "invalid value "):
		return i18n.Tf("cli.error.invalid_flag_value", map[string]any{"Arg": msg})
	default:
		return msg
	}
}

// newLocalizedFlagSet creates a FlagSet whose built-in output is suppressed so
// callers can emit localized errors and usage themselves.
func newLocalizedFlagSet(name string, errorHandling flag.ErrorHandling) *flag.FlagSet {
	fs := flag.NewFlagSet(name, errorHandling)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	return fs
}

// flagParseExit reports whether a flag parse failure should terminate the
// command, and with which exit code. Help requests (ErrHelp) print usage and
// exit cleanly with 0; real parse errors print a localized message and exit 2.
func flagParseExit(err error, usage func()) (code int, done bool) {
	if err == nil {
		return 0, false
	}
	if errors.Is(err, flag.ErrHelp) {
		if usage != nil {
			usage()
		}
		return 0, true
	}
	fmt.Fprintln(os.Stderr, localizeFlagError(err))
	if usage != nil {
		usage()
	}
	return 2, true
}

// printCommandUsage writes the localized usage lines for a subcommand.
func printCommandUsage(lines ...string) {
	for _, line := range lines {
		fmt.Fprintln(os.Stderr, line)
	}
}

// CheckNoArgs validates a command that accepts no arguments.
//
// usageID is the message ID of the command's usage line (for example
// "cli.usage.cmd.status"). It returns true when the caller must stop: --help
// prints the localized usage and returns true without running the command,
// while any other argument is rejected with a localized error and exit 2.
func CheckNoArgs(args []string, usageID string) bool {
	if len(args) == 0 {
		return false
	}
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			printCommandUsage(T(usageID))
			return true
		}
	}
	fmt.Fprintln(os.Stderr, Tf("cli.error.unknown_argument", map[string]any{"Arg": args[0]}))
	printCommandUsage(T(usageID))
	os.Exit(2)
	return true
}
