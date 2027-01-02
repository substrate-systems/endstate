// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"os"
	"os/signal"
	"slices"
	"sync"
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

// signals answers every signal that would end the program, one after the other. The table "What a
// signal does at each step" in the design of the change lock-a-save says what holds when.
var signals struct {
	start sync.Once
	lock  sync.Mutex      // held while a signal is answered, and while onEnd changes
	onEnd func(os.Signal) // nil while a run holds nothing: the program ends at once
}

// Watch hears the signals until the program ends. It starts before the question, because a password is
// in the memory from there on, and SIGQUIT and SIGABRT can let the system write the memory to the disk.
// SIGHUP and SIGINT stay ignored when the program was started so, as with nohup.
func Watch() { signals.start.Do(answerSignals) }

func answerSignals() {
	keepMemoryOffTheDisk()
	came := make(chan os.Signal, 16)
	signal.Notify(came, slices.DeleteFunc(slices.Clone(stopSignals), signal.Ignored)...)
	go func() {
		for by := range came {
			signals.lock.Lock()
			if signals.onEnd == nil {
				endBy(by)
			}
			signals.onEnd(by)
			// A second one during the clean-up has its answer with the first: a closed window sends two.
			for len(came) > 0 {
				<-came
			}
			signals.lock.Unlock()
		}
	}()
}

// holding lets onEnd answer the signals until released runs. A write to an output that nobody reads
// fails in that time, and after a stop. Else it would end the program before the clean-up or before
// EndAsStopped. released waits for a signal that is being answered, so do not hold a lock that onEnd takes.
func holding(onEnd func(os.Signal)) (released func()) {
	Watch()
	set := func(onEnd func(os.Signal)) {
		signals.lock.Lock()
		defer signals.lock.Unlock()
		signals.onEnd = onEnd
		surviveClosedOutput(onEnd != nil || stoppedBy.Load() != nil)
	}
	set(onEnd)
	return func() { set(nil) }
}

// Run hears the signals for a command that writes files of its own. The first one stops it: it then removes
// what it made and answers, and EndAsStopped ends the program. The second one ends a run that hangs.
type Run struct {
	lock     sync.Mutex
	stopped  bool
	complete bool
	release  func()
}

// StartRun starts to hear them, until End.
func StartRun() *Run {
	r := &Run{}
	r.release = holding(r.stop)
	return r
}

func (r *Run) stop(by os.Signal) {
	r.lock.Lock()
	defer r.lock.Unlock()
	switch {
	case r.complete: // the answer comes now
	case r.stopped:
		endBy(by)
	default:
		r.stopped = true
		stoppedBy.Store(&by)
	}
}

// Stopped reports whether a signal came before the files were complete.
func (r *Run) Stopped() bool {
	r.lock.Lock()
	defer r.lock.Unlock()
	return r.stopped
}

// Complete says that the files are complete, so that they stay. It reports false when a signal came first.
func (r *Run) Complete() bool {
	r.lock.Lock()
	defer r.lock.Unlock()
	r.complete = !r.stopped
	return r.complete
}

// End lets a signal end the program again.
func (r *Run) End() { r.release() }
