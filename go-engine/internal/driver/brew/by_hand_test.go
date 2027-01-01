// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew/fakebrew"
)

// An app that the person put on the Mac without Homebrew is installed. Nothing installs it
// a second time, and an undo leaves it, because Homebrew does not have it.
func TestAnAppPutThereByHandIsInstalled(t *testing.T) {
	everyone, own := t.TempDir(), t.TempDir()
	was := appFolders
	t.Cleanup(func() { appFolders = was })
	appFolders = func() []string { return []string{everyone, own} }
	for _, app := range []string{filepath.Join(everyone, "Notes.app"), filepath.Join(own, "Player.app")} {
		if err := os.MkdirAll(app, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	current, elsewhere := t.TempDir(), filepath.Join(t.TempDir(), "Tools", "Chart.app")
	for _, app := range []string{filepath.Join(current, "Sketch.app"), elsewhere} {
		if err := os.MkdirAll(app, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(current) // the folder that somebody works in is no folder for apps
	for name, test := range map[string]struct {
		brings []string
		there  bool
	}{
		"chart":        {[]string{elsewhere}, true},
		"notes":        {[]string{"Notes.app"}, true},
		"player":       {[]string{"Player.app"}, true},
		"both":         {[]string{"Notes.app", "Player.app"}, true},
		"half":         {[]string{"Notes.app", "Sketch.app"}, false},
		"sketch":       {[]string{"Sketch.app"}, false},
		"only-package": {nil, false}, // the cask says nothing about an app
	} {
		homebrew := &fakebrew.Homebrew{Brings: map[string][]string{name: test.brings}}
		d := &BrewDriver{ExecCommand: homebrew.Command}
		ref := caskPrefix + name
		if is, _, err := d.Detect(ref); err != nil || is != test.there {
			t.Errorf("%s: a look says %v, %v", name, is, err)
		}
		if all, err := d.DetectBatch([]string{ref}); err != nil || all[ref].Installed != test.there || all[ref].Err != nil {
			t.Errorf("%s: a look at all says %+v, %v", name, all, err)
		}
		if !test.there {
			continue
		}
		homebrew.Calls()
		if result, err := d.Install(ref); err != nil || result.Status != driver.StatusPresent || len(callsWith(homebrew, "install")) != 0 {
			t.Errorf("%s: an install says %+v, %v", name, result, err)
		}
		if result, err := d.Uninstall(ref); err != nil || result.Status != driver.StatusAbsent || len(callsWith(homebrew, "uninstall")) != 0 {
			t.Errorf("%s: an undo says %+v, %v", name, result, err)
		}
	}
}
