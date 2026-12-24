// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"slices"
	"strings"
)

// NetworkShare returns the server and share of a Windows network path, or "" for
// a path on this computer. It reads only the text, so a path gets the same
// answer on every system. A device path that is not a drive or a volume of this
// computer counts as a share of its own, because its text does not say what it reaches.
// So does one with "..", which Windows can take back past the drive.
func NetworkShare(path string) string {
	path = strings.ToLower(strings.ReplaceAll(path, "/", `\`))
	if rest, ok := strings.CutPrefix(path, `\??\`); ok {
		path = `\\?\` + rest
	}
	rest, ok := strings.CutPrefix(path, `\\`)
	if !ok {
		return ""
	}
	if strings.HasPrefix(rest, `?\`) || strings.HasPrefix(rest, `.\`) {
		device := rest[2:]
		local := len(device) >= 2 && device[1] == ':' && 'a' <= device[0] && device[0] <= 'z' || strings.HasPrefix(device, "volume{")
		if local && !slices.Contains(strings.Split(device, `\`), "..") {
			return ""
		}
		unc, ok := strings.CutPrefix(device, `unc\`)
		if !ok {
			return path
		}
		rest = unc
	}
	server, rest, _ := strings.Cut(rest, `\`)
	share, _, _ := strings.Cut(rest, `\`)
	return server + `\` + share
}
