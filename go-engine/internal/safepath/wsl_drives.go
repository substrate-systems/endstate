// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"path"
	"slices"
	"strings"
)

// aboveDrivesInWSL has the folders of a Linux of WSL that have the drives below them: /mnt as WSL itself
// makes it, the two of Docker Desktop, and the one in which WSL shows the whole Linux once more.
var aboveDrivesInWSL = []string{"/", "/mnt", "/mnt/host", "/run", "/run/desktop", "/run/desktop/mnt", "/run/desktop/mnt/host",
	"/mnt/wslg", "/mnt/wslg/distro", "/mnt/wslg/distro/mnt"}

// DrivePlacesInWSL gives the places on the drives of this computer that place can be, when it is in a
// Linux of WSL. That Linux has the drives below /mnt, or below another folder that a person chose, each
// under its letter: \\wsl.localhost\Ubuntu\mnt\c\Users is C:\Users. So each folder with a name of one
// letter can be a drive. It reads only the text, and gives nothing for a place outside WSL.
//
// A folder that has the drives below it, such as \\wsl.localhost\Ubuntu\mnt, is every drive.
//
// A place below /home or /root that itself has such a name, such as /home/someone/c, is no drive: to take
// it for one would make it the whole drive.
func DrivePlacesInWSL(place string) []string {
	place = strings.ReplaceAll(place, `\`, "/")
	if !strings.HasPrefix(place, "//") {
		return nil
	}
	names := strings.Split(place, "/")
	server := slices.IndexFunc(names, func(name string) bool {
		name = strings.TrimRight(name, ". ")
		return strings.EqualFold(name, "wsl$") || strings.EqualFold(name, "wsl.localhost")
	})
	if server < 0 {
		return nil
	}
	inLinux := path.Clean("/" + strings.Join(names[min(server+2, len(names)):], "/"))
	if slices.Contains(aboveDrivesInWSL, strings.ToLower(TrimNames(inLinux, "/"))) {
		var drives []string
		for letter := 'A'; letter <= 'Z'; letter++ {
			drives = append(drives, string(letter)+`:\`)
		}
		return drives
	}
	names = strings.Split(strings.TrimPrefix(inLinux, "/"), "/")
	var places []string
	for index, name := range names {
		letter := strings.ToUpper(strings.TrimRight(name, ". "))
		if len(letter) != 1 || letter[0] < 'A' || letter[0] > 'Z' {
			continue
		}
		rest := names[index+1:]
		if len(rest) == 0 && (names[0] == "home" || names[0] == "root") {
			continue
		}
		places = append(places, letter+`:\`+strings.Join(rest, `\`))
	}
	return places
}
