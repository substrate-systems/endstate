// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"bufio"
	"html"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// maxList bounds one list of apps. The largest public one has a quarter of it.
const maxList = 256 << 20

// FlatpakSummaries gives the one line about each app that this Linux computer can install with Flatpak, by the
// ID of the app. Flatpak keeps the lists of its remotes here, so no server is asked.
func FlatpakSummaries() map[string]string {
	return flatpakSummaries([]string{filepath.Join(dataFolders()[0], "flatpak"), "/var/lib/flatpak"})
}

func flatpakSummaries(flatpaks []string) map[string]string {
	found := map[string]string{}
	for _, root := range flatpaks {
		for _, remote := range namesIn(filepath.Join(root, "appstream")) {
			for _, system := range namesIn(filepath.Join(root, "appstream", remote.Name())) {
				file, err := os.Open(filepath.Join(root, "appstream", remote.Name(), system.Name(), "active", "appstream.xml"))
				if err != nil {
					continue
				}
				readSummaries(io.LimitReader(file, maxList), found)
				file.Close()
			}
		}
	}
	return found
}

// readSummaries adds the apps of one list. Such a list has tens of megabytes, so it is read by line: each element
// that counts here stands on one of its own. The English line has no language.
func readSummaries(list io.Reader, found map[string]string) {
	lines := bufio.NewScanner(list)
	lines.Buffer(nil, 1<<20)
	var id string
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if strings.Contains(line, "<component ") { // behind the end of the one before it
			id = ""
		} else if name, ok := element(line, "id"); ok && id == "" {
			id = name
		} else if text, ok := element(line, "summary"); ok && id != "" {
			// Older entries name the desktop file, and some IDs end like one.
			for _, name := range []string{id, strings.TrimSuffix(id, ".desktop")} {
				if found[name] == "" {
					found[name] = text
				}
			}
		}
	}
}

func element(line, name string) (string, bool) {
	text, starts := strings.CutPrefix(line, "<"+name+">")
	text, ends := strings.CutSuffix(text, "</"+name+">")
	return html.UnescapeString(text), starts && ends
}
