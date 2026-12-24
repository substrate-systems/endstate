// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package driver

// HasAdministratorRights is a question of Windows only.
func HasAdministratorRights() bool { return false }
