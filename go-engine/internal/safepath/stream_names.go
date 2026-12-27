// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"fmt"
	"runtime"
	"strings"
)

// RefuseStream refuses a path with a name that Windows reads as a stream, such as "file.txt::$DATA". Such a
// name is another spelling of a file or folder, and while that one is not there, no look at the disk tells
// which one it is. The full spelling with a type is refused on every system. Windows also reads each other
// ":" behind a name as a stream, and elsewhere a file can have one in its name.
func RefuseStream(path string) error { return refuseStream(path, runtime.GOOS == "windows") }

func refuseStream(path string, windows bool) error {
	names := strings.Split(path, "/")
	if windows {
		names = strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == '\\' })
	}
	for _, name := range names {
		_, stream, has := strings.Cut(name, ":")
		drive := windows && len(name) == 2
		if has && !drive && (windows || strings.Contains(stream, ":$")) {
			return fmt.Errorf("%q names a stream of a file or folder, and Endstate writes only whole files", name)
		}
	}
	return nil
}
