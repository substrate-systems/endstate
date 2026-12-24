// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !linux

package durable

import "github.com/Artexis10/endstate/go-engine/internal/checkpoint"

// SyncVolume gives ErrNoVolumeSync: Windows offers this only to an administrator, and macOS
// does not wait until it is done.
func SyncVolume(folder string) error {
	return checkpoint.FlushVolume(folder, func() error { return ErrNoVolumeSync })
}
