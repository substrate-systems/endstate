//go:build !linux

// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package flatpak

import "time"

func folderBirthTime(string) time.Time { return time.Time{} }
