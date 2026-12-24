// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/base64"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/appicon"
)

// AppLook is what a screen shows of an installed app beside its name. A part that is
// not known is absent.
type AppLook struct {
	Version string `json:"version,omitempty"`
	Maker   string `json:"maker,omitempty"`
	Icon    string `json:"icon,omitempty"` // a small PNG as a data address
}

// Seams for tests, so that they read no icon of this computer.
var (
	displayIconFn  = appicon.FromDisplayIcon
	flatpakIconFn  = appicon.FromFlatpak
	flatpakMakerFn = appicon.FlatpakMaker
	nixIconFn      = appicon.FromNix
)

// maxIconBytes limits all icons of one answer.
const maxIconBytes = 8 << 20

// maxIconTime limits the reading of all icons, also of those that are refused. It is a variable for
// tests.
var maxIconTime = 10 * time.Second

// lookReader reads the maker and the icon of apps from what is on this computer. An app
// without an icon is normal, so a failure is not reported.
type lookReader struct {
	left int // the bytes that are left for icons
	end  time.Time
}

func newLookReader(icons bool) *lookReader {
	if !icons {
		return &lookReader{}
	}
	return &lookReader{left: maxIconBytes, end: time.Now().Add(maxIconTime)}
}

func (r *lookReader) mayRead() bool {
	if time.Now().After(r.end) {
		r.left = 0 // no later icon either, as in read
	}
	return r.left > 0
}

func (r *lookReader) read(app capturedApp) (maker, address string) {
	var icon []byte
	switch {
	case app.SeenSource == "flatpak":
		ref := leftOutEntry(app).Ref
		maker, _ = flatpakMakerFn(ref)
		if r.mayRead() {
			icon, _ = flatpakIconFn(ref)
		}
	case len(app.storePaths) > 0 && r.mayRead():
		icon, _ = nixIconFn(app.storePaths)
	}
	for _, entry := range app.entries {
		if maker == "" {
			maker = strings.TrimSpace(entry.Publisher)
		}
		if icon == nil && entry.DisplayIcon != "" && r.mayRead() {
			icon, _ = displayIconFn(entry.DisplayIcon)
		}
	}
	if len(icon) > r.left {
		r.left = 0 // no later icon either, so that the rows with icons are the first ones
	} else if icon != nil {
		r.left -= len(icon)
		address = "data:image/png;base64," + base64.StdEncoding.EncodeToString(icon)
	}
	return maker, address
}

// captureLooks gives, by ID, what the answer of a capture shows of each app that is on
// this computer. A file for others holds no version of this computer and nothing that
// only its uninstall list knows, and its answer keeps to that. A transfer file has none
// of it, and a validation run may not read the icons of the person.
func captureLooks(flags CaptureFlags, apps []capturedApp) map[string]AppLook {
	looks := map[string]AppLook{}
	if flags.Portable || currentValidationMode != nil {
		return looks
	}
	forOthers, reader := flags.Share || flags.Sanitize, newLookReader(flags.Icons)
	for _, app := range apps {
		if !app.Installed || forOthers && app.SeenSource == "uninstall_list" {
			continue
		}
		look := AppLook{Version: app.SeenVersion}
		if forOthers {
			look.Version = ""
		}
		look.Maker, look.Icon = reader.read(app)
		looks[app.ID] = look
	}
	return looks
}
