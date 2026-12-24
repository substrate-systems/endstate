// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package winget

import (
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// unknownArgument is the exit code of Winget for an option that it does not have.
const unknownArgument = 0x8A150002

// listDetails runs `winget list` with args and --details. Winget before 1.28 does not know that
// option: then out is the plain table, which does not name the entry in the uninstall list.
func listDetails(winget func(args ...string) (string, int, error), args ...string) (out string, table bool, err error) {
	args = append([]string{"list"}, args...)
	out, code, err := winget(append(args[:len(args):len(args)], "--details")...)
	if err == nil && uint32(code) == unknownArgument {
		out, code, err = winget(args...)
		table = code == 0 // else it says that there is no app
	}
	if err == nil {
		err = exitError(code)
	}
	return out, table, err
}

// parseUpgradeTable reads the plain table of `winget list --upgrade-available --source winget`, with
// the same answer as parseUpgrades. The headings are translated, so the reader goes from the right:
// source, offered version, version, ref, and the rest is the name.
func parseUpgradeTable(out string) (apps []driver.Update, pinsHidden bool, err error) {
	inTable, tables, texts := false, 0, 0
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		line = strings.TrimSpace(line[strings.LastIndexByte(line, '\r')+1:]) // what a progress bar leaves behind
		words := strings.Fields(line)
		switch {
		case len(line) > 10 && strings.Trim(line, "-") == "":
			inTable = true
			tables++
		case strings.Contains(line, "--include-pinned"):
			inTable, pinsHidden = false, true
		case !inTable && len(apps) == 0 && strings.Contains(line, "winget"):
			// As in parseUpgrades: Winget names the source that failed, and ends with 0.
			return nil, false, driver.ErrUpdatesUnreachable
		case !inTable:
			if len(words) > 0 {
				texts++
			}
		case len(words) == 0 || words[len(words)-1] != "winget":
			inTable = false // the number of updates, or the heading of the next table
		default:
			if len(words) < 5 {
				return nil, false, unreadable("a row is too short")
			}
			words = words[:len(words)-1]
			available, version, at := words[len(words)-1], words[len(words)-2], len(words)-3
			if words[at] == "<" || words[at] == ">" {
				version, at = words[at]+version, at-1
			}
			// Winget shortens a long ref, and a version can have a space.
			if ref := words[at]; at < 1 || !strings.Contains(ref, ".") || strings.Contains(line[strings.LastIndex(line, ref):], "…") ||
				strings.Trim(ref, "0123456789.") == "" {
				return nil, false, unreadable("a row does not name its app")
			}
			apps = append(apps, driver.Update{Ref: words[at], Name: strings.Join(words[:at], " "), Version: certain(version), Available: available})
		}
	}
	if tables == 0 && texts == 1 { // the one line that says that there is no update
		return nil, pinsHidden, nil
	}
	if len(apps) == 0 {
		return nil, false, unreadable("no table")
	}
	return apps, pinsHidden, nil
}
