// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
	"math/rand/v2"
	"path"
	"strings"
	"testing"
	"time"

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

// timesFour gives how many times the least time of run(rows) the least time of run(4*rows) is. A run can lose
// time to another program and never gains any, so more tries come closer to the truth: about 4 when each row
// is looked at alone, and about 16 when each is compared with each.
func timesFour(rows int, limit float64, run func(rows int)) (times float64) {
	least := [2]time.Duration{time.Hour, time.Hour}
	for try := 0; try < 6 || try < 12 && times > limit; try++ {
		for i, rows := range []int{rows, 4 * rows} {
			start := time.Now()
			run(rows)
			least[i] = min(least[i], time.Since(start))
		}
		times = float64(least[1]) / float64(max(least[0], time.Millisecond)) // the clock of Windows has steps of half of one
	}
	return times
}

// A save can have thousands of payload folders and more entries, so the time grows with their sum.
func TestTheLookupOfAPayloadRootTakesTimeInLine(t *testing.T) {
	const limit = 8
	if times := timesFour(1_000, limit, func(rows int) {
		setup := &manifest.Manifest{ConfigCaptures: make([]manifest.ConfigCapture, rows)}
		for i := range setup.ConfigCaptures {
			setup.ConfigCaptures[i].PayloadRoot = fmt.Sprintf("configs/%06d", i)
		}
		look := configPayloadRootLookup(setup)
		for i := range rows {
			if root, overlaps := look(fmt.Sprintf("./other/%06d", i)); overlaps {
				t.Fatal(root)
			}
		}
	}); times > limit {
		t.Errorf("four times the folders and the entries take %.1f times the time", times)
	}
}
