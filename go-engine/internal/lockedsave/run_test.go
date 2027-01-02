// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"os"
	"testing"
)

func TestARunHearsTheFirstSignal(t *testing.T) {
	before := stoppedBy.Load()
	defer stoppedBy.Store(before)
	stoppedBy.Store(nil)
	complete := StartRun()
	defer complete.End()
	if complete.Stopped() || !complete.Complete() {
		t.Error("it is stopped without a signal")
	}
	complete.stop(os.Interrupt)
	if complete.Stopped() || stoppedBy.Load() != nil {
		t.Error("a signal after the last file stops it")
	}
	early := StartRun()
	defer early.End()
	early.stop(os.Interrupt)
	if !early.Stopped() || early.Complete() || stoppedBy.Load() == nil {
		t.Error("it goes on after a signal")
	}
}
