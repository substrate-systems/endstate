// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/commands"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
)

// swap puts a stand-in for one command in place until the test ends.
func swap[F any](t *testing.T, seam *F, instead F) {
	t.Helper()
	old := *seam
	*seam = instead
	t.Cleanup(func() { *seam = old })
}

// The test of the printed commands in internal/commands reads each option by the same data.
func TestTheOptionsAreReadAsTheProgramReadsThem(t *testing.T) {
	data, err := os.ReadFile("../../internal/commands/testdata/command-options.json")
	if err != nil {
		t.Fatal(err)
	}
	var lines map[string]json.RawMessage
	if err := json.Unmarshal(data, &lines); err != nil || len(lines) < 8 {
		t.Fatalf("%d lines, %v", len(lines), err)
	}
	var flags any
	swap(t, &runPlanFn, func(f commands.PlanFlags) (interface{}, *envelope.Error) { flags = f; return nil, nil })
	swap(t, &runApplyFn, func(f commands.ApplyFlags) (interface{}, *envelope.Error) { flags = f; return nil, nil })
	swap(t, &runRebuildFn, func(f commands.RebuildFlags) (interface{}, *envelope.Error) { flags = f; return nil, nil })
	swap(t, &runRestoreFn, func(f commands.RestoreFlags) (interface{}, *envelope.Error) { flags = f; return nil, nil })
	swap(t, &runVerifyFn, func(f commands.VerifyFlags) (interface{}, *envelope.Error) { flags = f; return nil, nil })
	swap(t, &runCaptureFn, func(f commands.CaptureFlags) (interface{}, *envelope.Error) { flags = f; return nil, nil })
	swap(t, &runRollbackFn, func(f commands.RollbackFlags) (interface{}, *envelope.Error) { flags = f; return nil, nil })
	swap(t, &runRevertFn, func(f commands.RevertFlags) (interface{}, *envelope.Error) { flags = f; return nil, nil })
	swap(t, &runExtractSettingsFn, func(f commands.ExtractSettingsFlags) (interface{}, *envelope.Error) { flags = f; return nil, nil })
	for line, want := range lines {
		flags = nil
		if _, envErr := dispatch(parseArgs(strings.Fields(line))); envErr != nil {
			t.Errorf("%s: %+v", line, envErr)
			continue
		}
		got, _ := json.Marshal(flags)
		var a, b any
		if json.Unmarshal(got, &a) != nil || json.Unmarshal(want, &b) != nil || !reflect.DeepEqual(a, b) {
			t.Errorf("%s\ngives %s\nwant  %s", line, got, want)
		}
	}
}
