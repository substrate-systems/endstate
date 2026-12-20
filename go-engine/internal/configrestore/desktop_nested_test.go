// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
)

// A nested group or a string is new to the journal, so an engine that knows neither
// must refuse the intent by its header. A nested boolean has no other new field, so
// the group alone decides its version.
func TestNestedAndStringDesktopIntentsAreVersionThreeAndDecode(t *testing.T) {
	on, text := true, "konsole"
	for _, test := range []struct {
		name            string
		target          desktopsettings.Target
		prior, desired  desktopsettings.Value
		identity, field string
	}{
		{"nested boolean", desktopsettings.Target{File: "kwinrc", Group: "Windows", Subgroups: []string{"Edges"}, Key: "Maximize", Type: "boolean"},
			desktopsettings.Value{Type: "boolean"}, desktopsettings.Value{Type: "boolean", Present: true, Value: &on},
			"kconfig:kwinrc[Windows][Edges]Maximize", `"subgroups":["Edges"]`},
		{"string", desktopsettings.Target{File: "kdeglobals", Group: "General", Key: "TerminalApplication", Type: "string", Format: "program-name"},
			desktopsettings.Value{Type: "string"}, desktopsettings.Value{Type: "string", Present: true, Text: &text},
			"kconfig:kdeglobals[General]TerminalApplication", `"format":"program-name"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			action := journalActionFor(test.target, "kconfig:user;uid=1000;config=/home/u/.config", test.prior, test.desired)
			if action.Target != test.identity {
				t.Fatalf("identity %q, want %q", action.Target, test.identity)
			}
			disk, data, err := newJournalIntentDisk(testJournalLineage(), []JournalAction{action}, nil)
			if err != nil || disk.Version != 3 {
				t.Fatalf("intent version=%d err=%v", disk.Version, err)
			}
			if !strings.Contains(string(data), test.field) {
				t.Fatalf("intent lost %s: %s", test.field, data)
			}
			decoded, err := decodeJournalIntent(data)
			if err != nil || !decoded.Actions[0].DesktopTarget.Equal(test.target) || !decoded.Actions[0].Desired.Desktop.Equal(test.desired) {
				t.Fatalf("decoded intent differs: %+v %v", decoded, err)
			}
			if _, err := decodeJournalIntent([]byte(strings.Replace(string(data), `"version":3`, `"version":2`, 1))); err == nil {
				t.Fatal("intent decoded under version 2")
			}
		})
	}
}
