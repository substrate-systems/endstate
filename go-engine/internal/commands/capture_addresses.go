// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/addresses"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// warningInputProvenance reports what capture left out because it has no address that a
// setup file can carry: none at all, or one with a password or a token.
const warningInputProvenance = "input_provenance_unavailable"

// withoutLogins leaves out each app that has an address with a login in one of its texts. It looks at
// everything that is about to be written, so also at what --update takes over.
func withoutLogins(apps []capturedApp) ([]capturedApp, []CommandWarning) {
	kept := make([]capturedApp, 0, len(apps))
	var warnings []CommandWarning
	for _, app := range apps {
		if !appHoldsLogin(app) {
			kept = append(kept, app)
			continue
		}
		warnings = append(warnings, leftOutForLogin(app.ID))
	}
	return kept, warnings
}

func withoutPortableSource(id string) CommandWarning {
	if addresses.HoldsLogin(id) {
		return leftOutForLogin(id)
	}
	return CommandWarning{Code: warningInputProvenance, Message: "Package " + id + " has no portable immutable source; its native runtime reference was omitted."}
}

func leftOutForLogin(name string) CommandWarning {
	if addresses.HoldsLogin(name) {
		name = "without a usable name"
	}
	return CommandWarning{Code: warningInputProvenance,
		Message: "Package " + name + " was left out, because its address can hold a password or a token. Add it again with an address without one."}
}

// leaveOutSavedLogins does the same with an earlier save that a run writes again.
func leaveOutSavedLogins(save *manifest.Manifest) (warnings []CommandWarning) {
	save.Apps = slices.DeleteFunc(save.Apps, func(app manifest.App) bool {
		holds := appHoldsLogin(savedAppOf(app).capturedApp)
		if holds {
			warnings = append(warnings, leftOutForLogin(app.ID))
		}
		return holds
	})
	for i := range save.LeftOut {
		save.LeftOut[i].Also = slices.DeleteFunc(save.LeftOut[i].Also, listedWithLogin)
	}
	for _, list := range []*[]manifest.LeftOutApp{&save.LeftOut, &save.UnreadApps} {
		*list = slices.DeleteFunc(*list, listedWithLogin)
	}
	save.WaitingApps = slices.DeleteFunc(save.WaitingApps, func(w manifest.WaitingApp) bool {
		holds := waitsWithLogin(w)
		if app, ok := w.Entry(); holds && ok {
			warnings = append(warnings, leftOutForLogin(app.ID))
		}
		return holds
	})
	return warnings
}

// waitsWithLogin says the same of an app that waits, and of the entry that it can be.
func waitsWithLogin(w manifest.WaitingApp) bool {
	app, ok := w.Entry()
	return listedWithLogin(w.MayBe) || ok && appHoldsLogin(savedAppOf(app).capturedApp)
}

func listedWithLogin(app manifest.LeftOutApp) bool {
	return addresses.HoldsLogin(app.Ref) || addresses.HoldsLogin(app.Name) || slices.ContainsFunc(app.Also, listedWithLogin)
}

// saveHoldsLogin says that an address of save holds a login. It does not look at the other texts of an app: an earlier
// version looked at no version and no publisher, and a save with a login there is still the one of the person.
func saveHoldsLogin(save *manifest.Manifest) bool {
	home, _ := homeWithoutLogins(save.HomeManager)
	holds := func(app manifest.App) bool {
		return holdsLogin(app.Refs, app.ID, app.DisplayName, app.Source)
	}
	return home != save.HomeManager || slices.ContainsFunc(slices.Concat(save.LeftOut, save.UnreadApps), listedWithLogin) ||
		slices.ContainsFunc(save.WaitingApps, func(w manifest.WaitingApp) bool {
			app, ok := w.Entry()
			return listedWithLogin(w.MayBe) || ok && holds(app)
		}) || slices.ContainsFunc(save.Apps, holds)
}

// hideLogins empties what a row would show of an address with a login. Only a saved app can have one.
func (row *ScanApp) hideLogins() {
	texts := []*string{&row.Ref, &row.Name}
	if row.Saved != nil {
		texts = append(texts, &row.Saved.Ref, &row.Saved.ID)
	}
	for _, text := range texts {
		if addresses.HoldsLogin(*text) {
			*text = ""
		}
	}
}

