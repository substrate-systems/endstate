// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package checkpoint

import (
	"errors"
	"testing"
)

// The engine flushes and hears of an error. Only a test can turn that off.
func TestFlush(t *testing.T) {
	failed := errors.New("disk full")
	flush := func() error { return failed }
	if err := Flush("file", flush); err != failed {
		t.Errorf("Flush = %v, want %v", err, failed)
	}
	stop := WithoutFlush()
	if err := Flush("file", flush); err != nil {
		t.Errorf("without a flush: %v", err)
	}
	if stop(); Flush("file", flush) != failed {
		t.Error("no flush after the stop")
	}
}
