// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
)

// nulls names each field that is null in the encoded answer.
func nulls(t *testing.T, answer any) []string {
	t.Helper()
	raw, err := json.Marshal(answer)
	if err != nil {
		t.Fatal(err)
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	var found []string
	var walk func(path string, value any)
	walk = func(path string, value any) {
		switch value := value.(type) {
		case nil:
			found = append(found, path)
		case map[string]any:
			for name, part := range value {
				walk(path+"."+name, part)
			}
		case []any:
			for i, part := range value {
				walk(fmt.Sprintf("%s[%d]", path, i), part)
			}
		}
	}
	walk("", decoded)
	slices.Sort(found)
	return found
}

// A client reads a list as a list, also when it is empty. The contract has no list that is null.
func TestNoListOfAnAnswerIsNull(t *testing.T) {
	look := func(t *testing.T, flags ScanFlags) {
		emptyCatalog(func() {
			answer, err := RunScan(flags)
			if err != nil {
				t.Fatalf("%+v", err)
			}
			if found := nulls(t, answer); len(found) > 0 {
				t.Errorf("scan %+v: null in %q", flags, found)
			}
		})
	}
	t.Run("Windows without apps", func(t *testing.T) { // capture saves nothing then
		recordWindows(t, nil)
		readARPInventoryFn = func() []arp.Entry { return nil }
		enumerateWingetSourceFn = func(snapshot.Reader, string) ([]driver.InstalledPackage, error) { return nil, nil }
		look(t, ScanFlags{})
	})
	for name, put := range map[string]func(*testing.T){
		"Windows":            func(t *testing.T) { recordWindows(t, nil) },
		"Linux":              recordLinux,
		"Linux without apps": func(t *testing.T) { seenLinux(t, nil, nil) },
		"macOS": func(t *testing.T) {
			recordMac(t, &fakeRealizer{currentSet: nixSetWithVersion("ripgrep", "14.1.0")}, nil)
		},
		"macOS without apps": func(t *testing.T) {
			recordMac(t, &fakeRealizer{}, errors.New("the command failed"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			put(t)
			path, saved := seenCapture(t, CaptureFlags{})
			if found := nulls(t, saved); len(found) > 0 {
				t.Errorf("capture: null in %q", found)
			}
			look(t, ScanFlags{})
			look(t, ScanFlags{Icons: true, Manifest: captureOutputPathForTest(path)})
		})
	}
	for goos, managers := range map[string]map[string]fakeLister{
		"windows": {"winget": lists(driver.UpdateList{}), "chocolatey": refuses(driver.ErrUpdatesUnreadable)},
		"linux":   {"flatpak": lists(driver.UpdateList{})},
		"darwin":  {"brew": lists(driver.UpdateList{})},
	} {
		if found := nulls(t, runUpdates(t, goos, distro.Manager(""), managers)); len(found) > 0 {
			t.Errorf("updates on %s: null in %q", goos, found)
		}
	}
}