// appHoldsLogin looks at every text of an app that a source gives, also at one that a save, an event or an answer shows
// only in some cases. Left out are the words of a person in manual, and the places on this computer that nobody shows.
func appHoldsLogin(app capturedApp) bool {
	texts := slices.Concat([]string{app.ID, app.Name, app.Source, app.Driver, app.Backend, app.Version, app.InstalledVersion,
		app.SeenVersion, app.SeenSource, app.detectedID, app.storePackage, app.seenRef, app.bareRef, app.exact}, app.formerRefs, app.macNames)
	for _, names := range app.Equivalents {
		texts = append(texts, names...)
	}
	if app.Fingerprint != nil {
		texts = append(texts, app.Fingerprint.Key, app.Fingerprint.Publisher, app.Fingerprint.Version)
	}
	if app.Manual != nil {
		texts = append(texts, app.Manual.VerifyPath)
		if from := app.Manual.From; from != nil {
			texts = append(texts, from.SHA256, from.Program)
		}
	}
	if app.Download != nil {
		texts = append(texts, app.Download.Texts()...)
	}
	for _, entry := range slices.Concat(app.entries, app.namesakes) {
		texts = append(texts, entry.LocalIdentifier, entry.Key, entry.DisplayName, entry.DisplayVersion, entry.Publisher)
	}
	for _, one := range slices.Concat(app.macCask, []macCopy{app.macApp}) {
		texts = append(texts, one.saved, one.app.Name, one.app.BundleID, one.app.Version, one.app.Path, one.app.Place)
	}
	return holdsLogin(app.Refs, texts...)
}

// emitDetected says that app was found, unless it is left out for a login in one of its texts.
func emitDetected(emitter *events.Emitter, app capturedApp, ref, driver, name string) {
	if !appHoldsLogin(app) && !holdsLogin(nil, ref, name) {
		emitter.EmitItem(ref, driver, "present", "detected", "Detected "+name, name)
	}
}

// discoveryWithoutLogins is what an event and an answer show of result.
func discoveryWithoutLogins(result discovery.Result) discovery.Result {
	result.Resolved = withoutLoginRows(result.Resolved)
	result.Settings = withoutLoginRows(result.Settings)
	result.Unresolved = withoutLoginRows(result.Unresolved)
	result.Warnings = withoutLoginRows(result.Warnings)
	return result
}

func withoutLoginRows[Row any](rows []Row) []Row {
	return slices.DeleteFunc(slices.Clone(rows), func(row Row) bool {
		var fields any
		data, err := json.Marshal(row)
		return err != nil || json.Unmarshal(data, &fields) != nil || holdsLoginInside(fields)
	})
}

func holdsLogin(refs map[string]string, others ...string) bool {
	return slices.ContainsFunc(slices.AppendSeq(others, maps.Values(refs)), addresses.HoldsLogin)
}

// homeWithoutLogins gives the Home Manager declaration without what holds an address with a
// login. A flake or a configuration is one address and goes whole. Settings lose only the
// program or the file that has it.
func homeWithoutLogins(home *manifest.HomeManagerConfig) (*manifest.HomeManagerConfig, []CommandWarning) {
	if home == nil {
		return nil, nil
	}
	warn := func(what string) []CommandWarning {
		return []CommandWarning{{Code: warningInputProvenance, Message: "The Home Manager " + what + " left out, because an address there can hold a password or a token. Add it again without one."}}
	}
	if addresses.HoldsLogin(home.Flake) || addresses.HoldsLogin(home.Config) {
		return nil, warn("configuration was")
	}
	for _, secret := range home.Secrets {
		if addresses.HoldsLogin(secret.Name) || addresses.HoldsLogin(secret.Path) {
			return nil, warn("configuration was")
		}
	}
	if home.Settings == nil {
		return home, nil
	}
	data, err := json.Marshal(home.Settings)
	if err != nil {
		return nil, warn("settings were")
	}
	var fields map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber() // a number stays as it was written
	if err := decoder.Decode(&fields); err != nil {
		return nil, warn("settings were")
	}
	var left []string
	for name, value := range fields {
		if parts, ok := value.(map[string]any); ok && (name == "programs" || name == "files") {
			for part, inner := range parts {
				if holdsLoginInside(part) || holdsLoginInside(inner) {
					delete(parts, part)
					left = append(left, partName(name, part))
				}
			}
			continue
		}
		if holdsLoginInside(value) {
			delete(fields, name)
			left = append(left, name)
		}
	}
	if len(left) == 0 {
		return home, nil
	}
	sort.Strings(left)
	warnings := warn(fmt.Sprintf("settings %s were", strings.Join(left, ", ")))
	kept := *home
	kept.Settings = new(manifest.HomeManagerSettings)
	if data, err = json.Marshal(fields); err != nil || json.Unmarshal(data, kept.Settings) != nil {
		return nil, warnings
	}
	return &kept, warnings
}

func partName(field, part string) string {
	if addresses.HoldsLogin(part) {
		return field
	}
	return field + "." + part
}

func holdsLoginInside(value any) bool {
	switch v := value.(type) {
	case string:
		return addresses.HoldsLogin(v)
	case []any:
		for _, inner := range v {
			if holdsLoginInside(inner) {
				return true
			}
		}
	case map[string]any:
		for name, inner := range v {
			if addresses.HoldsLogin(name) || holdsLoginInside(inner) {
				return true
			}
		}
	}
	return false
}
