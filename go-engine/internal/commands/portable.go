// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/state"
	"github.com/gofrs/flock"
)

// Package and setting generations share one ordered history. Serialize writers
// from the first inventory read through the final rollback marker.
func lockMachineState() (func(), *envelope.Error) {
	return lockStateDir(state.StateDir())
}

func lockStateDir(root string) (func(), *envelope.Error) {
	failed := envelope.NewError(envelope.ErrInternalError, "Cannot lock machine state. Check the state directory and any running apply or rollback.")
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, failed
	}
	path, err := safepath.Resolve(root, "machine-state.lock")
	if err != nil {
		return nil, failed
	}
	lock := flock.New(path)
	if ok, err := lock.TryLock(); err != nil || !ok {
		return nil, failed
	}
	return func() { _ = lock.Close() }, nil
}

// Report captured keys to clients without exposing their values.
func withSettingIDs(apps []CaptureApp, settings []manifest.PortableSetting) []CaptureApp {
	if len(settings) == 0 {
		return apps
	}
	ids := make(map[string][]string)
	for _, s := range settings {
		ids[s.AppID] = append(ids[s.AppID], s.ID)
	}
	for i := range apps {
		apps[i].SettingIDs = ids[apps[i].ManifestID]
	}
	return apps
}

func capturePortable(flags CaptureFlags, apps []capturedApp, out *captureManifestOutput, prior []manifest.PortableSetting) []CommandWarning {
	if flags.Sanitize || flags.Share || currentValidationMode != nil {
		return nil
	}
	root := resolveRepoRootFn()
	catalog := portable.Catalog(hostCatalog(nil, root))
	if flags.Portable && len(catalog) == 0 {
		return []CommandWarning{{Code: "settings_catalog_unavailable", Message: "The settings catalogue is unavailable. The transfer contains apps only."}}
	}
	home, _ := os.UserHomeDir()
	values, issues := catalog.Capture(home, captureGOOSFn(), buildModuleMatchApps(apps), prior)
	out.Settings = values
	var warnings []CommandWarning
	for _, issue := range issues {
		warnings = append(warnings, CommandWarning{Code: issue.Reason, ModuleID: issue.ModuleID, Message: "Could not read the declared preference " + issue.ID + "."})
	}
	return warnings
}

func inspectPortable(mf *manifest.Manifest, catalog portable.Catalog) []portable.Result {
	if len(mf.Settings) == 0 || currentValidationMode != nil {
		return nil
	}
	home, _ := os.UserHomeDir()
	var results []portable.Result
	for _, obs := range catalog.InspectAll(home, hostOSFn(), mf.Apps, mf.Settings) {
		results = append(results, obs.Result)
	}
	return results
}

func verifyPortable(v *VerifyResult, results []portable.Result) {
	for _, r := range results {
		item := VerifyItem{Type: "setting", ID: r.ID, Name: r.ModuleID, Reason: r.Reason, Driver: "catalog"}
		switch r.Status {
		case "present":
			item.Status = "pass"
			v.Summary.Pass++
		case "skipped":
			item.Status = "skip"
			v.Summary.Skipped++
		default:
			item.Status = "fail"
			v.Summary.Fail++
			if r.Status == "drift" {
				item.Reason = driver.ReasonConfigDrift
			}
		}
		v.Results = append(v.Results, item)
		v.Summary.Total++
	}
}

// A generation points to the durable undo data. The package store never needs
// to interpret a setting or open a settings backup.
const settingsBackend = "settings"

func settingsBackup(run string, create bool) (string, error) {
	if !strings.HasPrefix(run, "apply-") || filepath.Base(run) != run {
		return "", fmt.Errorf("invalid apply identity")
	}
	root := state.StateDir()
	rel := "backups/" + run + "/settings.json"
	if create {
		if err := os.MkdirAll(root, 0700); err != nil {
			return "", err
		}
		if err := safepath.MkdirParent(root, rel, 0700); err != nil {
			return "", err
		}
	}
	return safepath.Resolve(root, rel)
}

func recordSettings(run string, changes []portable.Change) error {
	path, err := settingsBackup(run, true)
	if err != nil {
		return err
	}
	data, err := json.Marshal(changes)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return fmt.Errorf("settings backup exists or is inaccessible")
	}
	if err = safepath.AtomicWriteFile(path, data, 0600); err != nil {
		return err
	}
	return provision.Write(&provision.Generation{Backend: settingsBackend, RunID: run, Timestamp: time.Now().UTC().Format(time.RFC3339Nano), SettingsSHA256: fmt.Sprintf("%x", sha256.Sum256(data))})
}

