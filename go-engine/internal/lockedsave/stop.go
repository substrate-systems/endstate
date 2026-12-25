// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"os"
	"os/signal"
	"slices"
	"sync/atomic"
)

// stoppedBy is the signal that stopped a run before its file was complete.
var stoppedBy atomic.Pointer[os.Signal]

// EndAsStopped ends the program as its signal does without a watch, and does nothing when no run was
// stopped. A shell stops a script or a loop only when it sees that. Call it after the answer.
func EndAsStopped() {
	if by := stoppedBy.Load(); by != nil {
		endBy(*by)
	}
}

// watchStop calls stop for the first signal that would end the program, until the returned function
// runs. A second one ends the program at once, but only when stop has returned: a removal that hangs,
// for example on a network disk that does not answer, holds the program until then. SIGHUP and SIGINT
// stay ignored when the program was started so, as with nohup.
func watchStop(stop func(os.Signal)) (end func()) {
	came, done := make(chan os.Signal, 1), make(chan struct{})
	watched := slices.DeleteFunc(slices.Clone(stopSignals), signal.Ignored)
	if len(watched) == 0 { // Notify would take each signal then
		return func() {}
	}
	signal.Notify(came, watched...)
	go func() {
		select {
		case by := <-came:
			stop(by)
			signal.Stop(came)
		case <-done:
		}
	}()
	return func() { signal.Stop(came); close(done) }
}
