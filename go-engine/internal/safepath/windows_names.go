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
	names := strings.Split(path, string(filepath.Separator))
	for i, name := range names {
		if trimmed := strings.TrimRight(name, ". "); trimmed != "" {
			names[i] = trimmed
		}
	}
	return strings.Join(names, string(filepath.Separator))
}