func applyPortable(flags ApplyFlags, run string, mf *manifest.Manifest, catalog portable.Catalog, result *ApplyResult) *envelope.Error {
	if len(mf.Settings) == 0 || currentValidationMode != nil {
		return nil
	}
	home, _ := os.UserHomeDir()
	available := make(map[string]bool)
	for _, a := range result.Actions {
		available[a.ID] = a.Status == driver.StatusInstalled || a.Status == driver.StatusPresent
	}
	filter := parseConfigRestoreFilter(flags.RestoreFilter)
	var changes []portable.Change
	var indices []int
	selected := make([]manifest.PortableSetting, 0, len(mf.Settings))
	for _, s := range mf.Settings {
		if !configRestoreFilterIncludes(filter, s.ModuleID) {
			continue
		}
		if flags.Only != "" {
			if _, selected := available[s.AppID]; !selected {
				continue
			}
		}
		selected = append(selected, s)
	}
	for _, obs := range catalog.InspectAll(home, hostOSFn(), mf.Apps, selected) {
		r, c := obs.Result, obs.Change
		if c != nil {
			switch {
			case !flags.EnableRestore:
				r.Status = "skipped"
				r.Reason = "restore_disabled"
			case flags.DryRun:
				r.Status = "planned"
			case !available[r.AppID]:
				r.Status = "skipped"
				r.Reason = "package_unavailable"
			default:
				indices = append(indices, len(result.Settings))
				changes = append(changes, *c)
			}
		}
		result.Settings = append(result.Settings, r)
	}
	if len(changes) == 0 {
		return nil
	}
	if err := recordSettings(run, changes); err != nil {
		return envelope.NewError(envelope.ErrRestoreFailed, "Cannot record previous settings. No portable settings were written.")
	}
	for index, c := range changes {
		item := &result.Settings[indices[index]]
		if err := catalog.Execute(home, hostOSFn(), c, false, false); err != nil {
			item.Status = "failed"
			item.Reason = "setting_write_failed"
		} else {
			item.Status = "applied"
		}
	}
	return nil
}

func undoSettings(flags RollbackFlags, selected []*provision.Generation) (interface{}, *envelope.Error) {
	var header *provision.Generation
	packages := false
	for _, g := range selected {
		if g.Backend == settingsBackend {
			header = g
		} else if g.Native != "" || len(g.AddedRefs) > 0 || len(g.AddedPackages) > 0 {
			packages = true
		}
	}
	if header == nil {
		if len(selected) > 0 {
			flags.reverting = selected[0].RunID
		}
		return rollbackPackages(flags)
	}
	if !flags.EnableRestore {
		return nil, envelope.NewError(envelope.ErrConfirmationRequired, "This run includes preferences. Use --enable-restore to undo the run together.")
	}
	if !flags.DryRun && !flags.Confirm {
		return nil, envelope.NewError(envelope.ErrConfirmationRequired, "Use --confirm to undo this run.")
	}
	path, err := settingsBackup(header.RunID, false)
	if err != nil {
		return nil, envelope.NewError(envelope.ErrRollbackFailed, "The settings backup is unavailable.")
	}
	data, _, err := safepath.ReadRegularFileBounded(path, 8<<20)
	var changes []portable.Change
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != header.SettingsSHA256 || json.Unmarshal(data, &changes) != nil || len(changes) == 0 {
		return nil, envelope.NewError(envelope.ErrRollbackFailed, "Cannot verify the settings backup.")
	}
	home, _ := os.UserHomeDir()
	catalog := portable.Catalog(hostCatalog(nil, resolveRepoRootFn()))
	res := &RollbackResult{Backend: settingsBackend, DryRun: flags.DryRun}
	flags.EnableRestore = false
	if packages {
		preview := flags
		preview.DryRun = true
		raw, e := rollbackPackages(preview)
		if e != nil {
			return raw, e
		}
		res = raw.(*RollbackResult)
	}
	for _, c := range changes {
		s := c.Setting
		r := portable.Result{AppID: s.AppID, ModuleID: s.ModuleID, ID: s.ID, Class: "exact", Status: "planned"}
		if err := catalog.Execute(home, hostOSFn(), c, true, true); err != nil {
			r.Status = "failed"
			r.Reason = "setting_conflict"
			res.Settings = append(res.Settings, r)
			return res, envelope.NewError(envelope.ErrRollbackFailed, "A preference or its catalogue binding changed. No changes were made.")
		}
		res.Settings = append(res.Settings, r)
	}
	if flags.DryRun {
		return res, nil
	}
	res.DryRun = false
	for i := len(changes) - 1; i >= 0; i-- {
		if err := catalog.Execute(home, hostOSFn(), changes[i], true, false); err != nil {
			res.Settings[i].Status = "failed"
			res.Settings[i].Reason = "setting_conflict"
			res.Partial = true
			return res, envelope.NewError(envelope.ErrRollbackFailed, "Cannot restore a previous preference. Package removal did not start.")
		}
		res.Settings[i].Status = "reverted"
	}
	if packages {
		raw, e := rollbackPackages(flags)
		if actual, ok := raw.(*RollbackResult); ok {
			actual.Settings = res.Settings
			res = actual
		}
		if e != nil {
			res.Partial = true
			return res, e
		}
		if res.Partial {
			return res, envelope.NewError(envelope.ErrRollbackFailed, "Some packages could not be removed.")
		}
	}
	g := &provision.Generation{Backend: settingsBackend, RunID: buildRunID("rollback"), Rollback: true, RevertsRunID: header.RunID, Timestamp: time.Now().UTC().Format(time.RFC3339Nano)}
	if err := provision.Write(g); err != nil {
		res.Partial = true
		return res, envelope.NewError(envelope.ErrRollbackFailed, "Cannot record the completed rollback.")
	}
	res.NewGeneration = g.Number
	return res, nil
}
