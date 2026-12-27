// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package winget

import "testing"

func TestBlockedByPolicy(t *testing.T) {
	for code, want := range map[int]bool{-1978335174: true, 2316632122: true, -1978334961: true, 2316632335: true, 1: false, 0: false} {
		if got := BlockedByPolicy(code, ""); got != want {
			t.Errorf("BlockedByPolicy(%d) = %v", code, got)
		}
	}
	if !BlockedByPolicy(1, "Installer failed with exit code: 1625") || BlockedByPolicy(1, "Installer failed with exit code: 1603") {
		t.Error("the exit code of the installer does not count")
	}
}
