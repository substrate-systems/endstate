// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
)

// waitFor ends a test that would wait for ever, as when one thing follows another that should run beside it.
func waitFor(t *testing.T, what string, done <-chan struct{}) {
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Errorf("%s did not come while Winget worked", what)
	}
}

func firstLookList() []arp.Entry {
	return []arp.Entry{
		{Key: "Studio_is1", DisplayName: "Studio", Publisher: "Example", DisplayVersion: "7.2", DisplayIcon: "studio.exe"},
		{Key: "Studio32_is1", DisplayName: "Studio", Publisher: "Example", DisplayVersion: "7.1", DisplayIcon: "studio.exe"},
		{Key: "Player_is1", LocalIdentifier: "player", DisplayName: "Player", Publisher: "Vendor", DisplayVersion: "2.4", DisplayIcon: "player.exe"},
		{Key: "Tool", DisplayName: "Tool https://someone:word@example.com/x", Publisher: "Example"},
		{Key: "Part", DisplayName: "A part without a publisher"},
	}
}

// A screen has the programs and their icons while Winget works, and the icons are read once.
func TestACaptureShowsTheInstalledProgramsBeforeWingetAnswers(t *testing.T) {
	recordWindows(t, nil)
	readARPInventoryFn = firstLookList
	read := make(chan struct{})
	asked := withIcons(t, func(name string) ([]byte, error) {
		if name == "studio.exe" { // the last one
			close(read)
		}
		return textIcon(name)
	})
	answer := enumerateWingetSourceFn
	enumerateWingetSourceFn = func(winget snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
		waitFor(t, "the look at the uninstall list", read)
		return answer(winget, source)
	}

	var result *CaptureResult
	stream := captureStderr(t, func() { _, result = seenCapture(t, CaptureFlags{Events: "jsonl", Icons: true}) })
	type event struct{ Event, Name, AppVersion, Maker, Icon string }
	var seen []event
	var kinds []string
	for line := range strings.Lines(stream) {
		var got event
		if err := json.Unmarshal([]byte(line), &got); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		if kinds = append(kinds, got.Event); got.Event == "installed-app" {
			got.Icon = addressText(t, got.Icon)
			seen = append(seen, got)
		}
	}
	want := []event{
		{"installed-app", "Player", "2.4", "Vendor", ""}, {"installed-app", "Studio", "7.2", "Example", ""},
		{"installed-app", "Player", "2.4", "Vendor", "player.exe"},
	}
	if len(seen) < len(want) || !slices.Equal(seen[:len(want)], want) { // the end of the look can cut off the last icon
		t.Errorf("events = %q\nwant     %q", seen, want)
	}
	last, first := 0, slices.Index(kinds, "item")
	for i, kind := range kinds {
		if kind == "installed-app" {
			last = i
		}
	}
	if kinds[0] != "phase" || first < last {
		t.Errorf("order = %q", kinds)
	}
	if !slices.Equal(*asked, []string{"player.exe", "studio.exe"}) {
		t.Errorf("icons read = %q, want each once", *asked)
	}
	if got := looks(t, result); got["studio_is1"] != "7.2/Example/studio.exe" || got["vendor-player"] != "2.4/Vendor/player.exe" {
		t.Errorf("answer = %q", got)
	}
}

