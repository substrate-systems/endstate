// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

// CommandWarning is a non-fatal, machine-readable command outcome. Driver and
// Ref are omitted when a warning does not belong to a specific package lane;
// ModuleID is omitted when it does not belong to a specific config module.
// An app shows Message word for word.
type CommandWarning struct {
	Code     string `json:"code"`
	Message  string `json:"message"`
	Driver   string `json:"driver,omitempty"`
	Source   string `json:"source,omitempty"`
	Ref      string `json:"ref,omitempty"`
	ModuleID string `json:"moduleId,omitempty"`
	// Path and Line are the place in the setup that the warning is about.
	Path string `json:"path,omitempty"`
	Line int    `json:"line,omitempty"`
	// Files is how many files of the module the warning is about. Path is the first of them.
	Files int `json:"files,omitempty"`
	// Target is the target of the restore item that the warning is about, as the item has it.
	Target string `json:"target,omitempty"`
	// TerminalHint names the option that changes the outcome. An app does not show it.
	TerminalHint string `json:"terminalHint,omitempty"`
	// UndoCommands take back the lasting right that the setup gives to the account. Each one
	// is a line for a terminal.
	UndoCommands []string `json:"undoCommands,omitempty"`
	// noRetry: the same command would end in the same way.
	noRetry bool
	// plain is what a person reads in a terminal when Message has the words of another program.
	plain string
}

func sameWarning(a, b CommandWarning) bool { return reflect.DeepEqual(a, b) }

func hasWarning(all []CommandWarning, w CommandWarning) bool {
	return slices.ContainsFunc(all, func(other CommandWarning) bool { return sameWarning(other, w) })
}

func possibleDuplicatePackageWarnings(routes []*routedDriverApp) []CommandWarning {
	type ownershipObservation struct {
		displayName string
		driverName  string
	}

	seen := make([]ownershipObservation, 0, len(routes))
	var warnings []CommandWarning
	for _, route := range routes {
		if route == nil || route.isManual {
			continue
		}
		displayName := strings.TrimSpace(route.app.DisplayName)
		if displayName == "" {
			continue
		}

		otherDriver := ""
		for _, earlier := range seen {
			if earlier.driverName != route.driverName && strings.EqualFold(earlier.displayName, displayName) {
				otherDriver = earlier.driverName
				break
			}
		}
		if otherDriver != "" {
			warnings = append(warnings, CommandWarning{
				Code:    "possible_duplicate",
				Message: fmt.Sprintf("%s is listed twice in the manifest: once for %s and once for %s. Endstate kept both entries and handles each one with its own package manager. If they are the same app, remove one entry so it is managed only once.", displayName, otherDriver, route.driverName),
				Driver:  route.driverName,
				Ref:     route.ref,
			})
		}
		seen = append(seen, ownershipObservation{displayName: displayName, driverName: route.driverName})
	}
	return warnings
}

// homeManagerCheckIncompleteWarning tells a preview reader that the collision
// check saw only part of the Home Manager targets. Apply builds the activation and
// lists every target it places, so apply is the complete check.
func homeManagerCheckIncompleteWarning() CommandWarning {
	return CommandWarning{
		Code:    "home_manager_collision_check_incomplete",
		Message: "Preview checked only some Home Manager targets. Run apply for the complete collision check.",
	}
}

// homeManagerNotEvaluated is the reason of the row, the reason in the result and the code
// of the warning when a dry run did not check a Home Manager configuration of the setup.
const homeManagerNotEvaluated = "home_manager_not_evaluated"

const homeManagerNotEvaluatedMessage = "Would activate home-manager configuration. The preview did not check it."

// WarningHistoryNotWritten says that a run installed something and could not write it down.
const WarningHistoryNotWritten = "provenance_write_failed"

func historyNotWritten() CommandWarning {
	return CommandWarning{Code: WarningHistoryNotWritten,
		Message: fmt.Sprintf("Endstate could not write the history of this run into %s, so it cannot undo its installs. Check that the disk has space and that you can write there.", provision.Dir())}
}

func homeManagerNotEvaluatedWarning() CommandWarning {
	return CommandWarning{
		Code:    homeManagerNotEvaluated,
		Message: "This setup brings its own Home Manager configuration. The preview did not evaluate it, because that can run code and contact other computers. So it did not check the configuration, nor the captured settings that Home Manager places. Read the configuration before you run apply.",
	}
}

