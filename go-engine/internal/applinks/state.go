// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// Root is the folder of the apps from links, below the local app data of the person. It is empty
// when Windows names no such folder.
func Root(localAppData string) string {
	if !filepath.IsAbs(localAppData) {
		return ""
	}
	return filepath.Join(localAppData, "Programs", "Endstate Apps")
}

// Computer is what decides about a row on this computer.
type Computer struct {
	root   string
	record *Record
	err    error
}

// Look reads the record. It changes nothing, and keeps an error for the rows.
func Look(root, stateFolder string) Computer {
	if root == "" {
		//lint:ignore ST1005 the sentence begins with a name
		return Computer{err: errors.New("Windows does not name the folder for the local programs")}
	}
	record, err := ReadRecord(root, stateFolder)
	return Computer{root: root, record: record, err: err}
}

// Another is a computer without any app, such as the new one that a plan is for.
func Another() Computer { return Computer{record: &Record{}} }

// Shown is a path or a name for a text. Part of it comes from a setup or an archive of a stranger, so it
// stands in quotation marks, and nobody takes it for words of Endstate.
func Shown(path string) string { return strings.ReplaceAll(strconv.Quote(path), `\\`, `\`) }

// say is fmt.Sprintf for a text that people read. An error stands there with InWords.
func say(format string, parts ...any) string {
	for at, part := range parts {
		if err, ok := part.(error); ok {
			parts[at] = InWords(err)
		}
	}
	return fmt.Sprintf(format, parts...)
}

// InWords is an error for a person, inside a sentence. Go writes the call that failed with its paths. This
// leaves the path, in quotation marks, unless the sentence names it already, and the reason of the system.
// Windows ends a reason with a full stop, which the sentence has too.
func InWords(err error) string {
	text := err.Error()
	if call, path, reason := systemCall(err); call != "" {
		rest := strings.Replace(text, call, "", 1)
		if !strings.Contains(rest, Shown(path)) {
			reason = Shown(path) + ": " + reason
		}
		text = strings.Replace(text, call, reason, 1)
	}
	return strings.TrimSuffix(text, ".")
}

// systemCall gives what Go wrote about a call of the system, the path in it and the reason.
func systemCall(err error) (call, path, reason string) {
	var one *fs.PathError
	var two *os.LinkError
	if errors.As(err, &one) {
		return one.Error(), one.Path, one.Err.Error()
	} else if errors.As(err, &two) {
		return two.Error(), two.Old, two.Err.Error()
	}
	return "", "", ""
}

// Row gives the state of an app with a download, and a sentence about it. The setup was compared
// with itself before, so SameAs, Clash and Problem of the download decide first.
func (c Computer) Row(app manifest.App, windows bool) *manifest.LinkRow {
	d := app.Download
	row := &manifest.LinkRow{Page: app.Page(), Host: hostOf(*d)}
	if d.Problem == "" {
		row.URL, row.Program, row.SHA256, row.Version, row.Signer = d.URL, d.Program, strings.ToLower(d.SHA256), d.Version, &d.Signer
	}
	is := func(state, format string, parts ...any) *manifest.LinkRow {
		row.State, row.Message = state, say(format, parts...)
		return row
	}
	switch {
	case d.Clash != "":
		return is(manifest.LinkConflict, "These apps of the setup contradict each other: %s. None of them is installed from its link.", d.Clash)
	case d.SameAs != "":
		row.SameAs = d.SameAs
		return is(manifest.LinkSameAs, "This is the same app as %q of this setup.", d.SameAs)
	case d.Problem != "":
		return is(manifest.LinkNotSupported, "%s Endstate cannot install this app, so install it yourself.", d.Problem)
	case !windows:
		return is(manifest.LinkOtherSystem, "This app is for Windows only.")
	case c.err != nil:
		return is(manifest.LinkUnclear, "Nothing is installed from a link: %v.", c.err)
	}
	if other := c.active(func(i Installation) bool {
		return strings.EqualFold(i.Download.SHA256, d.SHA256) && i.Download.Program == d.Program
	}); other != nil {
		row.Folder, row.Number = other.folder(), other.Number
		status, text := other.now()
		if status != StepInstalled {
			return is(manifest.LinkChanged, "%s", text)
		}
		return is(manifest.LinkPresent, "%s", text)
	}
	if other := c.active(func(i Installation) bool {
		return strings.EqualFold(i.ID, app.ID) || strings.EqualFold(i.Download.SHA256, d.SHA256) || i.Download.AddressKey() == d.AddressKey()
	}); other != nil {
		row.Folder, row.Number = other.folder(), other.Number
		first := "remove that one first: endstate links remove %d"
		if other.misplaced { // removal refuses that one
			first = "let Endstate forget that one first. That deletes and moves nothing: endstate links forget %d"
		}
		return is(manifest.LinkUnclear, "%s is another file or program than %s, which Endstate installed from a link before. If you want this one, "+first,
			describe(app.ID, app.DisplayName, *d), describe(other.ID, other.Name, other.Download), other.Number)
	}
	if c.root != "" {
		place := Place(c.root, cmp.Or(app.DisplayName, app.ID), d.SHA256)
		if _, err := os.Lstat(place); err == nil {
			row.Folder = place
			return is(manifest.LinkFolderExists, "A folder is at the place for this app, and Endstate leaves it as it is: %s.", Shown(place))
		} else if !errors.Is(err, fs.ErrNotExist) {
			return is(manifest.LinkUnclear, "Nothing is installed from a link: %v.", err)
		}
	}
	return is(manifest.LinkCanInstall, "This app comes from a link on %q, and nobody checked it.", row.Host)
}

func (c Computer) active(fits func(Installation) bool) *Installation {
	at := slices.IndexFunc(c.record.Installations, func(i Installation) bool { return i.Active() && fits(i) })
	if at < 0 {
		return nil
	}
	return &c.record.Installations[at]
}

// folder is the place of the app for an answer.
func (i Installation) folder() string {
	if i.misplaced {
		return ""
	}
	return i.Place
}

func hostOf(d manifest.Download) string {
	address, err := d.Address()
	if err != nil {
		return ""
	}
	return address.Hostname()
}

func describe(id, name string, d manifest.Download) string {
	return fmt.Sprintf("%q (%q, version %q, %q from %q, checksum %.8s)", cmp.Or(name, id), id, d.Version, d.Program, hostOf(d), strings.ToLower(d.SHA256))
}

// Place is the folder that Endstate chooses for an app. No setup names a folder.
func Place(root, name, sum string) string {
	return filepath.Join(root, folderName(name)+"-"+strings.ToLower(sum[:min(len(sum), 8)]))
}

// folderName makes a name of a setup safe as a part of a Windows path.
func folderName(name string) string {
	const most = 60
	runes := []rune(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r) || strings.ContainsRune("-_+()", r):
			return r
		case r == ' ' || r == '.':
			return r
		}
		return '_'
	}, name))
	name = strings.Trim(string(runes[:min(len(runes), most)]), " .")
	if name == "" || isDevice(name) {
		name = "_" + name
	}
	return name
}
