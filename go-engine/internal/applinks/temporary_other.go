// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package applinks

import "os"

// createTemporary makes a file that has no name any more, so it is gone when the engine closes it or ends.
func createTemporary(folder string) (*os.File, error) {
	file, err := os.CreateTemp(folder, "endstate-*.tmp")
	if err != nil {
		return nil, err
	}
	if err := os.Remove(file.Name()); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}
