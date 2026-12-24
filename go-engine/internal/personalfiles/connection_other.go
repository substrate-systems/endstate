// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !linux

package personalfiles

// connectionOf gives "": neither Windows nor macOS has a number for this that is known never to
// come twice.
func connectionOf(string) string { return "" }
