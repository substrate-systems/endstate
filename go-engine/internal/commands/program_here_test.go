// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// phaseEnd is the summary event of a phase, and what the item events of that phase add up to.
type phaseEnd struct{ total, success, skipped, present, others int }

func phaseEndOf(t *testing.T, phase string, run func()) (end phaseEnd) {
	t.Helper()
	var lines bytes.Buffer
	restore := events.ActivateDefaultWriter(&lines)
	run()
	restore()
	now := ""
	for line := range bytes.Lines(lines.Bytes()) {
		var event struct {
			Event, Phase, Status, Driver, Reason string
			Total, Success, Skipped              int
		}
		if err := json.Unmarshal(line, &event); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
		switch {
		case event.Event == "phase":
			now = event.Phase
		case event.Event == "summary" && event.Phase == phase:
			end.total, end.success, end.skipped = event.Total, event.Success, event.Skipped
		case event.Event == "item" && now == phase && event.Status == "present":
			end.present++
		case event.Event == "item" && now == phase:
			end.others++
		}
	}
	return end
}

// A program without a package is here when the uninstall list has the saved key and publisher. Only that
// proves it: another key, another publisher or the same name alone do not.
func TestAProgramWithoutAPackageIsHere(t *testing.T) {
	catalog := readableCatalog(t)
	studio := listedAs("Example Studio Suite")
	saved := oldComputer(t, catalog, []arp.Entry{studio})
	id := savedRowID(t, saved, studio.DisplayName)
	with := func(change func(*arp.Entry)) []arp.Entry {
		entry := studio
		entry.DisplayVersion = "2.0"
		change(&entry)
		return []arp.Entry{entry}
	}
	for name, c := range map[string]struct {
		listed  []arp.Entry
		here    bool
		version string
	}{
		"in another version":     {with(func(*arp.Entry) {}), true, "2.0"},
		"with another name":      {with(func(e *arp.Entry) { e.DisplayName = "Example Studio Suite 2.0" }), true, "2.0"},
		"in two versions":        {append(with(func(*arp.Entry) {}), with(func(e *arp.Entry) { e.DisplayVersion = "3.0" })...), true, ""},
		"not in the list":        {nil, false, ""},
		"only its name is there": {with(func(e *arp.Entry) { e.Key = "Another" }), false, ""},
		"of another publisher":   {with(func(e *arp.Entry) { e.Publisher = "Another" }), true, "2.0"}, // the maker has a new name
		"without a publisher":    {with(func(e *arp.Entry) { e.Publisher = "" }), true, "2.0"},
		"only its key is there":  {with(func(e *arp.Entry) { e.DisplayName, e.Publisher = "Example Helper", "Another" }), false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			onEmptyComputer(t, catalog, func(pc *emptyComputer) {
				pc.listed = c.listed
				path := pc.write("saved.jsonc", saved)
				status, verified, mapped := "skipped", "skipped", true
				if c.here {
					status, verified, mapped = "present", "pass", false
				}
				check := func(command string, row handRow, version string, want string) {
					t.Helper()
					if row.Status != want || row.Driver != "catalog" || (row.Mapping != nil) != mapped || version != c.version {
						t.Errorf("%s: %+v, version %q", command, row, version)
					}
				}
				agree := func(command string, end phaseEnd, rows, others int) {
					t.Helper()
					here := 0
					if c.here {
						here = 1
					}
					if end.total != rows || end.present+end.others != rows || end.present != here+others || end.skipped != 1-here {
						t.Errorf("%s: the events say %+v of %d rows", command, end, rows)
					}
				}

				var planned *PlanResult
				end := phaseEndOf(t, "plan", func() {
					raw, failure := RunPlan(PlanFlags{Manifest: path, Events: "jsonl"})
					if failure != nil {
						t.Fatalf("%+v", failure)
					}
					planned = raw.(*PlanResult)
				})
				agree("plan", end, len(planned.Actions), 0)
				for _, a := range planned.Actions {
					if a.ID == id {
						check("plan", handRow{a.Driver, a.Ref, a.CurrentStatus, a.Message, a.Mapping}, a.Version, status)
					}
				}
				if p := planned.Plan; (p.AlreadyPresent == 1) != c.here || (p.Skipped == 0) != c.here || p.Total != p.AlreadyPresent+p.Skipped+p.ToInstall {
					t.Errorf("plan counts %+v", p)
				}

				for _, dry := range []bool{true, false} {
					var applied *ApplyResult
					end := phaseEndOf(t, "plan", func() {
						raw, failure := RunApply(ApplyFlags{Manifest: path, DryRun: dry, Events: "jsonl"})
						if failure != nil {
							t.Fatalf("%+v", failure)
						}
						applied = raw.(*ApplyResult)
					})
					agree(fmt.Sprintf("apply, dry run %t", dry), end, len(applied.Actions), 0)
					for _, a := range applied.Actions {
						if a.ID == id {
							check("apply", handRow{a.Driver, derefRef(a.Ref), a.Status, a.Message, a.Mapping}, a.Version, status)
						}
					}
					if s := applied.Summary; s.Total != len(applied.Actions) || s.Total != s.Success+s.Skipped+s.Failed && !dry {
						t.Errorf("apply counts %+v of %d rows", s, len(applied.Actions))
					}
				}

				var checked *VerifyResult
				end = phaseEndOf(t, "verify", func() {
					raw, failure := RunVerify(VerifyFlags{Manifest: path, Events: "jsonl"})
					if failure != nil {
						t.Fatalf("%+v", failure)
					}
					checked = raw.(*VerifyResult)
				})
				agree("verify", end, len(checked.Results), 1) // the player is installed now
				for _, r := range checked.Results {
					if r.ID == id {
						check("verify", handRow{r.Driver, r.Ref, r.Status, r.Message, r.Mapping}, r.Version, verified)
					}
				}
				if s := checked.Summary; s != summarizeVerifyItems(checked.Results) {
					t.Errorf("verify counts %+v", s)
				}
				for _, pack := range pc.installs() {
					if pack != "winget:Vendor.Player" {
						t.Errorf("installed %s", pack)
					}
				}
			})
		})
	}
}

