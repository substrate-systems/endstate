// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package schedule

func fromConsolePage(out []byte) string { return string(out) }
