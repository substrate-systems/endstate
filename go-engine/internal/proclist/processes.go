// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package proclist reads which programs run on this computer. It starts none and needs no rights
// that the person does not have, also for a program that runs as administrator.
package proclist

// Process is one program that runs.
type Process struct {
	ID     int
	Parent int // the ID of the program that started it, which can have ended since
	// Born is when it started, in a unit of the system. With Boot it tells two programs apart that
	// had the same ID after each other. It is 0 when the system does not say it.
	Born uint64
	Name string // of its file, without a folder
	// Service says that it runs in the session of the Windows services. Nobody sees or closes such a program.
	Service bool
}
