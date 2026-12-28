// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
)

// SurviveClosedOutput lets a write to an output that nobody reads fail. On Linux and macOS it would
// end this process, in the middle of whatever a command does. main calls it once for all of them. A
// handler, unlike an ignored signal, does not go on to the programs that a run starts.
func SurviveClosedOutput() {
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
}

// nobodyWatches emits phase, and ends a run that changed nothing yet when nobody reads its events:
// the app that started it is closed, so nobody would see what it does. After the first change a run
// goes on to its end. Without events nobody can notice this.
func nobodyWatches(emitter *events.Emitter, phase string) *envelope.Error {
	if emitter.StillRead(phase) {
		return nil
	}
	return envelope.NewError(envelope.ErrInternalError, "Nobody reads the events of this run any more, so it did not start. Nothing was changed.")
}

// openApply is nobodyWatches for the phase that installs. The setup of a package manager before it
// was a change already.
func (flags ApplyFlags) openApply(emitter *events.Emitter) *envelope.Error {
	if flags.begun != nil && *flags.begun {
		emitter.EmitPhase("apply")
		return nil
	}
	return nobodyWatches(emitter, "apply")
}
