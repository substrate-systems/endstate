// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// runCaptureRealizer is RunCapture on a host whose realizer is r.
func runCaptureRealizer(flags CaptureFlags, r realizer.Realizer, emitter *events.Emitter) (interface{}, *envelope.Error) {
	return captureFrom(&flags, emitter, func() (*installedReading, *envelope.Error) {
		selection, err := resolveRealizerCaptureSelection(flags, captureGOOSFn())
		if err != nil {
			return nil, err
		}
		return readRealizerApps(&flags, r, emitter, selection)
	})
}

// runCaptureLinux is RunCapture on Linux with the realizer r.
func runCaptureLinux(flags CaptureFlags, r realizer.Realizer, emitter *events.Emitter) (interface{}, *envelope.Error) {
	return captureFrom(&flags, emitter, func() (*installedReading, *envelope.Error) { return readLinuxApps(&flags, r, emitter) })
}

func captureFrom(flags *CaptureFlags, emitter *events.Emitter, read func() (*installedReading, *envelope.Error)) (interface{}, *envelope.Error) {
	emitter.EmitPhase("capture")
	reading, err := read()
	if err != nil {
		return nil, err
	}
	return captureRealizerApps(*flags, reading, emitter)
}
