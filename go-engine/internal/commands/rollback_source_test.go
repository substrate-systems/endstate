// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

func TestGroupRollbackGenerations_LegacyStoreRefUsesClassifier(t *testing.T) {
	groups := groupRollbackGenerations([]*provision.Generation{{Backend: "winget", AddedRefs: []string{"9NBLGGH4NNS1", "Vendor.App"}}})
	if len(groups) != 1 || len(groups[0].packages) != 2 {
		t.Fatalf("groups = %+v", groups)
	}
	if groups[0].packages[0].Source != "msstore" || groups[0].packages[1].Source != "winget" {
		t.Fatalf("packages = %+v", groups[0].packages)
	}
}
