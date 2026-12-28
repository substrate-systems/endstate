// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/events"
)

// firstLook reads the uninstall list of Windows and its icons while the package managers still work.
// Nothing in a save rests on what it lists: the save reads the list again after them.
type firstLook struct {
	// icons has what each address in the uninstall list gave, also nothing. Only for use after end, as spent.
	icons map[string][]byte
	spent time.Duration
	ended atomic.Bool
	work  sync.WaitGroup
}

// startFirstLook tells emitter about each program that it finds, when the answer of this run may name
// it too. phase is the first phase of the run. It gives nil when the run has no use for it.
// A file for others says nothing of an app that only the uninstall list knows, so nothing opens its icon.
func startFirstLook(flags CaptureFlags, emitter *events.Emitter, phase string) *firstLook {
	if captureGOOSFn() != "windows" || currentValidationMode != nil || flags.Portable || flags.Share || flags.Sanitize || !includesCaptureDriver(flags, "winget") {
		return nil
	}
	tell := emitter.Enabled() && flags.Only == ""
	icons := flags.Icons || !flags.looking // a save holds them, also when the answer does not
	if !tell && !icons {
		return nil
	}
	if tell {
		emitter.EmitPhase(phase)
	}
	look := &firstLook{icons: map[string][]byte{}}
	look.work.Go(func() {
		started := time.Now()
		look.read(newLookReader(icons), emitter, tell, flags.Icons)
		look.spent = time.Since(started)
	})
	return look
}

func (l *firstLook) read(reader *lookReader, emitter *events.Emitter, tell, showIcons bool) {
	var apps []capturedApp
	for _, entry := range readUninstallList().Entries {
		if strings.TrimSpace(entry.Key) == "" || strings.TrimSpace(entry.Publisher) == "" || strings.TrimSpace(entry.DisplayName) == "" {
			continue // as in appsOfNoPackage
		}
		apps = append(apps, appOfEntry(entry))
	}
	slices.SortStableFunc(apps, func(a, b capturedApp) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	// A program can have an entry for each user and each architecture. A screen shows it once.
	named := slices.CompactFunc(slices.Clone(apps), func(a, b capturedApp) bool { return strings.EqualFold(a.Name, b.Name) })
	names := newLookReader(false)
	told := map[string]events.InstalledApp{} // what a screen has without an icon, by name
	for _, app := range named {
		maker := names.read(app).Maker
		if !tell || l.ended.Load() || holdsLogin(nil, app.Name, app.SeenVersion, maker) {
			continue
		}
		seen := events.InstalledApp{Name: app.Name, Version: app.SeenVersion, Maker: names.takeMaker(maker)}
		emitter.EmitInstalledApp(seen)
		told[app.Name] = seen
	}
	for _, app := range apps {
		address := app.entries[0].DisplayIcon
		if l.ended.Load() || !reader.mayRead() {
			return
		}
		if address == "" {
			continue
		}
		if _, read := l.icons[address]; !read {
			icon := reader.read(app).Icon
			if icon == nil && reader.left == 0 {
				return // no room, which says nothing about this icon
			}
			l.icons[address] = icon
		}
		icon := l.icons[address]
		if icon == nil {
			continue
		}
		if seen, known := told[app.Name]; known && showIcons && !l.ended.Load() {
			seen.Icon = iconAddress(icon)
			emitter.EmitInstalledApp(seen)
			delete(told, app.Name)
		}
	}
}

// end stops the look and waits for the icon that it reads now. No event of it comes later.
func (l *firstLook) end() {
	if l != nil {
		l.ended.Store(true)
		l.work.Wait()
	}
}

// icon gives what the look got from an address, when it read that one.
func (l *firstLook) icon(address string) (icon []byte, read bool) {
	if l == nil {
		return nil, false
	}
	icon, read = l.icons[address]
	return icon, read
}
