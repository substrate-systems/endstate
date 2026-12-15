// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package hmharvest

import (
	"os/exec"
	"strings"
	"testing"
)

func TestRuntimeCaptureDoesNotDependOnHarvester(t *testing.T) {
	// The go test deadline bounds this; a fixed cap timed out on loaded runners.
	output, err := exec.Command("go", "list", "-deps", "../../cmd/endstate").CombinedOutput()
	if err != nil {
		t.Fatalf("read actual runtime dependency graph: %v\n%s", err, output)
	}
	// This exact module package is a release-only boundary, not an inferred name.
	for _, dependency := range strings.Fields(string(output)) {
		if dependency == "github.com/Artexis10/endstate/go-engine/internal/hmharvest" {
			t.Fatal("runtime CLI imports release-time Home Manager evaluation")
		}
	}
}
