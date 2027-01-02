// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/applinks"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// fetchNewLinkFn downloads a file that no setup names yet, and gives its checksum.
var fetchNewLinkFn = applinks.FetchNew

// examineLinkFn looks into such a file.
var examineLinkFn = func(file *os.File, address, program string) (*applinks.Found, error) {
	return linkInstaller("").Examine(file, address, program, bundle.LookFolder)
}

// LinkLook is the answer of links look.
type LinkLook struct {
	URL string `json:"url"`
	*applinks.Found
}

func (r *LinkLook) String() string {
	var p page
	p.line(fmt.Sprintf("The file from %q has this checksum: %s", r.Host, r.SHA256))
	if len(r.Programs) > 0 {
		p.section("Programs in it:")
		for _, name := range r.Programs {
			p.put("  ", fmt.Sprintf("%q", name))
		}
	}
	p.section(r.Message)
	if r.Signer != nil {
		signer := "--signer=" // a terminal can lose an empty text
		if *r.Signer != "" {
			signer = fmt.Sprintf("--signer %q", *r.Signer)
		}
		p.line(fmt.Sprintf("To install it, use links add with this address, this checksum, --program %q and %s. Choose --id and --name, and give a page of the app with --page.", r.Program, signer))
	}
	p.line("Nothing was installed or started, and nothing of the file stays on this computer.")
	return p.String()
}

// lookAtLink downloads a file and says what is in it. It changes nothing, so it needs no lock.
func lookAtLink(address, program string) (interface{}, *envelope.Error) {
	if _, err := manifest.PublicAddress(address, false); err != nil {
		return nil, badLinkValue(fmt.Sprintf("The address of the download %v.", err))
	}
	clearLeft() // what a look left that was stopped
	file, sum, err := fetchNewLinkFn(address)
	if err != nil {
		return nil, linkNotUsable(err, nil)
	}
	defer file.Close()
	found, err := examineLinkFn(file, address, program)
	if err != nil {
		return nil, linkNotUsable(err, nil)
	}
	found.SHA256 = sum
	return &LinkLook{URL: address, Found: found}, nil
}

// addLink installs an app that a person names without a setup. Every value is theirs, so the call is the
// approval of this one file.
func addLink(address string, flags LinksFlags) (interface{}, *envelope.Error) {
	var missing []string
	for _, one := range []struct{ name, value string }{{"--id", flags.ID}, {"--name", flags.Name}, {"--sha256", flags.SHA256}, {"--program", flags.Program}, {"--page", flags.Page}} {
		if one.value == "" {
			missing = append(missing, one.name)
		}
	}
	if flags.Signer == nil {
		missing = append(missing, "--signer")
	}
	if len(missing) > 0 {
		return nil, badLinkValue("links add also needs " + strings.Join(missing, ", ") + ".")
	}
	app := manifest.App{ID: flags.ID, DisplayName: flags.Name, Manual: &manifest.ManualApp{Launch: flags.Page},
		// Nobody says which version it is. The checksum names the file.
		Download: &manifest.Download{URL: address, SHA256: strings.ToLower(flags.SHA256), Kind: "zip", Version: "unknown", Program: flags.Program, Signer: *flags.Signer}}
	for _, one := range []struct{ name, value string }{{"--id", flags.ID}, {"--name", flags.Name}} {
		// --only and --exclude separate the IDs with a comma.
		if manifest.HasHidden(one.value) || strings.TrimSpace(one.value) != one.value || one.name == "--id" && strings.Contains(one.value, ",") {
			return nil, badLinkValue(one.name + " has a character that it cannot have, or a space at its start or end.")
		}
	}
	if app.Page() == "" {
		return nil, badLinkValue("--page is no public address that starts with https:// and has no login.")
	}
	if problem := manifest.CheckLink(app); problem != "" {
		return nil, badLinkValue(problem)
	}

	release, busy := usePackageManagers(events.NewEmitter("", false), "")
	if busy != nil {
		return nil, busy
	}
	defer release()
	unlock, lockErr := lockMachineState()
	if lockErr != nil {
		return nil, lockErr
	}
	defer unlock()
	run := buildRunID("links")
	said, _ := linkInstaller(run).Recover() // a record that cannot be read stops the installation below
	row := linksHere().Row(app, true)
	if row.State != manifest.LinkCanInstall {
		message := "Nothing was installed. " + row.Message
		if row.State == manifest.LinkPresent {
			message = "Endstate has installed this app already. " + row.Message
		}
		return nil, linkNotUsable(&applinks.Failure{Reason: row.State, Message: message}, said)
	}
	did, err := installFromLink(app, run)
	if err != nil {
		return nil, linkNotUsable(err, said)
	}
	apps, err := linksHere().Apps()
	if err != nil || len(apps) == 0 {
		return nil, envelope.NewError(envelope.ErrInternalError, fmt.Sprintf("The app was installed, and its record cannot be read: %s.", applinks.InWords(cmp.Or(err, errors.New("the app is not in it")))))
	}
	added := apps[len(apps)-1]
	added.Message = fmt.Sprintf("Installed from %q. %s", row.Host, did)
	return &LinksResult{Apps: []applinks.App{added}, Warnings: unfinishedLinks(said)}, nil
}

func badLinkValue(message string) *envelope.Error {
	return envelope.NewError(envelope.ErrManifestValidationError, message+" Nothing was installed.").
		WithRemediation("Run '" + linksLine("--help") + "' to see what the command needs.")
}

// linkNotUsable is the error for a file that gives no app. said is what the command finished before.
func linkNotUsable(err error, said []string) *envelope.Error {
	failed := applinks.AsFailure(applinks.ReasonFailed, err)
	return envelope.NewError(envelope.ErrInstallFailed, strings.Join(append(said, failed.Message), " ")).
		WithDetail(failed.Detail())
}
