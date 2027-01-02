// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"cmp"
	"errors"
	"io/fs"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// Why the next save has no link of an installed app.
const (
	OutNoAnswer   = "link_no_answer"
	OutNotStarted = "link_not_started"
	OutChanged    = "link_app_changed"
	OutGone       = "link_app_gone"
)

// Saved is an installed app as the next save has it.
type Saved struct {
	Number int
	App    manifest.App // with the download, or as one to install by hand
	Out    string       // why the download stays out, or nothing
}

// ForSave gives the apps of this computer for a save. An installation or a removal that a stop cut is not among
// them, because nobody knows yet how it ends.
func (c Computer) ForSave() (apps []Saved, err error) {
	if c.err != nil {
		return nil, c.err
	}
	for _, i := range c.record.Installations {
		if i.Step == StepInstalled {
			apps = append(apps, i.forSave())
		}
	}
	return apps, nil
}

func (i Installation) forSave() Saved {
	s := Saved{Number: i.Number, App: manifest.App{ID: i.ID, DisplayName: i.Name, Refs: map[string]string{},
		Manual: &manifest.ManualApp{VerifyPath: PlaceInSetup(cmp.Or(i.Name, i.ID), i.Download.SHA256, i.Download.Program), Launch: i.Page}}}
	from := &manifest.FromLink{SHA256: strings.ToLower(i.Download.SHA256), Program: i.Download.Program}
	gone := false
	if !i.misplaced { // nothing looks at the folder of that one
		_, err := safepath.IdentityOf(i.Place)
		gone = errors.Is(err, fs.ErrNotExist)
	}
	switch {
	case gone:
		s.Out, from = OutGone, nil
	case i.misplaced || !i.Unchanged():
		s.Out = OutChanged
	case i.Started == StartedNo:
		s.Out = OutNotStarted
	case i.Started != StartedYes:
		s.Out = OutNoAnswer
	default:
		s.App.Download, from = new(i.Download), nil
	}
	s.App.Manual.From = from
	return s
}

// Is says that the installation with this number is the one of this file and program.
func (c Computer) Is(number int, sum, program string) bool {
	return c.err == nil && slices.ContainsFunc(c.record.Installations, func(i Installation) bool {
		return i.Number == number && strings.EqualFold(i.Download.SHA256, sum) && i.Download.Program == program
	})
}

// Ended gives the last step of the app that a row of a save names: StepRemoved, StepGone or StepForgotten. It is
// empty for an app that is here, for one that Endstate never installed, and while a stopped installation or removal
// has this ID.
func (c Computer) Ended(id, sum, program string) string {
	if c.err != nil {
		return ""
	}
	if other := c.active(func(i Installation) bool { return strings.EqualFold(i.ID, id) && i.Step != StepInstalled }); other != nil {
		return ""
	}
	for _, i := range slices.Backward(c.record.Installations) {
		// One that was not finished never came, so it says nothing of the one before it.
		if i.Step == StepNotFinished || !strings.EqualFold(i.ID, id) || !strings.EqualFold(i.Download.SHA256, sum) || i.Download.Program != program {
			continue
		}
		if i.Active() {
			return ""
		}
		return i.Step
	}
	return ""
}

// PlaceInSetup is the program of an app as a setup names it: in the folder that Endstate would choose, for
// every person and computer.
func PlaceInSetup(name, sum, program string) string {
	folder := folderName(name) + "-" + strings.ToLower(sum[:min(len(sum), 8)])
	return `%LOCALAPPDATA%\Programs\Endstate Apps\` + folder + `\` + strings.ReplaceAll(program, "/", `\`)
}
