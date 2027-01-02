// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/applinks"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/state"
)

const (
	reasonLinkNotApproved = "link_not_approved"
	reasonManualRequired  = "manual_required"
)

// lookAtLinks says of each app with a download what it is on this computer. plan, apply and verify
// call it before they give the apps to their installers, so that all of them have the same state. It
// gives a warning for each installation that a stop left.
func lookAtLinks(apps []manifest.App, goos string, look func() applinks.Computer) []CommandWarning {
	if !slices.ContainsFunc(apps, func(app manifest.App) bool { return app.Download != nil }) {
		return nil
	}
	windows, computer := goos == modules.PlatformWindows, applinks.Computer{}
	if windows {
		computer = look()
	}
	for i := range apps {
		if apps[i].Download != nil {
			apps[i].Link = computer.Row(apps[i], windows)
		}
	}
	return unfinishedLinks(computer.Unfinished())
}

func unfinishedLinks(texts []string) []CommandWarning {
	var warnings []CommandWarning
	for _, text := range texts {
		warnings = append(warnings, CommandWarning{Code: "linked_app_unfinished", Message: text})
	}
	return warnings
}

func linkRoot() string { return applinks.Root(os.Getenv("LOCALAPPDATA")) }

func linksHere() applinks.Computer { return applinks.Look(linkRoot(), state.StateDir()) }

// startMenuFn gives the folders of the start menu: the one of the person, and the one for everybody.
var startMenuFn = applinks.StartMenu

func linkInstaller(run string) applinks.Installer {
	own, common := startMenuFn()
	return applinks.NewInstaller(linkRoot(), state.StateDir(), own, common, run)
}

// recoverLinks ends what a stop left of earlier installations, before an apply that has an approval looks at
// its own apps. Every other command only says what is unfinished.
func (f ApplyFlags) recoverLinks(goos, run string) []CommandWarning {
	if len(f.approved) == 0 || f.DryRun || goos != modules.PlatformWindows || linkRoot() == "" {
		return nil
	}
	// A record that cannot be read stops every installation, and each row says so.
	said, _ := linkInstaller(run).Recover()
	return unfinishedLinks(said)
}

// linkApproval is one app as the person saw and chose it. It has each value of a setup that the row shows,
// because the person decided by all of them. With any other one it is not this app.
type linkApproval struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Program string `json:"program"`
	Version string `json:"version"`
	Signer  string `json:"signer"` // empty for a program that the setup calls not signed
	Page    string `json:"page"`   // empty when the setup has no page that can be shown
}

func approvalOf(id, name string, link *manifest.LinkRow) linkApproval {
	approval := linkApproval{ID: id, Name: cmp.Or(name, id), URL: link.URL, SHA256: link.SHA256, Program: link.Program, Version: link.Version, Page: link.Page}
	if link.Signer != nil {
		approval.Signer = *link.Signer
	}
	return approval
}

// readApprovals reads the file of --links. Nothing else ever approves an app from a link: no setup,
// no save and no saved choice.
func readApprovals(path string) (map[linkApproval]bool, *envelope.Error) {
	if path == "" || currentValidationMode != nil { // a validation run installs only what its isolation covers
		return nil, nil
	}
	data, err := safepath.ReadOrdinaryFile(path, 1<<20)
	var list []map[string]*string // an entry without a signer says something else than one with an empty signer
	if err == nil {
		d := json.NewDecoder(bytes.NewReader(data))
		if err = d.Decode(&list); err == nil && d.Decode(new(any)) != io.EOF {
			err = errors.New("trailing data")
		}
	}
	approved := map[linkApproval]bool{}
	for _, entry := range list {
		var a linkApproval
		values := map[string]*string{"id": &a.ID, "name": &a.Name, "url": &a.URL, "sha256": &a.SHA256, "program": &a.Program,
			"version": &a.Version, "signer": &a.Signer, "page": &a.Page}
		for _, name := range slices.Sorted(maps.Keys(values)) {
			value := values[name]
			if given := entry[name]; given == nil {
				err = fmt.Errorf("an entry has no %s", name)
			} else if *value = *given; *value == "" && name != "signer" && name != "page" {
				err = fmt.Errorf("an entry has an empty %s", name)
			}
			delete(entry, name)
		}
		for name := range entry {
			err = fmt.Errorf("an entry has %q, which no approval has", name)
		}
		a.SHA256 = strings.ToLower(a.SHA256)
		approved[a] = true
	}
	if err != nil {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, fmt.Sprintf("Cannot read the file of --links %s: %v", path, err)).
			WithRemediation(`Give a list such as [{"id": "example-tool", "name": "Example Tool", "url": "https://...", "sha256": "...", "program": "Tool.exe", "version": "1.2", "signer": "", "page": "https://..."}], with the values of the setup. plan shows the entry of each app.`)
	}
	return approved, nil
}

