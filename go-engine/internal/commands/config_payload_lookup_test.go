// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
	"math/rand/v2"
	"path"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// The lookup gives the answer of a comparison with each root.
func TestTheLookupOfAPayloadRootComparesWithEachRoot(t *testing.T) {
	compared := func(roots []string, source string) (string, bool) {
		if strings.TrimSpace(source) == "" {
			return "", false
		}
		source = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(source), `\`, "/"))
		source = strings.TrimSuffix(path.Clean(strings.TrimPrefix(source, "./")), "/")
		for _, root := range roots {
			place := strings.ToLower(strings.TrimSuffix(path.Clean(strings.ReplaceAll(root, `\`, "/")), "/"))
			if source == place || strings.HasPrefix(source, place+"/") || strings.HasPrefix(place, source+"/") {
				return root, true
			}
		}
		return "", false
	}
	random := rand.New(rand.NewPCG(1, 2))
	parts := []string{"a", "B", "b", "ä", "aa", ".", "..", "", " "}
	text := func() string {
		names := make([]string, 1+random.IntN(4))
		for i := range names {
			names[i] = parts[random.IntN(len(parts))]
		}
		return strings.Join(names, []string{"/", `\`}[random.IntN(2)])
	}
	found := 0
	for range 20_000 {
		setup, roots := &manifest.Manifest{}, []string{}
		for i := range random.IntN(6) {
			root := text()
			roots = append(roots, root)
			if i < 3 {
				setup.ConfigCaptures = append(setup.ConfigCaptures, manifest.ConfigCapture{PayloadRoot: root})
			} else {
				setup.LegacyConfigLanes = append(setup.LegacyConfigLanes, manifest.LegacyConfigLane{PayloadRoot: root})
			}
		}
		source := text()
		want, overlaps := compared(roots, source)
		if got, ok := configPayloadRootLookup(setup)(source); got != want || ok != overlaps {
			t.Fatalf("source %q and roots %q: %q, %v, want %q, %v", source, roots, got, ok, want, overlaps)
		}
		if overlaps {
			found++
		}
	}
	if found < 2_000 || found > 18_000 {
		t.Fatalf("%d of the sources overlap", found)
	}
}

// Distinct roots and misses expose a search that compares each source with every root.
func TestConfigPayloadRootLookupChecksNamesInLinearWork(t *testing.T) {
	const rows = 128
	setup := &manifest.Manifest{ConfigCaptures: make([]manifest.ConfigCapture, rows)}
	for i := range setup.ConfigCaptures {
		setup.ConfigCaptures[i].PayloadRoot = fmt.Sprintf("configs/%06d", i)
	}
	var probes int
	look := indexConfigPayloadRoots(setup, &probes)
	for i := range rows {
		if root, overlaps := look(fmt.Sprintf("./other/%06d", i)); overlaps {
			t.Fatal(root)
		}
	}
	if limit := 6 * rows; probes == 0 || probes > limit {
		t.Errorf("%d index probes for %d roots and %d lookups, want 1–%d", probes, rows, rows, limit)
	}
}
