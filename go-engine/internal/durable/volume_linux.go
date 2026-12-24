// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package durable

import (
	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"golang.org/x/sys/unix"
)

// SyncVolume brings to the disk everything that the system still holds in memory for the
// volume with folder.
func SyncVolume(folder string) error {
	descriptor, err := unix.Open(folder, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_DIRECTORY, 0)
	if err != nil {
		return err
	}
	defer unix.Close(descriptor)
	return flushError(checkpoint.FlushVolume(folder, func() error { return unix.Syncfs(descriptor) }))
}