// unpackLinkFn installs the downloaded file of an app for a run, and says what it did.
var unpackLinkFn = func(app manifest.App, file *os.File, run string) (string, error) {
	installer := linkInstaller(run)
	installer.Announce = func() error { return recordLink(run, app.ID) }
	return installer.Install(app, file)
}

// fetchLinkFn downloads the file of an app and gives it only when it is the one of the setup.
var fetchLinkFn = applinks.Fetch

// planLinkedApp is the plan row of an app with a download, except of one that is not supported.
func (f ApplyFlags) planLinkedApp(app manifest.App, action ApplyAction) ApplyAction {
	action.Message = app.Link.Message
	approved := f.approved[approvalOf(app.ID, app.DisplayName, app.Link)]
	switch {
	case app.Link.State == manifest.LinkPresent:
		action.Status, action.Reason, action.Manual = driver.StatusPresent, driver.ReasonAlreadyInstalled, nil
	case app.Link.State == manifest.LinkOtherSystem:
		action.Status, action.Reason = driver.StatusSkipped, manifest.LinkOtherSystem
	case !approved:
		action.Status, action.Reason = driver.StatusSkipped, reasonLinkNotApproved
		for a := range f.approved {
			if a.ID == app.ID {
				action.Message = "The approval has another value than the setup. " + action.Message
				break
			}
		}
	case app.Link.State != manifest.LinkCanInstall:
		action.Status, action.Reason = "to_install", reasonManualRequired
	default:
		action.Status, action.Reason, action.Message = "to_install", driver.ReasonMissing, fmt.Sprintf("From %q", app.Link.Host)
	}
	return action
}

// finishManualApp is the install step of an app without a package manager: Endstate installs an
// approved link, and the person installs the rest. It gives the status that the run counts.
func finishManualApp(action *ApplyAction, app *manifest.App, name, run string, emitter *events.Emitter) string {
	switch {
	case action.Status == driver.StatusPresent:
		return action.Status
	case action.Link != nil && action.Status == "to_install" && action.Reason == driver.ReasonMissing:
		emitter.EmitItem(app.ID, "manual", "installing", "", action.Message, name)
		if did, err := installFromLink(*app, run); err != nil {
			action.Status, action.Reason, action.Message = driver.StatusFailed, driver.ReasonInstallFailed, applinks.AsFailure(applinks.ReasonFailed, err).Message
			var failure *applinks.Failure
			if errors.As(err, &failure) {
				action.Reason = failure.Reason
			}
			if action.Reason == reasonManualRequired { // the person installs it
				action.Status = driver.StatusSkipped
			}
			action.Message += pageOf(app.Link)
		} else {
			action.Status, action.Reason, action.Message = driver.StatusInstalled, "", fmt.Sprintf("Installed from %q. %s", action.Link.Host, did)
			app.Link = linksHere().Row(*app, true)
			action.Link, action.Manual = app.Link, nil
		}
	case action.Link != nil && action.Status == driver.StatusSkipped: // and the plan said why
	default:
		action.Status, action.Reason = driver.StatusSkipped, reasonManualRequired
	}
	emitter.EmitItem(app.ID, "manual", action.Status, action.Reason, action.Message, name)
	return action.Status
}

