// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package nix

import (
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// Engines before 2.35 added the reference itself, so Nix kept the attribute and the
// chosen outputs apart: the attribute has no selector.
func TestPlanKnowsAnOlderEntryWithSelectedOutputs(t *testing.T) {
	const source = "github:example/packages/0123456789abcdef0123456789abcdef01234567"
	list := []byte(`{"version":3,"elements":{
		"chart":{"active":true,"attrPath":"legacyPackages.x86_64-linux.tools.chart","originalUrl":"` + source + `","outputs":["bin","man"],"priority":5,"storePaths":["/nix/store/a-chart-1.0-bin","/nix/store/a-chart-1.0-man"],"url":"` + source + `"},
		"every":{"active":true,"attrPath":"legacyPackages.x86_64-linux.every","outputs":["*"],"storePaths":["/nix/store/b-every-1.0"]},
		"plain":{"active":true,"attrPath":"legacyPackages.x86_64-linux.plain","outputs":null,"storePaths":["/nix/store/c-plain-1.0"]}}}`)
	b := &Backend{Profile: filepath.Join(t.TempDir(), "profile"), Pin: "nixpkgs", Run: fakeRun(nil, 0, nil, list)}
	for ref, want := range map[string]bool{
		source + "#tools.chart^bin,man":                         true,
		source + "#tools.chart^man":                             true,
		source + "#legacyPackages.x86_64-linux.tools.chart^bin": true,
		"tools.chart^bin":                                       true,
		"tools.chart":                                           true,
		"every^dev":                                             true,
		"every^*":                                               true,
		"plain":                                                 true,
		source + "#tools.chart^dev":                             false, // another output of the same package
		"tools.chart^*":                                         false,
		"plain^dev":                                             false, // the default outputs are not known here
		"other^bin":                                             false,
	} {
		diff, err := b.Plan([]realizer.Installable{{ID: "app", Ref: ref}})
		if err != nil || (len(diff.Present) == 1) != want {
			t.Errorf("%s: present = %t, want %t (err %v)", ref, len(diff.Present) == 1, want, err)
		}
	}
}
