// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package kconfig

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The classifier is a port of KConfig's parser, so its only proof is the real
// reader. This runs the corpus of TestKConfigClassifiesUserEntry through
// kreadconfig and fails when the engine states a value that KDE reads
// differently. A refusal never differs. It skips unless the native-isolated run
// (scripts/smoke/kde-kconfig-native.sh, task 10.9) names the tool.
func TestKConfigAgreesWithKreadconfig(t *testing.T) {
	tool := os.Getenv("ENDSTATE_KREADCONFIG")
	if tool == "" {
		t.Skip("set ENDSTATE_KREADCONFIG to kreadconfig6 or kreadconfig5")
	}
	tier := 6
	if strings.HasSuffix(tool, "5") {
		tier = 5
	}
	for _, test := range classifierCases {
		t.Run(test.name, func(t *testing.T) {
			home := t.TempDir()
			config := filepath.Join(home, ".config")
			system := filepath.Join(home, "system")
			for _, dir := range []string{config, system} {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			files := map[string]string{filepath.Join(config, "kwinrc"): test.content}
			if test.system != "" {
				files[filepath.Join(system, "kwinrc")] = test.system
			}
			for path, content := range files {
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			command := exec.Command(tool, "--file", "kwinrc", "--group", "Windows", "--key", borderKey, "--default", "MISSING")
			command.Env = []string{"HOME=" + home, "XDG_CONFIG_HOME=" + config, "XDG_CONFIG_DIRS=" + system, "KDE_SKIP_KDERC=1", "LC_ALL=C"}
			out, err := command.Output()
			if err != nil {
				t.Fatal(err)
			}
			native := strings.TrimSuffix(string(out), "\n")
			switch got := state(tier, test.content, test.system); got {
			case "false", "true":
				if native != got {
					t.Errorf("engine reads %q as %s, kreadconfig prints %q", test.content, got, native)
				}
			case "absent":
				if native != "MISSING" {
					t.Errorf("engine reads %q as absent, kreadconfig prints %q", test.content, native)
				}
			case "locked":
				// A lock in the system copy sets no value, so KDE must ignore the user's entry.
				if test.system != "" && native != "MISSING" {
					t.Errorf("engine reads the system copy %q as a lock, kreadconfig prints %q", test.system, native)
				}
			}
		})
	}
}
