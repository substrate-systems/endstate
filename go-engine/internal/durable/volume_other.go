// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !linux && !windows

package durable

import "github.com/Artexis10/endstate/go-engine/internal/checkpoint"

// SyncVolume gives ErrNoVolumeSync: macOS does not wait until it is done.
func SyncVolume(folder string) error {
	return flushError(checkpoint.FlushVolume(folder, func() error { return ErrNoVolumeSync }))
}
