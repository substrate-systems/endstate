// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package realizer

import "testing"

// Two profiles can give one package different app IDs. Adding it again would
// collide with the files that the first profile installed.
func TestMatchesRecognisesAPackageThatAnotherProfileInstalled(t *testing.T) {
	installed := Element{ID: "ripgrep", RequestedRef: "ripgrep"}
	for _, tc := range []struct {
		desired Installable
		want    bool
	}{
		{Installable{ID: "ripgrep", Ref: "ripgrep"}, true},
		{Installable{ID: "example-search", Ref: "ripgrep"}, true},
		{Installable{ID: "ripgrep", Ref: "fd"}, false},
		{Installable{ID: "ripgrep"}, false},
	} {
		if got := Matches(installed, tc.desired); got != tc.want {
			t.Errorf("Matches(%s, %+v) = %v, want %v", installed.ID, tc.desired, got, tc.want)
		}
	}
}
