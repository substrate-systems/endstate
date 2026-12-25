// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/migration"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

func int64Ptr(n int64) *int64 { return &n }

func lockGraceTarget() desktopsettings.Target {
	return desktopsettings.Target{File: "kscreenlockerrc", Group: "Daemon", Key: "LockGrace", Type: "integer", Min: int64Ptr(0), Max: int64Ptr(3600)}
}

func integerOf(n int64) desktopsettings.Value {
	return desktopsettings.Value{Type: "integer", Present: true, Integer: &n}
}

func journalActionFor(target desktopsettings.Target, scope string, prior, desired desktopsettings.Value) JournalAction {
	priorSnapshot := desktopSnapshot{Target: target, Scope: scope, Value: prior}
	desiredSnapshot := desktopSnapshot{Target: target, Scope: scope, Value: desired}
	priorKind := StateAbsent
	if prior.Present {
		priorKind = StateDesktopValue
	}
	return JournalAction{
		DesktopTarget: &target, DesktopScope: scope, Kind: ActionDesktopValue, Strategy: "desktop-value", Target: target.Identity(),
		Prior:   JournalActionState{Desktop: &priorSnapshot.Value, Kind: priorKind, Digest: priorSnapshot.digest(), BackupPath: "/state/snapshots/000000/prior.desktop"},
		Desired: JournalActionState{Desktop: &desiredSnapshot.Value, Kind: StateDesktopValue, Digest: desiredSnapshot.digest()},
	}
}

