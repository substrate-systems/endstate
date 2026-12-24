// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package commands

// RunWithoutWindow does nothing here: the scheduler of this system opens no window.
func RunWithoutWindow() (code int, done bool) { return 0, false }
