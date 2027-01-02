// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf16"
)

// windowsDevice has the names that Windows keeps for devices, also with an extension.
// nosemgrep: ep-word-search-go -- Windows reserves these names of devices, and the list is closed
var windowsDevice = regexp.MustCompile(`(?i)^(?:con|prn|aux|nul|conin\$|conout\$|(?:com|lpt)[1-9¹²³]) *(?:\.|$)`)

// StorableOnWindows reports whether Windows can store every name of a path with slashes. It
// gives the same answer on every system: a save is made on one and opened on another.
func StorableOnWindows(path string) bool {
	for _, name := range strings.Split(path, "/") {
		if name == "" || strings.ContainsAny(name, `<>:"|?*\`) || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") ||
			strings.ContainsFunc(name, func(r rune) bool { return r < ' ' }) || windowsDevice.MatchString(name) || len(utf16.Encode([]rune(name))) > 255 {
			return false
		}
	}
	return true
}

// leaveOutForWindows removes from the staged folder what Windows cannot store, and of two names
// that differ only in case the second, because the same save opens on Windows. It names each of
// them, and gives the number of files that it removed. below is the path of folder in the
// captured folder, with slashes.
func (l *linkedSettings) leaveOutForWindows(folder, captured, below string) (removed int, err error) {
	entries, err := os.ReadDir(folder) // in the order of the names
	if err != nil {
		return 0, err
	}
	seen := map[string]string{}
	for _, entry := range entries {
		at, name := filepath.Join(folder, entry.Name()), entry.Name()
		relative := strings.TrimPrefix(below+"/"+name, "/")
		first, again := seen[strings.ToUpper(name)]
		why := ""
		switch {
		case !StorableOnWindows(name):
			why = whyNotOnWindows
		case again:
			why = fmt.Sprintf(whySameOnWindows, first)
		default:
			seen[strings.ToUpper(name)] = name
			if entry.IsDir() {
				inside, err := l.leaveOutForWindows(at, captured, relative)
				if removed += inside; err != nil {
					return removed, err
				}
			}
			continue
		}
		if entry.IsDir() {
			err = filepath.WalkDir(at, func(_ string, one os.DirEntry, err error) error {
				if err == nil && !one.IsDir() {
					removed++
				}
				return err
			})
			if err != nil {
				return removed, err
			}
		} else {
			removed++
		}
		if err := os.RemoveAll(at); err != nil {
			return removed, err
		}
		l.leave(belowName(captured, relative), why)
	}
	return removed, nil
}