func TestRunVerify_PinnedProgramWithoutAPackage(t *testing.T) {
	const pin = "2.0"
	entry := listedAs("Example Studio Suite")
	saved := manifest.Manifest{Version: 1, CaptureOS: "windows", Apps: []manifest.App{{
		ID: "studio", DisplayName: entry.DisplayName, Version: pin,
		Fingerprint: &manifest.InstallFingerprint{Key: entry.Key, Publisher: entry.Publisher, Version: pin},
	}}}
	for _, tt := range []struct {
		name, status, eventStatus, reason, version string
		installed                                  []string
		summary                                    VerifySummary
	}{
		{"drift", "fail", "failed", "version_drift", "1.0", []string{"1.0"}, VerifySummary{Total: 1, Fail: 1}},
		{"missing version", "skipped", "skipped", "version_unknown", "", []string{""}, VerifySummary{Total: 1, Skipped: 1}},
		{"ambiguous version", "skipped", "skipped", "version_unknown", "", []string{"1.0", "3.0"}, VerifySummary{Total: 1, Skipped: 1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			onEmptyComputer(t, nil, func(pc *emptyComputer) {
				for _, version := range tt.installed {
					current := entry
					current.DisplayVersion = version
					pc.listed = append(pc.listed, current)
				}
				var stream bytes.Buffer
				restore := events.ActivateDefaultWriter(&stream)
				defer restore()
				raw, failure := RunVerify(VerifyFlags{Manifest: pc.write("saved.jsonc", saved), Events: "jsonl"})
				if failure != nil {
					t.Fatalf("%+v", failure)
				}
				result := raw.(*VerifyResult)
				item := verifyItemForID(t, result, "studio")
				if item.Status != tt.status || item.Reason != tt.reason || item.Version != tt.version || item.Expected != pin ||
					item.Driver != "catalog" || item.Ref != "" || item.Message == "" {
					t.Errorf("verify item: %+v", item)
				}
				if result.Summary != tt.summary {
					t.Errorf("summary = %+v, want %+v", result.Summary, tt.summary)
				}
				var items, summaries int
				for _, event := range parseEvents(&stream) {
					switch {
					case event["event"] == "item" && event["id"] == item.ID:
						items++
						if event["status"] != tt.eventStatus || event["reason"] != tt.reason || event["message"] != item.Message {
							t.Errorf("item event: %+v", event)
						}
					case event["event"] == "summary" && event["phase"] == "verify":
						summaries++
						if event["total"] != float64(tt.summary.Total) || event["success"] != float64(tt.summary.Pass) ||
							event["failed"] != float64(tt.summary.Fail) || event["skipped"] != float64(tt.summary.Skipped) {
							t.Errorf("summary event: %+v", event)
						}
					}
				}
				if items != 1 || summaries != 1 {
					t.Errorf("got %d item and %d summary events, want one of each", items, summaries)
				}
				if output := result.String(); !strings.Contains(output, item.Message) || strings.Contains(output, "--repin") {
					t.Errorf("verify text: %s", output)
				}
			})
		})
	}
}

