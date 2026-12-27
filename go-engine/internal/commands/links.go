// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/applinks"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// LinksFlags are the arguments of links.
type LinksFlags struct {
	Args    []string // remove or forget, and the number of an app; without them the command lists the apps
	Confirm bool     // the app does not run, although Windows does not say so
}

// LinksResult is the answer of links: all apps, or the one of remove and forget.
type LinksResult struct {
	Apps     []applinks.App   `json:"apps"`
	Warnings []CommandWarning `json:"warnings,omitempty"`
}

func (r *LinksResult) String() string {
	var p page
	for _, warning := range r.Warnings {
		p.line(warning.Message)
	}
	if len(r.Apps) == 0 {
		p.line("Endstate installed no app from a link here.")
	}
	for _, app := range r.Apps {
		p.line(fmt.Sprintf("%d  %q: %s", app.Number, cmp.Or(app.Name, app.ID), strings.ReplaceAll(app.Status, "_", " ")))
		p.put("   ", app.Message)
	}
	return p.String()
}

// RunLinks lists the apps that Endstate installed from a link, and removes or forgets one.
func RunLinks(flags LinksFlags) (interface{}, *envelope.Error) {
	if placementGOOS() != modules.PlatformWindows || linkRoot() == "" {
		return nil, envelope.NewError(envelope.ErrNotSupported, "Endstate installs apps from links only on Windows.")
	}
	if len(flags.Args) == 0 {
		apps, err := linksHere().Apps()
		if err != nil {
			return nil, envelope.NewError(envelope.ErrInternalError, err.Error())
		}
		return &LinksResult{Apps: apps}, nil
	}
	number := 0
	if len(flags.Args) == 2 && (flags.Args[0] == "remove" || flags.Args[0] == "forget") {
		number, _ = strconv.Atoi(flags.Args[1])
	}
	if number < 1 {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "The command needs remove or forget with the number of one app, or nothing after links. Nothing was changed.").
			WithRemediation("Run 'endstate links' to see the numbers.")
	}

	unlock, lockErr := lockMachineState()
	if lockErr != nil {
		return nil, lockErr
	}
	defer unlock()
	installer := linkInstaller("")
	said, _ := installer.Recover() // a record that cannot be read stops the command below
	var app applinks.App
	var err error
	if flags.Args[0] == "remove" {
		app, err = installer.Remove(number, programsHere(), flags.Confirm)
	} else {
		app, err = installer.Forget(number)
	}
	if err != nil {
		return nil, linksError(number, err, said)
	}
	return &LinksResult{Apps: []applinks.App{app}, Warnings: unfinishedLinks(said)}, nil
}

func programsHere() applinks.Programs {
	return applinks.Programs{List: processListFn, File: processPathFn}
}

// linksError is the error of a command that left an app as it was. said is what the command finished before.
func linksError(number int, err error, said []string) *envelope.Error {
	failed := &applinks.Failure{Reason: applinks.ReasonRecord, Message: err.Error()}
	_ = errors.As(err, &failed)
	code := envelope.ErrRemovalFailed
	switch failed.Reason {
	case applinks.ReasonNoSuchNumber:
		code = envelope.ErrNotFound
	case applinks.ReasonCannotTell:
		code = envelope.ErrConfirmationRequired
	}
	return envelope.NewError(code, strings.Join(append(said, failed.Message), " ")).
		WithDetail(map[string]any{"number": number, "reason": failed.Reason})
}
