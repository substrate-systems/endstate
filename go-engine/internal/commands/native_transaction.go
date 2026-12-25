// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver/apt"
	"github.com/Artexis10/endstate/go-engine/internal/driver/dnf5"
	"github.com/Artexis10/endstate/go-engine/internal/driver/native"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// Privileged receipts never come from the user's state, a profile or a bundle.
const nativeReceipts = "/var/lib/endstate/native"

type nativeResult struct {
	Instances  map[string]string `json:"instances,omitempty"`
	StateRunID string            `json:"stateRunId,omitempty"`
	Status     string            `json:"status"`
	Effects    []native.Effect   `json:"effects"`
	Digest     string            `json:"digest"`
	Undo       bool              `json:"undo"`
}

// nativeRefs are the catalogue refs that native accepts on this distribution.
// A host alias alone only proves presence. Installation requires the
// catalogue ref itself or an explicit distribution variant.
func nativeRefs(catalog map[string]*modules.Module, data modules.NativeCatalog, prefs modules.Preferences, release distro.Release) map[string]bool {
	eligible := map[string]bool{}
	for _, mod := range catalog {
		p := mod.PlatformFor("linux")
		if p == nil || p.Install == nil || p.Class != modules.ClassExact || p.Install.RequiresUnfree {
			continue
		}
		i := p.Install
		if i.Driver == modules.NativeDriver || slices.Contains(p.Equivalents[string(release.Manager)], i.Ref) {
			eligible[i.Ref] = true
		}
		for _, v := range data.Variants {
			if v.Ref == i.Ref && v.Distribution == release.ID && v.Release == release.Version {
				eligible[i.Ref] = true
			}
		}
	}
	for _, options := range prefs.Alternatives {
		for _, option := range options {
			if i := option.Install; i != nil && i.Driver == modules.NativeDriver && !i.RequiresUnfree {
				eligible[i.Ref] = true
			}
		}
	}
	return eligible
}

func nativeRequests(refs string, release distro.Release) ([]string, error) {
	root := resolveRepoRootFn()
	if root == "" {
		return nil, fmt.Errorf("this engine finds no catalogue: %w", native.ErrCatalog)
	}
	if os.Geteuid() == 0 {
		if err := native.CheckCatalog(root); err != nil {
			return nil, err
		}
	}
	catalog, err := modules.GetCatalog(root)
	if err != nil {
		return nil, err
	}
	data, err := modules.LoadNative(root)
	if err != nil {
		return nil, err
	}
	prefs, err := modules.LoadPreferences(root, "linux", "", catalog)
	if err != nil {
		return nil, err
	}
	eligible := nativeRefs(catalog, data, prefs, release)
	var requests []string
	for _, ref := range strings.Split(refs, ",") {
		t := data.Target(ref, release, runtime.GOARCH)
		if !eligible[ref] || t.Architecture == "" {
			return nil, fmt.Errorf("no native catalogue target for %q on this distribution", ref)
		}
		names := t.Names()
		if len(t.Packages) > 0 {
			// A person who has a part of the group, such as only the compiler, needs the rest.
			installed, err := newHostPackagesFn().Installed(release.Manager, names)
			if err != nil {
				return nil, fmt.Errorf("cannot read which packages of %q are installed: %w", ref, err)
			}
			names = slices.DeleteFunc(slices.Clone(names), func(name string) bool { _, there := installed[name]; return there })
		}
		requests = append(requests, names...)
	}
	if len(requests) == 0 {
		return nil, errors.New("these packages are installed already, so there is nothing to install")
	}
	return requests, nil
}

func readNativeReceipt(id string, manager distro.Manager) ([]string, *nativeResult, error) {
	if !strings.HasPrefix(id, "native-") || filepath.Base(id) != id {
		return nil, nil, errors.New("invalid native run ID")
	}
	bytes, _, err := safepath.ReadRegularFileBounded(filepath.Join(nativeReceipts, id+".json"), 4<<20)
	var receipt nativeResult
	if err != nil || json.Unmarshal(bytes, &receipt) != nil || receipt.StateRunID != id || receipt.Status != "installed" || receipt.Undo || len(receipt.Effects) == 0 {
		return nil, nil, errors.New("no active native installation for this run ID")
	}
	var names []string
	for _, effect := range receipt.Effects {
		if effect.Action != "Install" {
			return nil, nil, errors.New("invalid native installation receipt")
		}
		switch {
		case manager == distro.DNF && effect.NEVRA != "" && effect.Deb == "":
			names = append(names, effect.NEVRA)
		case manager == distro.APT && effect.Deb != "" && effect.NEVRA == "":
			names = append(names, effect.Deb)
		default:
			return nil, nil, errors.New("the installation receipt is for a different package manager")
		}
	}
	return names, &receipt, nil
}

func saveNativeReceipt(result nativeResult) error {
	data, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return safepath.AtomicWriteFile(filepath.Join(nativeReceipts, result.StateRunID+".json"), data, 0600)
}

func prepareNative(ctx context.Context, manager distro.Manager, requests []string, previous *nativeResult) (*native.Transaction, error) {
	switch manager {
	case distro.APT:
		var installation *apt.Installation
		if previous != nil {
			installation = &apt.Installation{Effects: previous.Effects, Instances: previous.Instances}
		}
		return apt.Prepare(ctx, requests, installation)
	case distro.DNF:
		tx, err := dnf5.Prepare(ctx, requests, previous != nil)
		if err != nil {
			return nil, err
		}
		return &native.Transaction{Packages: tx.Packages, Digest: tx.Digest, Commit: tx.Commit, Close: tx.Close, Verify: dnf5.Verify, MissingKeys: tx.MissingKeys}, nil
	default:
		return nil, native.ErrUnavailable
	}
}

