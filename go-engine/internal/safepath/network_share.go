// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// NetworkShare returns the server and share of a Windows network path, the computer of a path
// below a folder of automounts, or "" for a path on this computer. It reads only the text, so a path gets the same
// answer on every system. A device path that is not a drive or a volume of this
// computer counts as a share of its own, because its text does not say what it reaches.
// So does one with "..", which Windows can take back past the drive.
//
// A name of a device below \\?\GLOBALROOT counts as a share, because a link can hold any such
// text. LiesOnShare knows them apart for a place that the system gave.
func NetworkShare(path string) string {
	if share := windowsShare(path); share != "" {
		return share
	}
	host := automounted(path, "")
	if host != "" {
		host = automounted(path, homeHost())
	}
	return host
}

func windowsShare(path string) string {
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

// automounts are the folders in which Linux and macOS can connect each name at the first look at it. Each
// name there is a computer, for /afs a cell. The folders themselves are on this computer.
var automounts = []string{`\net`, `\afs`, `\cifs`}

// rootAgain are names under which macOS has its top folder once more.
var rootAgain = []string{`\System\Volumes\Data`, `\.nofollow`}

// automounted gives the first folder of automounts on a path with the computer below it, other than
// except. A ".." after such a name does not take the look back.
func automounted(path, except string) string {
	path = strings.ReplaceAll(path, "/", `\`)
	if !strings.HasPrefix(path, `\`) {
		return ""
	}
	place := ""
	is := func(folder string) bool { return strings.EqualFold(place, folder) }
	for _, name := range strings.Split(path, `\`) {
		switch {
		case name == "" || name == ".":
		case name == "..":
			place = place[:max(strings.LastIndex(place, `\`), 0)]
		default:
			mount := slices.ContainsFunc(automounts, is)
			place += `\` + name
			if mount && !is(except) {
				return strings.ToLower(place)
			}
			if slices.ContainsFunc(rootAgain, is) {
				place = ""
			}
		}
	}
	return ""
}

// realHome follows the links of the home folder.
var realHome = filepath.EvalSymlinks

// homeHost is the computer below one of automounts on which the home folder of the person lies, or "". The
// system uses that one all the time, so it counts as this computer.
func homeHost() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	if host := automounted(home, ""); host != "" {
		return host
	}
	if home, err = realHome(home); err != nil {
		return ""
	}
	return automounted(home, "")
}

const deviceRoot = `\\?\GLOBALROOT\Device\`

// LiesOnShare reports whether a place that PlaceOf or RealPath gave is on another computer. It knows
// the shares of Windows only.
func LiesOnShare(place string) bool {
	if len(place) < len(deviceRoot) || !strings.EqualFold(place[:len(deviceRoot)], deviceRoot) {
		return windowsShare(place) != ""
	}
	device, _, _ := strings.Cut(strings.ToLower(place[len(deviceRoot):]), `\`)
	return device == "mup" || strings.Contains(device, "redir")
}

// deviceName gives the place that Windows names with a device, in a form that can be opened. The
// device for shares becomes the name of the share: before it stand names of the program that
// connects, each with a ";".
func deviceName(place string) string {
	const shares = `\Device\Mup\`
	if len(place) < len(shares) || !strings.EqualFold(place[:len(shares)], shares) {
		return `\\?\GLOBALROOT` + place
	}
	rest := place[len(shares):]
	for strings.HasPrefix(rest, ";") {
		_, rest, _ = strings.Cut(rest, `\`)
	}
	return `\\` + rest
}
