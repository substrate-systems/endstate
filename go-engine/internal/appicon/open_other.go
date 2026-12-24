//go:build !windows

// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import "io/fs"

func localVolume(string) bool { return true }

func mayLeaveComputer(fs.FileInfo) bool { return false }