// What the row says beyond "no package" stays, also when the program is here.
func TestAProgramHereKeepsTheNoteOfItsRow(t *testing.T) {
	catalog := readableCatalog(t)
	entry := listedAs("Equalizer APO")
	saved := oldComputer(t, catalog, []arp.Entry{entry})
	saved.LeftOut = []manifest.LeftOutApp{{Source: "chocolatey", Ref: "equalizerapo", Name: "equalizerapo", By: "person"}}
	id := savedRowID(t, saved, entry.DisplayName)
	onEmptyComputer(t, catalog, func(pc *emptyComputer) {
		pc.listed = []arp.Entry{entry}
		path := pc.write("saved.jsonc", saved)
		for command, row := range map[string]handRow{
			"plan":   one(t, pc.plan(PlanFlags{Manifest: path}), id),
			"apply":  one(t, pc.apply(ApplyFlags{Manifest: path, DryRun: true}), id),
			"verify": one(t, pc.verify(VerifyFlags{Manifest: path}), id),
		} {
			if row.Status != "skipped" || row.Mapping == nil || row.Mapping.Note == "" {
				t.Errorf("%s: %+v", command, row)
			}
		}
	})
}

// Two apps with one ID come from a file that a person wrote. Neither says for the other that it is here.
func TestTwoAppsWithOneIDDoNotSpeakForEachOther(t *testing.T) {
	entry := listedAs("Example Studio Suite")
	list := readARPInventoryFn
	t.Cleanup(func() { readARPInventoryFn = list })
	readARPInventoryFn = func() []arp.Entry { return []arp.Entry{entry} }
	app := func(id, key string) manifest.App {
		return manifest.App{ID: id, Fingerprint: &manifest.InstallFingerprint{Key: key, Publisher: entry.Publisher}}
	}
	row := func(id string) modules.AppResolution {
		return modules.AppResolution{AppID: id, Reason: modules.ReasonNoPackageIdentity}
	}
	p := &hostPlacement{skipped: []modules.AppResolution{row("same"), row("same"), row("alone")}}
	p.takeHere(&manifest.Manifest{Apps: []manifest.App{app("same", "gone"), app("same", entry.Key), app("alone", entry.Key)}}, nil)
	if len(p.here) != 1 || p.here[0].id != "alone" || len(p.skipped) != 2 {
		t.Errorf("here %+v, skipped %+v", p.here, p.skipped)
	}
}
