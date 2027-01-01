// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew

// Homebrew does not run on Windows.
func ownedByMe(string) bool { return true }

func mayChange(string) bool { return true }
