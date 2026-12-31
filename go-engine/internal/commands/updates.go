// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
	"github.com/Artexis10/endstate/go-engine/internal/terminal"
)

// UpdatesResult is the data of `updates`: what each package manager offers now.
type UpdatesResult struct {
	CheckedAt  string            `json:"checkedAt"`
	Count      int               `json:"count"` // the updates that a person can be offered
	Updates    []AvailableUpdate `json:"updates"`
	NotChecked []UncheckedApp    `json:"notChecked"`
	Sources    []UpdateSource    `json:"sources"`
}

// AvailableUpdate is one installed app with an update.
type AvailableUpdate struct {
	Source    string `json:"source"`
	Ref       string `json:"ref"`
	Name      string `json:"name,omitempty"` // absent when the package manager does not say it
	Version   string `json:"version"`
	Available string `json:"available,omitempty"` // absent when the package manager does not name it
	Held      bool   `json:"held,omitempty"`      // the person told the package manager to keep the app
	Reason    string `json:"reason,omitempty"`    // why nobody can start the update
	// NeededByEndstate is as in ScanApp.
	NeededByEndstate bool `json:"neededByEndstate,omitempty"`
	// Listed is there when Winget names the uninstall entry of the app and the entry exists.
	Listed *ListedApp `json:"listed,omitempty"`
}

// ListedApp is one entry of the uninstall list of Windows. Its version can have another text than
// that of Winget for the same app.
type ListedApp struct {
	ID      string `json:"id"` // as arp.Entry.LocalIdentifier
	Version string `json:"version"`
}

// UncheckedApp is one installed app without a certain answer.
type UncheckedApp struct {
	Source string `json:"source"`
	Ref    string `json:"ref"`
	Name   string `json:"name,omitempty"`
	Reason string `json:"reason"`
}

// UpdateSource says whether a source answered.
type UpdateSource struct {
	Source string `json:"source"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"` // only for the status failed
	// Remotes of the source gave no answer, and the others did.
	Remotes []string `json:"remotes,omitempty"`
}

// endstateWingetIDs are the packages of Endstate itself, which updates itself: the desktop app and
// the command line alone.
var endstateWingetIDs = []string{"SubstrateSystems.Endstate", "SubstrateSystems.EndstateCLI"}

func isEndstateItself(wingetID string) bool {
	return slices.ContainsFunc(endstateWingetIDs, func(own string) bool { return strings.EqualFold(own, wingetID) })
}

// newVersionUnknown says that nobody can tell the person what the update would install, so no command
// starts it. Flatpak takes the newest version in any case.
func (u AvailableUpdate) newVersionUnknown() bool { return u.Source != "flatpak" && u.Available == "" }

// updateDriverFn is the seam for the package managers.
var updateDriverFn = func(goos, name string) (driver.Driver, error) {
	return platformBackendsFor(goos).ResolveDriver(name)
}

// UpdatesFlags holds the parsed flags of the updates command.
type UpdatesFlags struct {
	// Events controls streaming event output.
	Events string
}

// RunUpdates asks each package manager of this computer which updates it offers now. It changes
// nothing. A package manager that gives no answer is named, and the command still succeeds.
func RunUpdates(flags UpdatesFlags) (interface{}, *envelope.Error) {
	emitter := events.NewEmitter(buildRunID("updates"), flags.Events == "jsonl")
	// The end of ctx ends all package managers, and the lock is free only after the last one.
	ctx, release, busy := lookWithPackageManagers(emitter, "updates")
	if busy != nil {
		return nil, busy
	}
	defer release()
	emitter.EmitPhase("updates")

	goos := hostOSFn()
	names := platformBackendsFor(goos).DriverNames()
	answers := make([]UpdatesResult, len(names))
	remaining := slices.Clone(names)
	var asked sync.WaitGroup
	var one sync.Mutex // the last event names nobody who still works
	for i, name := range names {
		asked.Go(func() {
			list, err := askForUpdates(ctx, goos, name)
			got := UpdatesResult{Updates: []AvailableUpdate{}, NotChecked: []UncheckedApp{}, Sources: []UpdateSource{updateSource(name, err)}}
			got.add(name, list) // with an error, the part that is certain
			answers[i] = got
			one.Lock()
			defer one.Unlock()
			remaining = slices.DeleteFunc(remaining, func(other string) bool { return other == name })
			emitter.EmitUpdates(got.Sources, got.Updates, got.NotChecked, remaining)
		})
	}
	asked.Wait()

	result := UpdatesResult{
		CheckedAt:  time.Now().UTC().Format(time.RFC3339),
		Updates:    []AvailableUpdate{},
		NotChecked: []UncheckedApp{},
		Sources:    []UpdateSource{},
	}
	for i, name := range names {
		result.Count += answers[i].Count
		result.Updates = append(result.Updates, answers[i].Updates...)
		result.NotChecked = append(result.NotChecked, answers[i].NotChecked...)
		result.Sources = append(result.Sources, answers[i].Sources...)
		if name == "winget" {
			result.Sources = append(result.Sources, UpdateSource{Source: "msstore", Status: "not_checked"})
		}
	}
	if goos == "linux" {
		manager, _ := newHostPackagesFn().Manager()
		result.Sources = append(result.Sources, UpdateSource{Source: cmp.Or(string(manager), unknownDistribution), Status: "not_checked"})
	}
	if platformBackendsFor(goos).RealizerName() == "nix" {
		// A release of Endstate pins the apps that it installs with Nix.
		result.Sources = append(result.Sources,
			UpdateSource{Source: "nix", Status: "with_endstate"}, UpdateSource{Source: "nix_user", Status: "not_checked"})
	}
	return result, nil
}

