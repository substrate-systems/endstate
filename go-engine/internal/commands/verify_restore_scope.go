// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// verifyReasonNotRestored marks a verify assertion about a captured value that
// the same run did not restore.
const verifyReasonNotRestored = "not_restored"

// registryValueIdentity names one registry value by its key and its value
// name, kept apart. A value name may hold a backslash, so the joined text
// cannot tell value `B\C` on key `A` from value `C` on key `A\B`.
type registryValueIdentity struct{ key, valueName string }

// names reports whether identity is the value valueName of key, compared as
// the registry compares names. No lower-cased form can serve as a map key:
// Go's lower-casing merges names that the registry keeps apart.
func (identity registryValueIdentity) names(key, valueName string) bool {
	return registryfile.SameKey(identity.key, key) && registryfile.SameValueName(identity.valueName, valueName)
}

// restoredRegistryValues returns the registry-set values an apply run acted
// on. A failed write is included, so verify still reports it.
func restoredRegistryValues(items []restore.RestoreResult) []registryValueIdentity {
	var restored []registryValueIdentity
	for _, item := range items {
		if item.RestoreType == "registry-set" {
			restored = append(restored, registryValueIdentity{key: item.RegistryKey, valueName: item.RegistryValueName})
		}
	}
	return restored
}

// verifySharePath returns the path of a verify entry that leads to a network share, in the
// form in which the check opens it, or "". A path behind a link that cannot be followed counts
// too. In a folder that the person may not open the check itself finds nothing.
func verifySharePath(entry manifest.VerifyEntry) string {
	path, endings := config.ExpandPath(entry.Path), "" // as the check does
	switch entry.Type {
	case "file-exists":
	case "command-exists":
		if path = entry.Command; !strings.ContainsAny(path, `:\/`) {
			return "" // found through PATH
		}
		endings = cmp.Or(os.Getenv("PATHEXT"), ".com;.exe;.bat;.cmd") // Windows tries each of them
	default:
		return ""
	}
	for _, ending := range strings.Split(";"+endings, ";") {
		share, err := modules.LeadsToShare(path + ending)
		if share != "" || err != nil && (runtime.GOOS == "windows" || !errors.Is(err, fs.ErrPermission)) {
			return path
		}
	}
	return ""
}

// verifySharePaths lists the paths to a network share that the verify entries of a manifest
// check. A plan does not check them.
func verifySharePaths(entries []manifest.VerifyEntry) []string {
	var paths []string
	for _, entry := range entries {
		if path := verifySharePath(entry); path != "" && !slices.Contains(paths, path) {
			paths = append(paths, path)
		}
	}
	return paths
}

func verifyShareWarning(paths []string) []CommandWarning {
	if len(paths) == 0 {
		return nil
	}
	return []CommandWarning{{
		Code: restore.ReasonNetworkPathNotChecked,
		Message: fmt.Sprintf("Verify checks paths on a network share: %s. It does not check them with --no-restore, or with --only or a restore filter unless the filter contains %s.",
			strings.Join(paths, ", "), manifestEntriesWord),
	}}
}

// scopeVerifies splits manifest verify entries into those to evaluate and visible skipped
// results. A run without a restore leaves a path on a network share unchecked.
func scopeVerifies(entries []manifest.VerifyEntry, flags VerifyFlags) ([]manifest.VerifyEntry, []VerifyItem) {
	var skipped []VerifyItem
	if flags.NoRestore {
		local := make([]manifest.VerifyEntry, 0, len(entries))
		for _, entry := range entries {
			path := verifySharePath(entry)
			if path == "" {
				local = append(local, entry)
				continue
			}
			skipped = append(skipped, VerifyItem{
				Type: entry.Type, Status: driver.StatusSkipped,
				Reason: restore.ReasonNetworkPathNotChecked, Message: networkPathNotCheckedMessage(path, nil),
			})
		}
		entries = local
	}
	evaluate, notRestored := scopeRestoredVerifies(entries, flags.restoredRegistryValues)
	return evaluate, append(skipped, notRestored...)
}