// RunNative is the only package command that can replay a host transaction.
// There is no elevation path or manifest processing here.
func RunNative(refs, run, approval string, dry bool) (interface{}, *envelope.Error) {
	if (refs == "") == (run == "") || dry == (approval != "") || currentValidationMode != nil {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "Choose one catalogue request or native run ID and either preview or approve the exact transaction.")
	}
	release, err := distro.New().Release()
	if runtime.GOOS != "linux" || err != nil || (release.Manager != distro.DNF && release.Manager != distro.APT) {
		return nil, envelope.NewError(envelope.ErrConvergenceUnsupported, "Native changes need DNF5 or APT with python3-apt. No packages changed.")
	}
	undo := run != ""
	request := []string{"--ref", refs}
	if undo {
		request = []string{"--run-id", run}
	}
	failure := envelope.ErrInstallFailed
	if undo {
		failure = envelope.ErrRollbackFailed
	}
	if !dry || undo {
		if os.Geteuid() != 0 {
			return nil, envelope.NewError(failure, "Native changes and their receipts require existing administrator privileges.").
				WithRemediation(nativeRemediation(request))
		}
		if err := native.CheckStateDir(nativeReceipts); err != nil {
			return nil, envelope.NewError(failure, err.Error())
		}
		unlock, e := lockStateDir(nativeReceipts)
		if e != nil {
			return nil, e
		}
		defer unlock()
	}
	var requests []string
	var previous *nativeResult
	if undo {
		requests, previous, err = readNativeReceipt(run, release.Manager)
	} else {
		requests, err = nativeRequests(refs, release)
	}
	if err != nil {
		failed := envelope.NewError(failure, err.Error())
		if errors.Is(err, native.ErrCatalog) {
			failed = failed.WithRemediation(nativeRemediation(request))
		}
		return nil, failed
	}
	ctx := context.Background()
	tx, err := prepareNative(ctx, release.Manager, requests, previous)
	if err != nil {
		failed := envelope.NewError(failure, err.Error())
		if needs := (*native.UpdateFirst)(nil); errors.As(err, &needs) {
			failed = failed.WithRemediation(nativeUpdateFirst(release.Manager, needs, request))
		} else if missing := (*native.NotFound)(nil); errors.As(err, &missing) {
			data, _ := modules.LoadNative(resolveRepoRootFn())
			failed = nativeNotFound(failure, missing, refs, func(ref string) []string { return data.Target(ref, release, runtime.GOARCH).Names() })
		}
		return nil, failed
	}
	if tx.Close != nil {
		defer tx.Close()
	}
	if previous != nil {
		observed, err := tx.Verify(ctx, previous.Effects)
		if err != nil || !maps.Equal(observed, previous.Instances) {
			return nil, envelope.NewError(failure, "The installed packages changed after setup or cannot be verified. No packages were removed.")
		}
	}
	// Bind the receipt as well as the approved packages when undoing a run.
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(run+"\x00"+tx.Digest)))
	result := nativeResult{StateRunID: run, Status: "preview", Undo: undo, Digest: digest, Effects: tx.Packages}
	keys, err := findMissingKeys(ctx, tx, release)
	if err != nil {
		return nil, envelope.NewError(failure, err.Error()+". No packages changed.")
	}
	if dry {
		return nativeAnswer{nativeResult: result, NextCommand: nativeApproval(request, digest, keys), MissingKeys: keys.ids}, nil
	}
	if approval != digest {
		result.Status = "changed"
		return result, envelope.NewError(failure, "The approved native transaction does not match. Preview it again.").
			WithRemediation(nativeRemediation(request))
	}
	if len(keys.ids) > 0 {
		remediation := "Add this key as the source of the packages says, then make the preview again."
		if line := nativeApproval(request, digest, keys); line != "" {
			remediation = "Add the key that the distribution brought, then install: " + line
		}
		return result, envelope.NewError(failure, keys.String()+". No packages changed.").WithRemediation(remediation)
	}
	if !undo {
		result.StateRunID = "native-" + envelope.RunStamp(time.Now())
	}
	result.Status = "pending"
	if saveNativeReceipt(result) != nil {
		return nil, envelope.NewError(failure, "Cannot save the native installation receipt. No packages changed.")
	}
	if err = tx.Commit(ctx, tx.Digest); err != nil {
		result.Status = "failed"
		if errors.Is(err, native.ErrUncertain) {
			result.Status = "unknown"
		} else if previous != nil {
			if saveNativeReceipt(*previous) != nil {
				return result, envelope.NewError(failure, "Replay did not start. The previous installation receipt could not be restored.")
			}
			return result, envelope.NewError(failure, err.Error())
		}
		if saveNativeReceipt(result) != nil {
			return result, envelope.NewError(failure, "Replay failed and the receipt remains pending. Check the system history.")
		}
		return result, envelope.NewError(failure, err.Error())
	}
	if result.Instances, err = tx.Verify(ctx, result.Effects); err != nil {
		result.Status = "unknown"
		if saveNativeReceipt(result) != nil {
			return result, envelope.NewError(failure, "Verification failed and the receipt remains pending. Check the system history.")
		}
		return result, envelope.NewError(failure, err.Error())
	}
	result.Status = "installed"
	if undo {
		result.Status = "undone"
	}
	if err = saveNativeReceipt(result); err != nil {
		return result, envelope.NewError(failure, "Packages changed, but the native receipt could not be finalized. Check the system history.")
	}
	answer := nativeAnswer{nativeResult: result}
	if !undo {
		answer.NextCommand = nativeLine("--run-id", result.StateRunID, "--dry-run")
	}
	return answer, nil
}
