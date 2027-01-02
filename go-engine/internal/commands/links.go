// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/applinks"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// LinksFlags are the arguments of links.
type LinksFlags struct {
	Args    []string // a subcommand with what it is about; without them the command lists the apps
	Confirm bool     // the app does not run, although Windows does not say so

	// What a person says of a new app, as a setup would say it. look takes only Program.
	ID, Name, SHA256, Program, Page string
	Signer                          *string // empty means not signed
}

// LinksResult is the answer of links: all apps, or the one that a subcommand was about.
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

// RunLinks lists the apps that Endstate installed from a link, adds one, and changes one.
func RunLinks(flags LinksFlags) (interface{}, *envelope.Error) {
	if placementGOOS() != modules.PlatformWindows || linkRoot() == "" {
		return nil, envelope.NewError(envelope.ErrNotSupported, "Endstate installs apps from links only on Windows.")
	}
	if len(flags.Args) == 0 {
		here := linksHere()
		apps, err := here.Apps()
		if err != nil {
			return nil, envelope.NewError(envelope.ErrInternalError, applinks.InWords(err)+".")
		}
		return &LinksResult{Apps: apps, Warnings: unfinishedLinks(here.Strays())}, nil
	}
	what, rest := flags.Args[0], flags.Args[1:]
	flags.Args = nil
	options := flags
	options.Confirm = false
	if what == "look" {
		options.Program = ""
	}
	number := 0
	if len(rest) > 0 {
		number, _ = strconv.Atoi(rest[0])
	}
	switch {
	case what == "add" && len(rest) == 1:
		return addLink(rest[0], flags)
	case !reflect.DeepEqual(options, LinksFlags{}):
	case what == "look" && len(rest) == 1:
		return lookAtLink(rest[0], flags.Program)
	case what == "answer" && len(rest) == 2 && number > 0 && (rest[1] == applinks.StartedYes || rest[1] == applinks.StartedNo):
		return changeLink(number, envelope.ErrInternalError, func(n applinks.Installer) (applinks.App, error) {
			return n.Answer(number, rest[1] == applinks.StartedYes)
		})
	case what == "remove" && len(rest) == 1 && number > 0:
		return changeLink(number, envelope.ErrRemovalFailed, func(n applinks.Installer) (applinks.App, error) {
			return n.Remove(number, programsHere(), flags.Confirm)
		})
	case what == "forget" && len(rest) == 1 && number > 0:
		return changeLink(number, envelope.ErrRemovalFailed, func(n applinks.Installer) (applinks.App, error) { return n.Forget(number) })
	}
	return nil, envelope.NewError(envelope.ErrManifestValidationError, "These words or options do not fit together after links. Nothing was changed.").
		WithRemediation("Run '" + linksLine("--help") + "' to see the subcommands, and '" + linksLine() + "' to see the numbers of the apps.")
}

// changeLink does one thing with the installation that has this number. failed is the code of an error.
func changeLink(number int, failed envelope.ErrorCode, change func(applinks.Installer) (applinks.App, error)) (interface{}, *envelope.Error) {
	unlock, lockErr := lockMachineState()
	if lockErr != nil {
		return nil, lockErr
	}
	defer unlock()
	installer := linkInstaller("")
	said, _ := installer.Recover() // a record that cannot be read stops the change too
	app, err := change(installer)
	if err != nil {
		return nil, linksError(number, failed, err, said)
	}
	return &LinksResult{Apps: []applinks.App{app}, Warnings: unfinishedLinks(said)}, nil
}

func programsHere() applinks.Programs {
	return applinks.Programs{List: processListFn, File: processPathFn}
}

// linksError is the error of a command that left an app as it was. said is what the command finished before.
func linksError(number int, code envelope.ErrorCode, err error, said []string) *envelope.Error {
	failed := applinks.AsFailure(applinks.ReasonRecord, err)
	switch failed.Reason {
	case applinks.ReasonNoSuchNumber:
		code = envelope.ErrNotFound
	case applinks.ReasonCannotTell:
		code = envelope.ErrConfirmationRequired
	}
	detail := failed.Detail()
	detail["number"] = number
	return envelope.NewError(code, strings.Join(append(said, failed.Message), " ")).WithDetail(detail)
}
