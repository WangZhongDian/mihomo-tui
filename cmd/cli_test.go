package cmd

import (
	"errors"
	"testing"

	"mihomotui/mihomotui/i18n"
)

func testLanguage(t *testing.T, language string) {
	t.Helper()
	previous := i18n.Language()
	i18n.SetLanguage(language)
	t.Cleanup(func() { i18n.SetLanguage(previous) })
}

func TestParseMihomoActionModesDefaultsToKernel(t *testing.T) {
	modes, err := ParseMihomoActionModes(nil)
	if err != nil {
		t.Fatalf("ParseMihomoActionModes(nil) error = %v", err)
	}
	if len(modes) != 1 || modes[0] != MihomoModeKernel {
		t.Fatalf("default modes = %v, want [kernel]", modes)
	}
}

func TestParseMihomoActionModesAllowsSingleAndCombinedModes(t *testing.T) {
	cases := []struct {
		args []string
		want []MihomoActionMode
	}{
		{[]string{"--kernel"}, []MihomoActionMode{MihomoModeKernel}},
		{[]string{"--system"}, []MihomoActionMode{MihomoModeSystem}},
		{[]string{"--tun"}, []MihomoActionMode{MihomoModeTUN}},
		{[]string{"--system", "--tun"}, []MihomoActionMode{MihomoModeSystem, MihomoModeTUN}},
		{[]string{"--tun", "--kernel", "--system"}, []MihomoActionMode{MihomoModeKernel, MihomoModeSystem, MihomoModeTUN}},
	}
	for _, tc := range cases {
		got, err := ParseMihomoActionModes(tc.args)
		if err != nil {
			t.Fatalf("ParseMihomoActionModes(%v) error = %v", tc.args, err)
		}
		if len(got) != len(tc.want) {
			t.Fatalf("ParseMihomoActionModes(%v) = %v, want %v", tc.args, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("ParseMihomoActionModes(%v) = %v, want %v", tc.args, got, tc.want)
			}
		}
	}
}

func TestParseMihomoActionModesRejectsUnknownArgs(t *testing.T) {
	if _, err := ParseMihomoActionModes([]string{"--kernel=false", "--tun"}); err == nil {
		t.Fatal("value-style boolean flags should be rejected")
	}
	if _, err := ParseMihomoActionModes([]string{"--bogus"}); err == nil {
		t.Fatal("unknown flag should be rejected")
	}
}

func TestLocalizeFlagErrorUsesActiveLanguage(t *testing.T) {
	testLanguage(t, i18n.SimplifiedChinese)
	got := localizeFlagError(errors.New("flag provided but not defined: -bogus"))
	if got != "未知参数: -bogus" {
		t.Fatalf("localized flag error = %q", got)
	}
	testLanguage(t, i18n.English)
	got = localizeFlagError(errors.New("flag provided but not defined: -bogus"))
	if got != "Unknown argument: -bogus" {
		t.Fatalf("English flag error = %q", got)
	}
}