// The digests below come from the engine before integers existed: a captured
// boolean bundle or a pending boolean journal must keep verifying.
func TestBooleanDesktopIntentKeepsItsVersionAndDigest(t *testing.T) {
	off := false
	absent := desktopsettings.Value{Type: "boolean"}
	desired := desktopsettings.Value{Type: "boolean", Present: true, Value: &off}
	for _, test := range []struct {
		name   string
		target desktopsettings.Target
		scope  string
		prior  string
		want   string
		intent string
	}{
		{"kconfig", desktopsettings.Target{File: "kwinrc", Group: "Windows", Key: "ElectricBorderMaximize", Type: "boolean"}, "kconfig:user;uid=1000;config=/home/u/.config",
			"b4cf68de9a4c3fa362c746e7d3742a9afb13e9575215d5f7e35b9c743f37e6a3", "480944fefd3de62102e2d30d9f1618e08d2bd08e7fa5ecd5f20d4dfe44fd0dc9",
			"bc9a17a5ac711cc3879e6f0eda5177556600b7069f8abcbd0a9572e9e8f2a18d"},
		{"gsettings", desktopsettings.Target{Schema: "org.gnome.desktop.interface", Path: "/org/gnome/desktop/interface/", Key: "clock-show-date", Type: "boolean"}, "dconf:user;uid=1000",
			"25742482f1a2faa20573ab729a3b54d65a537cedf5749d2c41f6954b5a16cd7c", "9829059fbb6604fd60bf20933f357774f988c5289c862601c6cb536baaa0ab05",
			"4088ffe6b14369150919f812edbaac53093150327a99d69817bb3d33413bc462"},
	} {
		t.Run(test.name, func(t *testing.T) {
			action := journalActionFor(test.target, test.scope, absent, desired)
			disk, _, err := newJournalIntentDisk(testJournalLineage(), []JournalAction{action}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if disk.Version != 2 || action.Prior.Digest != test.prior || action.Desired.Digest != test.want || disk.IntentDigest != test.intent {
				t.Fatalf("boolean journal moved: version=%d prior=%s desired=%s intent=%s", disk.Version, action.Prior.Digest, action.Desired.Digest, disk.IntentDigest)
			}
		})
	}
}

func TestIntegerDesktopIntentIsVersionThreeAndDecodes(t *testing.T) {
	action := journalActionFor(lockGraceTarget(), "kconfig:user;uid=1000;config=/home/u/.config", desktopsettings.Value{Type: "integer"}, integerOf(300))
	disk, data, err := newJournalIntentDisk(testJournalLineage(), []JournalAction{action}, nil)
	if err != nil || disk.Version != 3 {
		t.Fatalf("integer intent version=%d err=%v", disk.Version, err)
	}
	decoded, err := decodeJournalIntent(data)
	if err != nil {
		t.Fatal(err)
	}
	target := decoded.Actions[0].DesktopTarget
	if target.Min == nil || *target.Min != 0 || target.Max == nil || *target.Max != 3600 || *decoded.Actions[0].Desired.Desktop.Integer != 300 {
		t.Fatalf("decoded intent lost its bounds or value: %+v", decoded.Actions[0])
	}
	if !strings.Contains(string(data), `"min":0,"max":3600`) {
		t.Fatalf("a zero minimum must be written, not dropped: %s", data)
	}

	// The version follows the content in both directions, so an older engine's
	// header check and the canonical form agree.
	for name, edit := range map[string]func(string) string{
		"integer intent under version 2":   func(s string) string { return strings.Replace(s, `"version":3`, `"version":2`, 1) },
		"integer intent under version 4":   func(s string) string { return strings.Replace(s, `"version":3`, `"version":4`, 1) },
		"integer intent without its floor": func(s string) string { return strings.Replace(s, `"min":0,`, ``, 1) },
	} {
		if _, err := decodeJournalIntent([]byte(edit(string(data)))); err == nil {
			t.Fatalf("%s decoded", name)
		}
	}
	off := false
	boolean := journalActionFor(desktopsettings.Target{File: "kwinrc", Group: "Windows", Key: "ElectricBorderMaximize", Type: "boolean"}, "scope", desktopsettings.Value{Type: "boolean"}, desktopsettings.Value{Type: "boolean", Present: true, Value: &off})
	_, booleanData, err := newJournalIntentDisk(testJournalLineage(), []JournalAction{boolean}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeJournalIntent([]byte(strings.Replace(string(booleanData), `"version":2`, `"version":3`, 1))); err == nil {
		t.Fatal("boolean intent decoded under version 3")
	}
}

func integerGeneration() modules.GenerationDef {
	target := lockGraceTarget()
	return modules.GenerationDef{ID: "g2", Restore: []modules.RestoreDef{{Type: "desktop-value", Source: "lock-grace.json", Desktop: &target}}}
}

func materializePayload(t *testing.T, payload string) error {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "lock-grace.json"), []byte(payload+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	set, err := Materialize(context.Background(), Request{Stage: &migration.StageResult{Root: root, TargetGeneration: "g2"}, Plan: testPlan("", integerGeneration())})
	if err != nil {
		if set != nil || CodeOf(err) != CodeMaterialization {
			t.Fatalf("refusal is not a materialization error: %+v %v", set, err)
		}
		return err
	}
	return nil
}

// A payload is transferred bytes: the reviewed target decides its type and range.
func TestMaterializeDesktopChecksTheTargetTypeAndRange(t *testing.T) {
	for _, test := range []struct {
		name, payload string
		refused       bool
	}{
		{"in range", `{"type":"integer","present":true,"value":300}`, false},
		{"upper bound", `{"type":"integer","present":true,"value":3600}`, false},
		{"lower bound", `{"type":"integer","present":true,"value":0}`, false},
		{"absence", `{"type":"integer","present":false}`, false},
		{"above the range", `{"type":"integer","present":true,"value":3601}`, true},
		{"below the range", `{"type":"integer","present":true,"value":-1}`, true},
		{"a boolean payload for an integer target", `{"type":"boolean","present":true,"value":true}`, true},
		{"a boolean absence for an integer target", `{"type":"boolean","present":false}`, true},
		{"a fraction", `{"type":"integer","present":true,"value":1.5}`, true},
		{"a padded number", `{"type":"integer","present":true,"value":0300}`, true},
		{"over 32 bits", `{"type":"integer","present":true,"value":4294967297}`, true},
		{"a bound inside the payload", `{"type":"integer","present":true,"value":300,"max":99999}`, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := materializePayload(t, test.payload)
			if (err != nil) != test.refused {
				t.Fatalf("refused=%v want %v: %v", err != nil, test.refused, err)
			}
			if err != nil && !strings.Contains(err.Error(), "LockGrace") {
				t.Fatalf("the refusal does not name the key: %v", err)
			}
		})
	}
}

// A refused type or range at materialize must also hold at snapshot time, where
// a caller builds the action by hand. The prior value is never range checked.
func TestPrepareSnapshotsBindsOnlyTheDesiredRange(t *testing.T) {
	target := lockGraceTarget()
	prepare := func(t *testing.T, stored, desired desktopsettings.Value) error {
		t.Helper()
		backend := &desktopTestBackend{scope: "fixture/user-file", value: stored}
		ctx := desktopsettings.WithBackend(context.Background(), backend)
		_, err := PrepareSnapshots(ctx, SnapshotRequest{TransactionRoot: t.TempDir(), Set: &MaterializedSet{Actions: []Action{{Kind: ActionDesktopValue, Strategy: "desktop-value", Target: target.Identity(), DesktopTarget: &target, DesktopValue: &desired, SnapshotRequired: true}}}})
		return err
	}
	absent := desktopsettings.Value{Type: "integer"}
	if err := prepare(t, absent, integerOf(300)); err != nil {
		t.Fatalf("an admitted value was refused: %v", err)
	}
	if err := prepare(t, integerOf(7200), integerOf(300)); err != nil {
		t.Fatalf("a stored value above the range blocked the apply: %v", err)
	}
	if err := prepare(t, absent, integerOf(3601)); err == nil || !strings.Contains(err.Error(), "LockGrace") {
		t.Fatalf("a desired value above the range was prepared: %v", err)
	}
	off := false
	if err := prepare(t, absent, desktopsettings.Value{Type: "boolean", Present: true, Value: &off}); err == nil {
		t.Fatal("a boolean was prepared for an integer target")
	}
}

func TestDesktopSnapshotTypeMustMatchItsTarget(t *testing.T) {
	off := false
	snapshot := desktopSnapshot{Target: lockGraceTarget(), Scope: "fixture/user-file", Value: desktopsettings.Value{Type: "boolean", Present: true, Value: &off}}
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeDesktopSnapshot(append(data, '\n')); err == nil {
		t.Fatal("a boolean snapshot decoded under an integer target")
	}
	snapshot.Value = integerOf(7200)
	data, err = json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeDesktopSnapshot(append(data, '\n')); err != nil {
		t.Fatalf("a stored value above the range could not be snapshotted: %v", err)
	}
}
