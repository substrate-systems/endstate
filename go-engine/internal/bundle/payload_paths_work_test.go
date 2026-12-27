// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"fmt"
	"testing"
)

// Each two-component path takes a bounded number of collision probes, even
// when no two paths collide and the checker must consider them all.
func TestPortablePayloadPathSetChecksNamesInLinearWork(t *testing.T) {
	names := make([]string, 128)
	for i := range names {
		names[i] = fmt.Sprintf("folder/%06d", i)
	}
	var probes int
	if err := checkPortablePayloadPathSet(names, &probes); err != nil {
		t.Fatal(err)
	}
	if limit := 4 * len(names); probes == 0 || probes > limit {
		t.Errorf("%d collision probes for %d names, want 1–%d", probes, len(names), limit)
	}
}
