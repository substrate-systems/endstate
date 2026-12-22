// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import "strings"

// onAnotherShare reports whether include names a network share that basePath
// does not lie on.
func onAnotherShare(basePath, include string) bool {
	share := networkShare(include)
	return share != "" && share != networkShare(basePath)
}

// networkShare returns the server and share of a Windows network path, or "" for
// a path on this computer. It reads only the text, so a manifest gets the same
// answer on every system. A device path that is not a drive counts as a share of
// its own, because its text does not say what it reaches.
func networkShare(path string) string {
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
		if len(device) >= 2 && device[1] == ':' {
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
