// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import "golang.org/x/sys/unix"

// dropAccessList has nothing to do: the mode of a new file limits what its folder passes on.
func dropAccessList(string) error { return nil }

func renameNoReplace(from, to string) error {
	return unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
}