// nameOf is the name of a row for a text. A stranger chose the one of an app from a link.
func nameOf(link *manifest.LinkRow, name, id string) string {
	if link != nil {
		name, id = strconv.Quote(name), strconv.Quote(id)
	}
	return label(name, id)
}

func installFromLink(app manifest.App, run string) (string, error) {
	file, err := fetchLinkFn(app.Download)
	if err != nil {
		return "", err
	}
	defer file.Close()
	return unpackLinkFn(app, file, run)
}

func pageOf(link *manifest.LinkRow) string {
	if link.Page == "" {
		return ""
	}
	return fmt.Sprintf(" The setup names this page: %q.", link.Page)
}

// verifyManualApp checks an app without a package manager. A file at the path of the setup is no
// proof for an app from a link: only its own files are.
func verifyManualApp(app manifest.App, name string, mac macLook, emitter *events.Emitter) (VerifyItem, *envelope.Error) {
	item := VerifyItem{Type: "app", ID: app.ID, Driver: "manual", Name: name, Link: app.Link}
	path, exists, onShare := "", false, false
	if app.VerifyPath() != "" && (app.Link == nil || app.Link.State == manifest.LinkNotSupported) {
		var err error
		if path, exists, onShare, err = lookForManualApp(app, false, mac); err != nil {
			return item, validationRuntimeIsolationFailure("apps.manual.verifyPath", "manual-verify", err)
		}
	}
	status := driver.StatusFailed
	item.Status, item.Reason, item.Message = "fail", driver.ReasonMissing, "Missing at "+path
	switch {
	case app.Link == nil && exists:
		status, item.Status, item.Reason, item.Message = driver.StatusPresent, "pass", "", "Verified at "+path
	case app.Link == nil:
	case app.Link.State == manifest.LinkPresent:
		status, item.Status, item.Reason, item.Message = driver.StatusPresent, "pass", "", app.Link.Message
	case app.Link.State == manifest.LinkOtherSystem:
		status, item.Status, item.Reason, item.Message = driver.StatusSkipped, "skip", app.Link.State, app.Link.Message
	case onShare:
		status, item.Status, item.Reason, item.Message = driver.StatusSkipped, "skip", restore.ReasonNetworkPathNotChecked, networkPathNotCheckedMessage(path, app.Link)
	case exists:
		status, item.Status, item.Reason = driver.StatusSkipped, "skip", app.Link.State
		item.Message = fmt.Sprintf("A program is at %s, but Endstate cannot check it. %s", applinks.Shown(path), app.Link.Message)
	default:
		item.Message = app.Link.Message
		if app.Link.State != manifest.LinkCanInstall && app.Link.State != manifest.LinkNotSupported {
			item.Reason = app.Link.State
		}
	}
	emitter.EmitItem(app.ID, "manual", status, item.Reason, item.Message, name)
	return item, nil
}

// planLinkedRow is the row of plan for an app with a download, except of one that is not supported.
// An older client reads one that is not there as an app that the person installs.
func planLinkedRow(app manifest.App, action planner.PlanAction) planner.PlanAction {
	action.CurrentStatus, action.PlannedAction, action.Message = "missing", "install", app.Link.Message
	switch app.Link.State {
	case manifest.LinkPresent:
		action.CurrentStatus, action.PlannedAction, action.Message = driver.StatusPresent, "skip", ""
	case manifest.LinkOtherSystem:
		action.CurrentStatus, action.PlannedAction, action.Reason = driver.StatusSkipped, "skip", app.Link.State
	}
	return action
}

// linkLines are what a person sees of a link before they approve it.
func linkLines(id, name string, link *manifest.LinkRow) []string {
	signer := "The setup names no publisher."
	if link.Signer != nil && *link.Signer != "" {
		signer = fmt.Sprintf("The setup names the publisher %q, and nobody checked that yet.", *link.Signer)
	}
	entry, _ := json.Marshal(approvalOf(id, name, link))
	return []string{fmt.Sprintf("%q from %q", link.Program, link.URL), fmt.Sprintf("The setup names this page: %q", link.Page), signer, "In the file for --links: " + string(entry)}
}
