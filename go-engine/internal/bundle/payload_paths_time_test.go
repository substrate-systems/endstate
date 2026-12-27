// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"fmt"
	"testing"
	"time"
)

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

// A payload can have hundreds of thousands of files, so the time grows with their number.
func TestTheNamesOfAPayloadTakeTimeInLine(t *testing.T) {
	const limit = 8
	if times := timesFour(4_000, limit, func(rows int) {
		names := make([]string, rows)
		for i := range names {
			names[i] = fmt.Sprintf("folder/%06d", i)
		}
		if err := validatePortablePayloadPathSet(names); err != nil {
			t.Fatal(err)
		}
	}); times > limit {
		t.Errorf("four times the names take %.1f times the time", times)
	}
}
