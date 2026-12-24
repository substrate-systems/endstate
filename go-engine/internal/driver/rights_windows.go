// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package driver

import "golang.org/x/sys/windows"

// HasAdministratorRights reports whether this process can change the computer for everybody, so
// that Windows does not ask again.
func HasAdministratorRights() bool { return windows.GetCurrentProcessToken().IsElevated() }