// Warning codes of the one-time setup of Nix on Linux and of Chocolatey on Windows. The first two come before
// the setup, the others say how a consented setup ended.
const (
	WarningBackendSetupRequired      = "backend_setup_required"
	WarningBackendSetupManual        = "backend_setup_manual"
	WarningBackendSetupCancelled     = "backend_setup_cancelled"
	WarningBackendSetupNotAuthorized = "backend_setup_not_authorized"
	WarningBackendSetupBlocked       = "backend_setup_blocked"
	WarningBackendSetupFailed        = "backend_setup_failed"
)

func (c Consent) warn(b bootstrap.Backend, w CommandWarning) {
	if c.Warn != nil {
		w.Driver = string(b)
		c.Warn(w)
	}
}

// lastingRight tells a person before the setup what their account keeps after it, or "".
func lastingRight(setup bootstrap.Setup) string {
	if len(setup.Undo) == 0 {
		return ""
	}
	return " Your account also gets the lasting right to use the service that this sets up."
}

// setupRequiredWarning says that programs wait for a setup that this process can
// run, or that the person has to run in a terminal.
func setupRequiredWarning(programs int, setup bootstrap.Setup) CommandWarning {
	subject := "1 program needs"
	switch {
	case programs == 0:
		subject = "Some settings need"
	case programs > 1:
		subject = fmt.Sprintf("%d programs need", programs)
	}
	if setup.NeedsTerminal {
		return CommandWarning{
			Code:         WarningBackendSetupManual,
			UndoCommands: setup.Undo,
			Message: fmt.Sprintf("%s a setup that happens once on this computer and needs the administrator password.%s Run this command in a terminal, then try again: `%s`",
				subject, lastingRight(setup), setup.TerminalCommand),
		}
	}
	return CommandWarning{
		Code:         WarningBackendSetupRequired,
		UndoCommands: setup.Undo,
		Message:      subject + " a setup that happens once on this computer and needs the administrator password." + lastingRight(setup),
	}
}

// includeOutsideSetup is the code of the warning about files that an include brings from
// outside the folder of the setup.
const includeOutsideSetup = "include_outside_setup"

// outsideIncludes names in one warning the files of mf that do not come with the setup.
func outsideIncludes(mf *manifest.Manifest) []CommandWarning {
	files := mf.OutsideIncludes
	if len(files) == 0 {
		return nil
	}
	message := "This setup also uses a file from outside its folder: " + files[0] + ". What it holds counts as a part of the setup."
	if len(files) > 1 {
		message = "This setup also uses files from outside its folder: " + strings.Join(files, ", ") + ". What they hold counts as a part of the setup."
	}
	return []CommandWarning{{Code: includeOutsideSetup, Message: message}}
}

// outsideHomeFiles names in one warning the files for Home Manager that a save names and does not hold.
// Windows has no Home Manager.
func outsideHomeFiles(mf *manifest.Manifest, goos string) []CommandWarning {
	if mf == nil || len(mf.HomeOutside) == 0 || goos == modules.PlatformWindows {
		return nil
	}
	return []CommandWarning{{Code: WarningConfigNotCarried, Message: fmt.Sprintf(
		"These files for Home Manager are left out, because the save does not hold them: %s. To have them, put each file into the folder of the setup, name it with a path such as ./files/a.conf, and save the setup again.",
		namedEntries(mf.HomeOutside))}}
}

// namedEntries gives the target and the source of the first ten entries.
func namedEntries(entries []manifest.RestoreEntry) string {
	var names []string
	for n, entry := range entries {
		if n == 10 {
			names = append(names, fmt.Sprintf("%d more", len(entries)-n))
			break
		}
		names = append(names, fmt.Sprintf("%s (%s)", entry.Target, entry.Source))
	}
	return strings.Join(names, ", ")
}

// appsWait is the code of the warning about the apps that wait in a save.
const appsWait = "apps_wait"

// aboutTheSave are the warnings that a run gives about the save itself, whatever it does with it.
func aboutTheSave(mf *manifest.Manifest) []CommandWarning {
	return append(outsideIncludes(mf), waitingInSave(mf)...)
}