func askForUpdates(ctx context.Context, goos, name string) (driver.UpdateList, error) {
	ctx, cancel := context.WithTimeout(ctx, sourceTimeout)
	defer cancel()
	d, err := updateDriverFn(goos, name)
	if err != nil {
		return driver.UpdateList{}, err
	}
	lister, ok := d.(driver.UpdateLister)
	if !ok {
		return driver.UpdateList{}, fmt.Errorf("%s lists no updates", name)
	}
	return lister.ListUpdates(ctx)
}

// updateSource names the reason of a failure in one word. The detail goes to standard error. It
// has no text from the package manager, because that can name the apps of the person.
func updateSource(name string, err error) UpdateSource {
	if err == nil {
		return UpdateSource{Source: name, Status: "succeeded"}
	}
	if errors.Is(err, exec.ErrNotFound) {
		return UpdateSource{Source: name, Status: "not_available"}
	}
	fmt.Fprintf(os.Stderr, "Warning: %s did not say which updates it offers: %s\n", name, terminal.Line(err.Error()))
	source := UpdateSource{Source: name, Status: "failed", Reason: failureReason(err)}
	if incomplete := (*driver.IncompleteUpdates)(nil); errors.As(err, &incomplete) {
		source.Remotes = incomplete.Remotes
	}
	return source
}

// nameOfUpdate is shownName, and empty for a cask of Homebrew's own tap that only has its token.
func nameOfUpdate(ref, name string) string {
	if name = shownName(ref, "", name); isCaskRef(ref) && name == caskToken(ref) {
		return ""
	}
	return name
}

// add takes over the list of one package manager, sorted and with one row for each app. An app can
// be installed twice; the row is then that of the copy that gets an update.
func (r *UpdatesResult) add(source string, list driver.UpdateList) {
	seen := map[string]bool{}
	var unchecked []UncheckedApp
	getsRow := func(ref string) bool {
		if seen[ref] || source == "winget" && (snapshot.IsRuntimePackage(ref) || isEndstateItself(ref)) {
			return false
		}
		seen[ref] = true
		return true
	}
	var updates []AvailableUpdate
	entries := listedApps(list.Updates)
	for _, held := range []bool{false, true} {
		for _, u := range list.Updates {
			if u.Held == held && getsRow(u.Ref) {
				row := AvailableUpdate{Source: source, Ref: u.Ref, Name: nameOfUpdate(u.Ref, u.Name), Version: u.Version, Available: u.Available, Held: held,
					NeededByEndstate: neededByEndstate(source, u.Ref), Listed: entries[strings.ToLower(u.Listed)]}
				if row.newVersionUnknown() {
					row.Reason = driver.ReasonNewVersionUnknown
				}
				if !held && !row.NeededByEndstate && row.Reason == "" {
					r.Count++
				}
				updates = append(updates, row)
			}
		}
	}
	for _, app := range list.NotChecked {
		if getsRow(app.Ref) {
			unchecked = append(unchecked, UncheckedApp{Source: source, Ref: app.Ref, Name: nameOfUpdate(app.Ref, app.Name), Reason: app.Reason})
		}
	}
	if source == "brew" {
		var names []namedPackage
		for _, row := range updates {
			names = append(names, namedPackage{row.Ref, cmp.Or(row.Name, fullName(row.Ref)), true})
		}
		for _, row := range unchecked {
			names = append(names, namedPackage{row.Ref, cmp.Or(row.Name, fullName(row.Ref)), true})
		}
		for i, name := range namesApart(names) {
			if i < len(updates) {
				updates[i].Name = name
			} else {
				unchecked[i-len(updates)].Name = name
			}
		}
	}
	slices.SortFunc(updates, func(a, b AvailableUpdate) int { return cmp.Compare(a.Ref, b.Ref) })
	slices.SortFunc(unchecked, func(a, b UncheckedApp) int { return cmp.Compare(a.Ref, b.Ref) })
	r.Updates = append(r.Updates, updates...)
	r.NotChecked = append(r.NotChecked, unchecked...)
}

// listedApps reads the uninstall entries that the updates name, by their ID in lower case. Without
// such a name it does not read the list.
func listedApps(updates []driver.Update) map[string]*ListedApp {
	if !slices.ContainsFunc(updates, func(u driver.Update) bool { return u.Listed != "" }) {
		return nil
	}
	entries := map[string]*ListedApp{}
	for _, entry := range readARPInventoryFn() {
		entries[strings.ToLower(entry.LocalIdentifier)] = &ListedApp{ID: entry.LocalIdentifier, Version: entry.DisplayVersion}
	}
	return entries
}