// scopeRestoredVerifies splits manifest verify entries into those to evaluate
// and visible skipped results. An entry that carries fromModule asserts a value
// captured on the old PC; it holds only after this run restored that value, so
// without that restore it is skipped rather than reported as a failure.
func scopeRestoredVerifies(entries []manifest.VerifyEntry, restored []registryValueIdentity) ([]manifest.VerifyEntry, []VerifyItem) {
	evaluate := make([]manifest.VerifyEntry, 0, len(entries))
	var skipped []VerifyItem
	for _, entry := range entries {
		if entry.FromModule == "" {
			evaluate = append(evaluate, entry)
			continue
		}
		target := entry.Path + `\` + entry.ValueName
		if slices.ContainsFunc(restored, func(identity registryValueIdentity) bool { return identity.names(entry.Path, entry.ValueName) }) {
			evaluate = append(evaluate, entry)
			continue
		}
		skipped = append(skipped, VerifyItem{
			Type: entry.Type, Status: driver.StatusSkipped, Reason: verifyReasonNotRestored,
			Message: fmt.Sprintf("%s was not restored in this run, so its captured value was not checked", target),
		})
	}
	return evaluate, skipped
}

// waitingFolder is a folder that the app makes at its first start.
type waitingFolder struct{ path, app string }

// waitingFolders gives, for each module of which a row waits for a first start, the paths that
// the module checks and in which it restores files. Any other path that is missing, such as the
// program itself, is a failure.
func waitingFolders(rows []planner.ConfigResolution, repoRoot string) (folders []waitingFolder) {
	var catalog map[string]*modules.Module
	for _, row := range rows {
		if row.Reason == nil || *row.Reason != planner.ReasonFirstStartNeeded {
			continue
		}
		if catalog == nil {
			catalog = hostCatalog(nil, repoRoot)
		}
		module := catalog[row.ModuleID]
		_, checks := module.PlatformEntries(hostOSFn())
		for _, check := range checks {
			if check.Type == "file-exists" && slices.ContainsFunc(module.HostRestores(hostOSFn()), func(entry modules.RestoreDef) bool {
				return strings.HasPrefix(declaredPlace(entry.Target)+"/", declaredPlace(check.Path)+"/")
			}) {
				folders = append(folders, waitingFolder{check.Path, moduleLabel(catalog, row.ModuleID)})
			}
		}
	}
	return folders
}

// declaredPlace is a path of a module in the form that makes two spellings of it equal.
func declaredPlace(path string) string {
	return strings.Split(modules.TargetText(hostOSFn(), modules.RestoreDef{Target: path}), "\x00")[1]
}

// notThere reports whether nothing at all is at path. A link that leads nowhere, a file in the
// place of a folder and a folder that nobody may read are something, also on the way to path.
func notThere(path string) bool {
	if modules.WithoutWildcards(path) != path {
		return false // something can have the name and not open
	}
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	for folder := filepath.Dir(path); ; folder = filepath.Dir(folder) {
		if _, err := os.Lstat(folder); errors.Is(err, fs.ErrNotExist) && folder != filepath.Dir(folder) {
			continue
		}
		info, err := os.Stat(folder)
		return err == nil && info.IsDir()
	}
}

// manifestVerifies runs the checks of a setup and lists each of them.
func manifestVerifies(entries []manifest.VerifyEntry, flags VerifyFlags) ([]VerifyItem, *envelope.Error) {
	evaluate, notChecked := scopeVerifies(entries, flags)
	if len(evaluate) == 0 {
		return notChecked, nil
	}
	results, err := runVerifierFn(evaluate, currentValidationMode)
	if err != nil {
		return nil, validationRuntimeIsolationFailure("verify.execution", "verifier", err)
	}
	items := make([]VerifyItem, 0, len(results)+len(notChecked))
	for index, result := range results {
		item := VerifyItem{Type: result.Type, Status: "fail", Message: result.Message}
		waits := slices.IndexFunc(flags.waitingFolders, func(folder waitingFolder) bool {
			return evaluate[index].Type == "file-exists" && evaluate[index].Path == folder.path
		})
		switch {
		case result.Pass:
			item.Status = "pass"
		case waits >= 0 && notThere(config.ExpandPath(evaluate[index].Path)):
			item.Status, item.Reason = driver.StatusSkipped, string(planner.ReasonFirstStartNeeded)
			item.Message = fmt.Sprintf("%s is not there yet. %s makes it at its first start.", flags.waitingFolders[waits].path, flags.waitingFolders[waits].app)
		}
		items = append(items, item)
	}
	return append(items, notChecked...), nil
}
