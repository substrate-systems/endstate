// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"path/filepath"
	"runtime"
	"strings"
)

// TrimWindowsNames gives a clean path as Windows opens it: without the dots and spaces at
// the end of each name. On other systems they are a part of the name.
func TrimWindowsNames(path string) string {
	if runtime.GOOS != "windows" {
		return path
	}
	return TrimNames(path, string(filepath.Separator))
}

// TrimNames takes the dots and spaces from the end of each name in path.
func TrimNames(path, separator string) string {
	names := strings.Split(path, separator)
	for i, name := range names {
		if trimmed := strings.TrimRight(name, ". "); trimmed != "" {
			names[i] = trimmed
		}
	}
	return strings.Join(names, separator)
}
