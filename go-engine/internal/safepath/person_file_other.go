// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows && !darwin

package safepath

import "os"

func leadsElsewhere(_ string, info os.FileInfo) bool { return info.Mode()&os.ModeSymlink != 0 }

// Linux has no common mark for such files. A cloud drive is a volume of its own there.
func cloudOnly(os.FileInfo) bool { return false }

func isFile(info os.FileInfo) bool { return info.Mode().IsRegular() }
