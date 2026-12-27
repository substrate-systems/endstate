// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package validationharness

import "testing"

func TestAnEventMayNameTheVersionsOfAnApp(t *testing.T) {
	event := func(key string, value any) map[string]any {
		return map[string]any{
			"version": 1, "runId": "run", "timestamp": "2026-01-01T00:00:00Z", "event": "config-resolution",
			"captureId": "capture", "moduleId": "apps.example", "configSetId": "set", "targetCandidates": []any{},
			"resolution": "direct", "reason": nil, "migrationPath": []any{}, "label": "", "message": "", "remediation": nil,
			key: value,
		}
	}
	accepted := func(event map[string]any) bool {
		return exactEventFields("config-resolution", event) && validateEventShape("config-resolution", event, false) == nil
	}
	if !accepted(event("folderVersion", "2026.1")) || !accepted(event("savedVersions", []any{"2025.3", "2026.1"})) {
		t.Error("a fact of the contract is refused")
	}
	for name, wrong := range map[string]map[string]any{
		"an unknown fact":      event("folderVersions", "2026.1"),
		"a fact without value": event("folderVersion", nil),
		"a list as a text":     event("savedVersions", "2026.1"),
	} {
		if accepted(wrong) {
			t.Errorf("%s is accepted", name)
		}
	}
}
