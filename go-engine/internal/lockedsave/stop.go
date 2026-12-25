// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"os"
	"os/signal"
	"slices"
)

// watchStop calls stop for the first signal that would end the program, until the returned function
// runs. A second one ends the program at once. A signal that the program was started to ignore, as
// with nohup, stays ignored.
func watchStop(stop func()) (end func()) {
	came, done := make(chan os.Signal, 1), make(chan struct{})
	watched := slices.DeleteFunc(slices.Clone(stopSignals), signal.Ignored)
	if len(watched) == 0 { // Notify would take each signal then
		return func() {}
	}
	signal.Notify(came, watched...)
	go func() {
		select {
		case <-came:
			stop()
			signal.Stop(came)
		case <-done:
		}
	}()
	return func() { signal.Stop(came); close(done) }
}
