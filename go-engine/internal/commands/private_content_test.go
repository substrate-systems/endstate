// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// The page tells a person which settings can hold a login, and the list makes Endstate suggest a password for
// them. An app that only one of the two names gets no suggestion, or one that nothing explains.
func TestThePageAndTheSuggestionNameTheSameApps(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "what-a-save-holds.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, named, found := strings.Cut(strings.ReplaceAll(string(page), "\r\n", "\n"), "\nThese files and options can hold a login:\n\n")
	named, _, ended := strings.Cut(named, "\n\n")
	if !found || !ended {
		t.Fatal("the page has no list of the files that can hold a login")
	}
	onPage := func(name string) bool {
		return regexp.MustCompile(`(^|[^\pL\pN])` + regexp.QuoteMeta(name) + `($|[^\pL\pN])`).MatchString(named)
	}
	catalog, err := modules.LoadCatalog(filepath.Join("..", "..", "..", "modules", "apps"))
	if err != nil {
		t.Fatal(err)
	}
	for id, name := range keepsTypedText {
		if catalog["apps."+id] == nil {
			t.Errorf("no module has the id %s", id)
		}
		if !onPage(name) {
			t.Errorf("the page does not name %s (%s)", name, id)
		}
	}
	for id, module := range catalog {
		// The page says Endstate where it means this program.
		if id != "apps.endstate" && onPage(module.DisplayName) && !canHoldPrivate(id, module) {
			t.Errorf("the page names %s, and no password is suggested for %s", module.DisplayName, id)
		}
	}
}

func TestPrivateContent(t *testing.T) {
	module := func(name, sensitivity string) *modules.Module {
		return &modules.Module{DisplayName: name, Sensitivity: sensitivity}
	}
	catalog := map[string]*modules.Module{
		"apps.mpv": module("mpv", "low"), "apps.plain": module("Plain", "low"), "apps.nothing": module("Nothing", "none"),
		"apps.mail": module("Mail", "medium"), "apps.keys": module("Keys", "high"), "apps.proxy": module("Proxy", "low"),
		"apps.empty": module("Empty", "high"), "apps.kept": module("Kept", "low"), "apps.gone": module("Gone", "high"),
	}
	rows := []CaptureModuleResult{{ID: "apps.empty"}}
	for _, id := range []string{"apps.plain", "apps.nothing", "apps.mpv", "apps.mail", "apps.mail", "apps.keys", "apps.proxy"} {
		rows = append(rows, CaptureModuleResult{ID: id, FilesCaptured: 1})
	}
	save := &bundle.CaptureBundleResult{
		Logins: []bundle.SavedLogin{{ModuleID: "apps.proxy", Files: 1}, {Files: 2}, {ModuleID: "apps.mail", Files: 1}},
		Earlier: []bundle.EarlierSettings{
			{ModuleID: "apps.kept", Stays: true, Unchecked: true}, {ModuleID: "apps.gone"}, {ModuleID: "apps.unknown", Stays: true},
			{ModuleID: "apps.plain", Stays: true},
		},
	}
	want := []PrivateContent{
		{"", "Files that belong to no app", privateFound}, {"apps.mail", "Mail", privateFound}, {"apps.proxy", "Proxy", privateFound},
		{"apps.kept", "Kept", privatePossible}, {"apps.keys", "Keys", privatePossible}, {"apps.mpv", "mpv", privatePossible},
		{"apps.unknown", "unknown", privatePossible},
	}
	got := privateContent(rows, save, catalog)
	if !slices.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}

	home := &manifest.HomeManagerConfig{}
	if same := withHome(got, nil); !slices.Equal(same, want) {
		t.Errorf("without Home Manager: %v", same)
	}
	possible := PrivateContent{"", homeManagerName, privatePossible}
	if got := withHome([]PrivateContent{}, home); !slices.Equal(got, []PrivateContent{possible}) {
		t.Errorf("with Home Manager: %v", got)
	}
	found := privateContent(nil, &bundle.CaptureBundleResult{Logins: []bundle.SavedLogin{{Home: true, Files: 1}}}, nil)
	if got := withHome(found, home); !slices.Equal(got, []PrivateContent{{"", homeManagerName, privateFound}}) {
		t.Errorf("with a login in Home Manager: %v", got)
	}
	if got := privateContent(nil, &bundle.CaptureBundleResult{}, nil); got == nil || len(got) != 0 {
		t.Errorf("nothing saved: %v, and the answer wants an empty list", got)
	}
}