// waitingInSave names in one warning the apps that wait in mf. A save has such an app in no list: nobody
// could say whether it is an entry that the person left out. A run leaves it alone, and says so. The
// message says what the save holds and what the run did: each app that waits, and the entry that the
// save says it can be. It says nothing about a later save.
func waitingInSave(mf *manifest.Manifest) []CommandWarning {
	var names, pairs []string
	for _, waiting := range mf.WaitingApps {
		name := "an app that this version cannot read"
		if app, ok := waiting.Entry(); ok {
			name = cmp.Or(shownNameIn(app), app.ID)
			if entry := cmp.Or(shownName(waiting.MayBe.Ref, "", waiting.MayBe.Name), waiting.MayBe.Ref); entry != "" {
				pairs = append(pairs, name+" and "+entry+" may be the same program.")
			}
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil
	}
	message := "This save holds an app that waits, and this run leaves it alone: " + names[0] + "."
	if len(names) > 1 {
		message = "This save holds apps that wait, and this run leaves them alone: " + strings.Join(names, ", ") + "."
	}
	return []CommandWarning{{Code: appsWait, Message: strings.Join(append([]string{message}, pairs...), " ")}}
}

// setupFailure names how the setup behind err ended. An error without a name is
// a step or a verification that failed.
func setupFailure(err error) bootstrap.SetupFailure {
	var setupErr *bootstrap.SetupError
	if errors.As(err, &setupErr) {
		return setupErr.Failure
	}
	return bootstrap.SetupFailed
}

// setupFailedWarning says how a consented setup ended. Raw tool output stays in
// the error event.
func setupFailedWarning(programs int, failure bootstrap.SetupFailure, setup bootstrap.Setup) CommandWarning {
	skipped := "1 program was skipped"
	switch {
	case programs == 0:
		skipped = "the settings that need it were skipped"
	case programs > 1:
		skipped = fmt.Sprintf("%d programs were skipped", programs)
	}
	switch failure {
	case bootstrap.SetupCancelled:
		return CommandWarning{Code: WarningBackendSetupCancelled,
			Message: "The one-time setup was cancelled, so " + skipped + ". To finish it, apply again and enter the administrator password."}
	case bootstrap.SetupNotAuthorized:
		return CommandWarning{Code: WarningBackendSetupNotAuthorized,
			Message: fmt.Sprintf("The one-time setup did not get the administrator password, so %s. Apply again to enter it, or run this command in a terminal first: `%s`", skipped, setup.TerminalCommand)}
	case bootstrap.SetupBlocked:
		return CommandWarning{Code: WarningBackendSetupBlocked,
			Message: "A system update waits for a restart, so the one-time setup did not start and " + skipped + ". Restart to finish the update, then try again."}
	case bootstrap.SetupUpdateStored:
		return CommandWarning{Code: WarningBackendSetupBlocked,
			Message: "A downloaded system update waits, so the one-time setup did not start and " + skipped + ". Run `sudo dnf5 offline reboot` in a terminal to install the update, or `sudo dnf5 offline clean` to discard it, then try again."}
	case bootstrap.SetupSourcesUnavailable:
		return CommandWarning{Code: WarningBackendSetupFailed,
			Message: "The system's package repositories could not provide the one-time setup, so " + skipped + ". Check the internet connection and that the standard Fedora repositories are enabled, then try again."}
	case bootstrap.SetupUnsupported:
		return CommandWarning{Code: WarningBackendSetupFailed, noRetry: true,
			Message: "The one-time setup does not work with the SELinux of this system yet, so " + skipped + ". Trying again does not help. Until then, install these programs from the packages of your system. The setup left an unfinished installation behind. This command takes it away: `" + bootstrap.InstallerRemoval + "`"}
	case bootstrap.SetupAccountUnknown:
		return CommandWarning{Code: WarningBackendSetupFailed,
			Message: "The system gives no name for your account, so the one-time setup did not start and " + skipped + ". Sign in with an account that has a name on this system, then try again."}
	default:
		return CommandWarning{Code: WarningBackendSetupFailed,
			Message: fmt.Sprintf("The one-time setup did not finish, so %s. Run this command in a terminal to see the cause, then try again: `%s`", skipped, setup.TerminalCommand)}
	}
}
