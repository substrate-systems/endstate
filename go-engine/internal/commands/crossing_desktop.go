// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/migration"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// The messages of a saved Windows value of a desktop setting that stays.
const (
	staysForDesktop = "Endstate sets this setting of %s only in a running KDE Plasma session that it supports."
	staysOwnChoice  = "Your own choice in KDE Plasma stays, because the saved value is the one that Windows starts with."
	staysUnusable   = "Endstate cannot use the saved value of this setting of %s, so it does not come."
	staysThisRun    = "KDE Plasma can take this setting of %s, but this run does not set it."
	staysRefused    = "Endstate cannot set this setting of %s in KDE Plasma now."
)

// takeDesktopValues turns each registry value of saved that a module brings to the desktop of this
// computer into a config set of mf, so that it is planned, set, checked and undone as any other.
// It makes none when the desktop has the value already or keeps another one. It gives the Windows
// modules of which a value comes, is there, or gives way to a choice of the person.
func (o *restoreEntryOwners) takeDesktopValues(mf *manifest.Manifest, saved *manifest.SavedElsewhere, catalog map[string]*modules.Module, goos string) (comes []string) {
	if goos != modules.PlatformLinux || hostOSFn() != goos || o.away || currentValidationMode != nil {
		return nil
	}
	ctx, decided := desktopSettingsContext(context.Background()), map[string][]*modules.FromWindowsDef{}
	for _, value := range modules.WindowsValues(catalog, goos) {
		from, folder := value.From, bundle.SavedFolder(saved, value.From.Module)
		if folder == "" || slices.ContainsFunc(slices.Concat(mf.ConfigCaptures, saved.ConfigCaptures), func(set manifest.ConfigCapture) bool { return set.ModuleID == value.Module.ID }) {
			continue // the save has what the desktop itself had
		}
		file := folder + "/registry-values.json"
		all, err := o.registryValues(file)
		var found []bundle.CapturedRegistryValue
		for _, entry := range all {
			if from.Names(entry.Key, entry.ValueName) {
				found = append(found, entry)
			}
		}
		exists := slices.ContainsFunc(found, func(entry bundle.CapturedRegistryValue) bool { return entry.Existed })
		if err != nil { // then only the setup itself can say that the save has the value
			exists = slices.ContainsFunc(saved.Restore, func(entry manifest.RestoreEntry) bool { return isRegistryValue(entry, from) })
		}
		if !exists {
			continue
		}

		name := appName(from.Module, catalog[from.Module])
		item := manifest.Staying{
			ModuleID: from.Module, Path: from.Key + `\` + from.ValueName, Reason: manifest.StaysNoPlace,
			Message: fmt.Sprintf(staysUnusable, name), Crossing: desktopSetOf(value, "").CaptureID,
		}
		there := false
		to, start, usable := int64(0), false, false
		if len(found) == 1 {
			to, start, usable = from.Convert(found[0].ValueType, found[0].Data)
		}
		if usable {
			seen := lookAtDesktop(ctx, value, to, start)
			if seen.elsewhere {
				continue
			}
			there = seen.there
			switch {
			case seen.keepsOwn:
				item.Message = staysOwnChoice
			case seen.ready:
				item.Message = fmt.Sprintf(staysThisRun, name)
			default:
				item.Message = strings.TrimSpace(fmt.Sprintf(staysRefused, name) + " " + seen.message)
			}
			if !there && !seen.keepsOwn {
				set := desktopSetOf(value, seen.version)
				set.PayloadRoot = file
				set.Crossed = &manifest.CrossedSetting{Payload: integerPayload(to), Ready: seen.ready, Message: seen.message}
				sum := sha256.Sum256(set.Crossed.Payload)
				set.PayloadManifest = []manifest.PayloadManifestEntry{{
					RelativePath: bundle.PortableSource(value.Generation().Restore[0].Source), Size: int64(len(set.Crossed.Payload)), SHA256: hex.EncodeToString(sum[:]),
				}}
				mf.ConfigCaptures = append(slices.Clone(mf.ConfigCaptures), set)
			}
			if there || seen.keepsOwn || seen.ready {
				comes = append(comes, from.Module)
			}
		}

		decided[file] = append(decided[file], from)
		mf.Staying = slices.DeleteFunc(slices.Clone(mf.Staying), func(other manifest.Staying) bool {
			cut := strings.LastIndex(other.Path, `\`)
			return other.ModuleID == from.Module && cut > 0 && from.Names(other.Path[:cut], other.Path[cut+1:]) ||
				other.ModuleID == from.Module && other.Path == file && err == nil && saysAll(all, decided[file], saved.Restore)
		})
		if !there {
			mf.Staying = append(mf.Staying, item)
		}
		left := map[string]bool{}
		mf.Restore = slices.DeleteFunc(slices.Clone(mf.Restore), func(entry manifest.RestoreEntry) bool {
			if isRegistryValue(entry, from) {
				return true
			}
			left[entry.LegacyCaptureID] = true
			return false
		})
		mf.LegacyConfigLanes = slices.DeleteFunc(slices.Clone(mf.LegacyConfigLanes), func(lane manifest.LegacyConfigLane) bool {
			return lane.ModuleID == from.Module && !left[lane.CaptureID]
		})
	}
	return comes
}

// registryValues reads the registry values that the save has in file. A save without the file has none.
func (o *restoreEntryOwners) registryValues(file string) (values []bundle.CapturedRegistryValue, err error) {
	data, err := o.savedFile(restore.RestoreAction{Type: "copy", Source: "./" + file})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &values)
	}
	return values, err
}

// isRegistryValue reports whether entry writes the registry value of from.
func isRegistryValue(entry manifest.RestoreEntry, from *modules.FromWindowsDef) bool {
	return entry.Type == "registry-set" && entry.FromModule == from.Module && from.Names(entry.Key, entry.ValueName)
}

// saysAll reports whether decided and the entries name each value of a saved file, so that the
// file needs no item of its own.
func saysAll(values []bundle.CapturedRegistryValue, decided []*modules.FromWindowsDef, entries []manifest.RestoreEntry) bool {
	return !slices.ContainsFunc(values, func(value bundle.CapturedRegistryValue) bool {
		return value.Existed && !slices.ContainsFunc(decided, func(from *modules.FromWindowsDef) bool { return from.Names(value.Key, value.ValueName) }) &&
			!slices.ContainsFunc(entries, func(entry manifest.RestoreEntry) bool {
				return entry.Type == "registry-set" && registryfile.SameKey(entry.Key, value.Key) && registryfile.SameValueName(entry.ValueName, value.ValueName)
			})
	})
}

// seenOnDesktop is what the desktop of this computer says about a value from Windows.
type seenOnDesktop struct {
	elsewhere bool // another desktop, or none, is here
	there     bool // the desktop has the value already
	keepsOwn  bool // the person has another value, which the start value of Windows does not replace
	ready     bool // the desktop can take the value now
	message   string
	version   string
}

// lookAtDesktop compares the value to with what the desktop has. start says that it is the one
// that Windows starts with. It writes nothing.
func lookAtDesktop(ctx context.Context, value modules.WindowsValue, to int64, start bool) (seen seenOnDesktop) {
	target, backend := value.Target(), desktopSettingsBackend
	var observed desktopsettings.Observation
	var err error
	// The release decides before the read, because another one can store the value in another way.
	if seen.version, err = desktopsettings.Release(ctx, backend, target); err == nil && seen.version != "" {
		if _, unserved := modules.SelectGeneration(value.Set, modules.NewVersionEvidence(seen.version)); unserved != nil {
			seen.message, _ = modules.UnservedDesktop(value.Set, target.Backend(), seen.version)
			return seen
		}
	}
	if err == nil {
		observed, err = desktopsettings.Read(ctx, backend, target)
	}
	own := observed.User
	switch {
	case errors.Is(err, desktopsettings.ErrNoSession) && !plasmaWaitsForSession():
		seen.elsewhere = true
		return seen
	case errors.Is(err, desktopsettings.ErrUnsupported) && start:
		seen.keepsOwn = true // such as a number with a fraction
		return seen
	case err != nil:
	case own.Present && *own.Integer == to:
		seen.there = true
		return seen
	case own.Present && start:
		seen.keepsOwn = true
		return seen
	default:
		if checker, ok := backend.(desktopsettings.PlanChecker); ok {
			err = checker.CheckPlan(ctx, target, own, desktopsettings.Value{Type: "integer", Present: true, Integer: &to})
		}
		if err == nil && !own.Present && to == *value.From.Default { // no system file says otherwise
			seen.there = true
			return seen
		}
	}
	if err != nil {
		if failure, ok := classifyConfigRestoreDesktopFailure(err); ok {
			seen.message = "Cause: " + failure.Cause
		}
		return seen
	}
	seen.ready = true
	seen.message = fmt.Sprintf("The setting from Windows is %d in KDE Plasma.", to)
	if own.Present {
		seen.message += fmt.Sprintf(" It replaces your own value %d.", *own.Integer)
	}
	if observed.NextSignIn {
		seen.message += " " + nextSignInWarning
	}
	return seen
}

// plasmaWaitsForSession reports that KDE Plasma is installed and no other desktop runs.
func plasmaWaitsForSession() bool {
	running := os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != ""
	desktop := os.Getenv("XDG_CURRENT_DESKTOP")
	return desktopShellInstalledFn("plasmashell") && (!running || desktop == "" || slices.Contains(strings.Split(desktop, ":"), "KDE"))
}

// desktopSetOf gives the config set of value, without its content. Windows has no such set, so its
// facts are those of the module and the desktop here.
func desktopSetOf(value modules.WindowsValue, version string) manifest.ConfigCapture {
	module, generation := value.Module, value.Generation()
	detector := module.Config.InstanceDetectors[0]
	instance := modules.StableInstanceID(module.ID, detector.ID, value.Target().Identity())
	evidence := modules.NewVersionEvidence(version)
	return manifest.ConfigCapture{
		CaptureID: bundle.CaptureID(module.ID, value.Set.ID, instance), ModuleID: module.ID, ConfigSetID: value.Set.ID, SourcePlatform: module.Platform,
		SourceInstance: manifest.ConfigSourceInstance{
			ID: instance, DetectorID: detector.ID, RawVersion: evidence.Raw, NormalizedVersion: evidence.Normalized,
			Evidence: &manifest.ConfigSourceInstanceEvidence{Type: "desktop", Backend: value.Target().Backend(), Platform: module.Platform},
		},
		SourceGeneration: generation.ID, SourceGenerationFingerprint: generation.Fingerprint,
		CaptureModule: manifest.CaptureModuleProvenance{SchemaVersion: module.AuthoredSchemaVersion(), ContentHash: module.Revision},
	}
}

// integerPayload is the saved form of a whole number.
func integerPayload(number int64) []byte {
	data, _ := desktopsettings.Encode(desktopsettings.Value{Type: "integer", Present: true, Integer: &number})
	return data
}

// stage copies the payload of the source to a folder for request.
func (s configRestoreSource) stage(ctx context.Context, request migration.StageRequest) (*migration.StageResult, error) {
	request.PayloadRoot, request.PayloadManifest = s.payloadRoot, s.payloadManifest
	if s.crossed != nil {
		folder, err := os.MkdirTemp(request.TempParent, safepath.Mine(setPreviewPrefix))
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(folder)
		file := filepath.Join(folder, filepath.FromSlash(s.payloadManifest[0].RelativePath))
		if err := os.WriteFile(file, s.crossed.Payload, 0o600); err != nil {
			return nil, err
		}
		request.PayloadRoot = folder
	}
	return stageConfigRestoreSetFn(ctx, request)
}

// withoutPlaced leaves out of staying each value that a config set set, or would set. placed says
// that of a set.
func withoutPlaced(staying []manifest.Staying, placed func(captureID string) bool) []manifest.Staying {
	return slices.DeleteFunc(slices.Clone(staying), func(item manifest.Staying) bool { return item.Crossing != "" && placed(item.Crossing) })
}

// placedByRun reports the config sets that a run set or would set.
func placedByRun(resolutions []planner.ConfigResolution) func(captureID string) bool {
	placed := map[string]bool{}
	for _, set := range resolutions {
		placed[set.CaptureID] = set.Status == planner.StatusPlanned || set.Status == planner.StatusRestored ||
			set.Status == planner.StatusSkipped && set.Reason != nil && *set.Reason == planner.ReasonAlreadyUpToDate
	}
	return func(captureID string) bool { return placed[captureID] }
}

// placedByPlan reports the config sets that a run of this selection would set.
func placedByPlan(mf *manifest.Manifest, selection *restoreSelection) func(captureID string) bool {
	placed := map[string]bool{}
	for _, set := range mf.ConfigCaptures {
		selected := selection.capture(set.CaptureID)
		placed[set.CaptureID] = set.Crossed != nil && set.Crossed.Ready && (selected == nil || *selected)
	}
	return func(captureID string) bool { return placed[captureID] }
}