// What an answer holds back does not come early either.
func TestTheFirstLookTellsNothingThatTheAnswerHoldsBack(t *testing.T) {
	recordWindows(t, nil)
	readARPInventoryFn = firstLookList
	asked := withIcons(t, textIcon)
	for name, tc := range map[string]struct {
		flags CaptureFlags
		tells bool
	}{
		"save":            {CaptureFlags{}, true},
		"share":           {CaptureFlags{Share: true}, false},
		"sanitize":        {CaptureFlags{Sanitize: true, Icons: true}, false},
		"portable":        {CaptureFlags{Portable: true}, false},
		"chosen apps":     {CaptureFlags{Only: "player", Icons: true}, false},
		"only Chocolatey": {CaptureFlags{Drivers: []string{"chocolatey"}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			var stream bytes.Buffer
			if look := startFirstLook(tc.flags, events.NewEmitterWithWriter("test", true, &stream), "capture"); look != nil {
				look.work.Wait()
			}
			if !tc.tells && len(*asked) > 0 {
				t.Errorf("it opened the icons %q", *asked)
			}
			*asked = nil
			if tells := strings.Contains(stream.String(), "installed-app"); tells != tc.tells {
				t.Errorf("events = %s", stream.String())
			}
			if strings.Contains(stream.String(), "word@") || strings.Contains(stream.String(), "data:") {
				t.Errorf("a login, or an icon that nobody asked for: %s", stream.String())
			}
		})
	}
}

type tellingEnumerator struct {
	fakeInstalledEnumerator
	asked func()
}

func (e tellingEnumerator) EnumerateInstalled() ([]driver.InstalledPackage, error) {
	e.asked()
	return e.fakeInstalledEnumerator.EnumerateInstalled()
}

// Chocolatey answers while Winget works, and never two questions go to Winget at the same time.
func TestChocolateyAnswersWhileWingetWorks(t *testing.T) {
	recordWindows(t, nil)
	asked := make(chan struct{})
	resolve := resolveCaptureEnumeratorFn
	resolveCaptureEnumeratorFn = func(name string, events bool) (driver.InstalledEnumerator, error) {
		enumerator, err := resolve(name, events)
		if fake, ok := enumerator.(fakeInstalledEnumerator); ok && name == "chocolatey" {
			return tellingEnumerator{fake, sync.OnceFunc(func() { close(asked) })}, err
		}
		return enumerator, err
	}
	answer := enumerateWingetSourceFn
	var winget sync.Mutex
	enumerateWingetSourceFn = func(reader snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
		if !winget.TryLock() {
			t.Error("two questions to Winget at the same time")
			return nil, nil
		}
		defer winget.Unlock()
		waitFor(t, "Chocolatey", asked)
		return answer(reader, source)
	}
	_, result := seenCapture(t, CaptureFlags{Out: filepath.Join(t.TempDir(), "saved.jsonc")})
	if apps := looks(t, result); len(apps) != 5 {
		t.Errorf("apps = %q", apps)
	}
}

// The list of this computer has something to show too, and scan reads no icon twice.
func TestAScanShowsTheInstalledProgramsBeforeItsAnswer(t *testing.T) {
	recordWindows(t, nil)
	readARPInventoryFn = firstLookList
	read := make(chan struct{})
	asked := withIcons(t, func(name string) ([]byte, error) {
		if name == "studio.exe" {
			close(read)
		}
		return textIcon(name)
	})
	answer := enumerateWingetSourceFn
	enumerateWingetSourceFn = func(winget snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
		waitFor(t, "the look at the uninstall list", read)
		return answer(winget, source)
	}
	var result interface{}
	stream := captureStderr(t, func() {
		var failure *envelope.Error
		if result, failure = RunScan(ScanFlags{Events: "jsonl", Icons: true}); failure != nil {
			t.Fatal(failure)
		}
	})
	var kinds []string
	for line := range strings.Lines(stream) {
		var event struct{ Event string }
		if json.Unmarshal([]byte(line), &event) == nil { // a warning for a person is no event
			kinds = append(kinds, event.Event)
		}
	}
	if len(kinds) < 4 || kinds[0] != "phase" || kinds[1] != "installed-app" {
		t.Errorf("events = %q", kinds)
	}
	if !slices.Equal(*asked, []string{"player.exe", "studio.exe"}) {
		t.Errorf("icons read = %q, want each once", *asked)
	}
	icons := 0
	for _, app := range result.(ScanResult).Apps {
		if app.Icon != "" {
			icons++
		}
	}
	if icons < 2 {
		t.Errorf("apps with an icon = %d", icons)
	}
}
