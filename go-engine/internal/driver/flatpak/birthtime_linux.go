// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package flatpak

import (
	"time"

	"golang.org/x/sys/unix"
)

func folderBirthTime(path string) time.Time {
	const mask = unix.STATX_BTIME | unix.STATX_TYPE
	var stat unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, path, unix.AT_SYMLINK_NOFOLLOW, mask, &stat); err != nil || stat.Mask&mask != mask || stat.Mode&unix.S_IFMT != unix.S_IFDIR {
		return time.Time{}
	}
	return time.Unix(stat.Btime.Sec, int64(stat.Btime.Nsec)).UTC()
}
