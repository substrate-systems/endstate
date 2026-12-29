// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// readARPInventoryFn is the command-level seam for hermetic ARP fixtures.
var readARPInventoryFn = arp.Read

// readUninstallListFn is that inventory with what of it could not be read.
var readUninstallListFn = arp.ReadList

// appPresence is the shared package-manager/ARP observation. The package
// manager ledger wins whenever it reports presence; ARP is only a fallback.
type appPresence struct {
	Present bool
	Version string
}

func observeAppPresence(ledgerPresent bool, ledgerVersion string, app manifest.App, inventory []arp.Entry) appPresence {
	if ledgerPresent {
		return appPresence{Present: true, Version: strings.TrimSpace(ledgerVersion)}
	}
	if app.Installed { // see markAppsHere
		return appPresence{Present: true, Version: app.InstalledVersion}
	}
	if app.Fingerprint == nil {
		return appPresence{}
	}
	versions, saved := map[string]bool{}, knownEntry(app)
	for _, entry := range inventory {
		if saved.Is(entry) {
			versions[strings.TrimSpace(entry.DisplayVersion)] = true
		}
	}
	if len(versions) == 0 {
		return appPresence{}
	}
	if want := strings.TrimSpace(app.Version); want != "" && versions[want] {
		return appPresence{Present: true, Version: want}
	}
	if len(versions) == 1 {
		for version := range versions {
			return appPresence{Present: true, Version: version}
		}
	}
	return appPresence{Present: true}
}

// listedEntry gives the entry of an app whose save knows its place in the uninstall list.
func listedEntry(app manifest.App, inventory []arp.Entry) *arp.Entry {
	if at := slices.IndexFunc(inventory, knownEntry(app).Is); at >= 0 {
		return &inventory[at]
	}
	return nil
}

// knownEntry is the uninstall entry of an app of the save, as arp compares it.
func knownEntry(app manifest.App) arp.Known {
	known := arp.Known{Name: app.DisplayName}
	if app.Fingerprint != nil {
		known.Key, known.Publisher, known.Version = app.Fingerprint.Key, app.Fingerprint.Publisher, app.Fingerprint.Version
	}
	return known
}

func appPresent(ledgerPresent bool, app manifest.App, inventory []arp.Entry) bool {
	return observeAppPresence(ledgerPresent, "", app, inventory).Present
}

func sameFingerprintValue(left, right string) bool {
	return strings.EqualFold(strings.TrimSpace(left), strings.TrimSpace(right))
}

// captureFingerprint returns an ARP fingerprint only for the backend-provided
// local ARP identifiers. Display names are never a capture binding key.
func captureFingerprint(localIdentifiers []string, inventory []arp.Entry) *manifest.InstallFingerprint {
	match := captureFingerprintMatch(localIdentifiers, inventory)
	return match
}

func captureInventoryMatches(localIdentifiers []string, inventory []arp.Entry) []int {
	matched := map[int]bool{}
	for _, localIdentifier := range localIdentifiers {
		if strings.TrimSpace(localIdentifier) == "" {
			continue
		}
		for i := range inventory {
			if sameFingerprintValue(localIdentifier, inventory[i].LocalIdentifier) {
				matched[i] = true
			}
		}
	}
	matches := make([]int, 0, len(matched))
	for i := range inventory {
		if matched[i] {
			matches = append(matches, i)
		}
	}
	return matches
}

func captureFingerprintMatch(localIdentifiers []string, inventory []arp.Entry) *manifest.InstallFingerprint {
	var fingerprint *manifest.InstallFingerprint
	versions := map[string]bool{}
	for _, index := range captureInventoryMatches(localIdentifiers, inventory) {
		entry := inventory[index]
		if strings.TrimSpace(entry.Key) == "" || strings.TrimSpace(entry.Publisher) == "" {
			return nil
		}
		if fingerprint == nil {
			fingerprint = &manifest.InstallFingerprint{Key: entry.Key, Publisher: entry.Publisher}
		} else if !sameFingerprintValue(fingerprint.Key, entry.Key) || !sameFingerprintValue(fingerprint.Publisher, entry.Publisher) {
			return nil
		}
		versions[strings.TrimSpace(entry.DisplayVersion)] = true
	}
	if fingerprint == nil {
		return nil
	}
	if len(versions) == 1 {
		for version := range versions {
			fingerprint.Version = version
		}
	}
	return fingerprint
}
