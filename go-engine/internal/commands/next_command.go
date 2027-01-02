// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/terminal"
)

// Every command of Endstate that a text prints with values of the run comes from this file:
// the options that the run had, changed only by the step that the sentence names. The test
// TestNoTextNamesACommandByHand finds the ones that do not.

// nextCommand is one command, for a line of a terminal.
type nextCommand struct {
	words []string
	goos  string
}

func newCommand(goos string, words ...string) *nextCommand { return &nextCommand{words, goos} }

// on adds the option name when it is set.
func (c *nextCommand) on(name string, set bool) *nextCommand {
	if set {
		c.words = append(c.words, name)
	}
	return c
}

// with adds the option name for each value that is there.
func (c *nextCommand) with(name string, values ...string) *nextCommand {
	for _, value := range values {
		switch {
		case value == "":
			continue
		case value == NoIDs: // the parser reads a list that names nothing in this form too
			value = ","
		}
		if strings.HasPrefix(value, "-") { // alone it would look like an option
			c.words = append(c.words, name+"="+value)
		} else {
			c.words = append(c.words, name, value)
		}
	}
	return c
}

// line is the command as a person types it. hidden says that FILE stands for a value.
func (c *nextCommand) line() (text string, hidden bool) {
	shown := make([]string, len(c.words))
	for i, word := range c.words {
		shown[i] = commandPath(word, c.goos)
		hidden = hidden || shown[i] == hiddenPath && word != hiddenPath
	}
	return "endstate " + strings.Join(shown, " "), hidden
}

// hiddenPath stands in a command for a value that does not show as it is, so that nobody can
// copy it. fileWord explains it.
const hiddenPath = "FILE"

// commandPath is path as one word of a command line on goos, where PowerShell and cmd have to
// read the same.
func commandPath(path, goos string) string {
	windows := goos == "windows"
	if terminal.Line(path) != path || path == "" {
		return hiddenPath
	}
	if !strings.ContainsFunc(path, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("/._-:@+,", c) || c == '\\' && windows) || c == ',' && windows
	}) && !(windows && path[0] == '@') {
		return path
	}
	if windows {
		// These change inside of the quotes, or end them.
		if strings.ContainsAny(path, "\"$`%\u201c\u201d\u201e") || strings.HasSuffix(path, `\`) {
			return hiddenPath
		}
		return `"` + path + `"`
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

// command writes the line of sentence and c.
func (p *page) command(sentence string, c *nextCommand) {
	text, hidden := c.line()
	p.line(sentence + ": " + text)
	p.hidden = p.hidden || hidden
}

// fileWord explains the word that commandPath puts in the place of a value.
func (p *page) fileWord() {
	if p.hidden {
		p.line(hiddenPath + " stands for a path or a name with a character that a terminal cannot show or would change.")
	}
}

func (f ApplyFlags) command(goos string) *nextCommand {
	return newCommand(goos, "apply").with("--manifest", f.Manifest).with("--choices", f.Choices).with("--only", f.Only).with("--install-added", f.InstallAdded).
		on("--enable-restore", f.EnableRestore).with("--restore-filter", f.RestoreFilter).with("--restore-target", f.RestoreTargets...).with("--export", f.Export).
		on("--prune", f.Prune).on("--repin", f.Repin).on("--confirm", f.Confirm).
		on("--bootstrap-backends", f.BootstrapBackends).on("--no-bootstrap", f.NoBootstrap).
		with("--expect-manifest-hash", f.ExpectManifestHash).on("--dry-run", f.DryRun).on("--show-left-out", f.ShowLeftOut).with("--events", f.Events)
}

// live is the run that a preview showed, or the one that is left to do after a live run. setup
// says that it first sets up the package manager.
func (f ApplyFlags) live(setup bool) ApplyFlags {
	f.DryRun, f.ShowLeftOut = false, false
	f.Confirm = f.Confirm || f.Prune || f.Repin
	f.BootstrapBackends = f.BootstrapBackends || setup && !f.NoBootstrap
	if f.RestoreFilter == NoIDs { // a live run takes no list that names nothing
		f.RestoreFilter, f.EnableRestore = "", false
	}
	return f
}

func (f ApplyFlags) restoring() ApplyFlags {
	f.EnableRestore = true
	return f
}

// converging also brings the versions of the setup.
func (f ApplyFlags) converging() ApplyFlags {
	f.Repin, f.Confirm = true, true
	return f
}

func (f ApplyFlags) check() VerifyFlags {
	return VerifyFlags{Manifest: f.Manifest, Choices: f.Choices, Only: f.Only, RestoreFilter: f.RestoreFilter, NoRestore: !f.EnableRestore, Events: f.Events}
}

func (f ApplyFlags) restore() RestoreFlags {
	return RestoreFlags{Manifest: f.Manifest, EnableRestore: true, Export: f.Export, RestoreTargets: f.RestoreTargets}
}

func (f RebuildFlags) command(goos string) *nextCommand {
	return newCommand(goos, "rebuild").with("--from", f.From).with("--choices", f.Choices).with("--only", f.Only).with("--install-added", f.InstallAdded).
		with("--restore-filter", f.RestoreFilter).with("--restore-target", f.RestoreTargets...).on("--no-restore", f.NoRestore).
		on("--confirm", f.Confirm).on("--bootstrap-backends", f.BootstrapBackends).on("--no-bootstrap", f.NoBootstrap).
		on("--dry-run", f.DryRun).with("--events", f.Events)
}

// live is as for ApplyFlags.
func (f RebuildFlags) live(setup bool) RebuildFlags {
	f.DryRun = false
	f.Confirm = f.Confirm || !f.NoRestore
	f.BootstrapBackends = f.BootstrapBackends || setup && !f.NoBootstrap
	return f
}

func (f RebuildFlags) restoring() RebuildFlags {
	f.NoRestore, f.Confirm = false, true
	return f
}

// packages is the apply that installs what the rebuild installs.
func (f RebuildFlags) packages() ApplyFlags {
	return ApplyFlags{Manifest: f.From, Choices: f.Choices, Only: f.Only, RestoreFilter: f.RestoreFilter,
		BootstrapBackends: f.BootstrapBackends, NoBootstrap: f.NoBootstrap, Events: f.Events}
}

func (f RebuildFlags) restore() RestoreFlags {
	return RestoreFlags{Manifest: f.From, EnableRestore: true, RestoreTargets: f.RestoreTargets}
}

func (f RestoreFlags) command(goos string) *nextCommand {
	return newCommand(goos, "restore").with("--manifest", f.Manifest).on("--enable-restore", f.EnableRestore).
		with("--restore-filter", f.RestoreFilter).with("--restore-target", f.RestoreTargets...).with("--export", f.Export).
		on("--dry-run", f.DryRun).with("--events", f.Events)
}

func (f RestoreFlags) live() RestoreFlags {
	f.DryRun, f.EnableRestore = false, true
	return f
}

func (f VerifyFlags) command(goos string) *nextCommand {
	return newCommand(goos, "verify").with("--manifest", f.Manifest).with("--choices", f.Choices).with("--only", f.Only).
		with("--restore-filter", f.RestoreFilter).on("--no-restore", f.NoRestore).with("--events", f.Events)
}

func (f VerifyFlags) plan() PlanFlags {
	return PlanFlags{Manifest: f.Manifest, Choices: f.Choices, Only: f.Only, RestoreFilter: f.RestoreFilter, Events: f.Events}
}

func (f PlanFlags) command(goos string) *nextCommand {
	return newCommand(goos, "plan").with("--manifest", f.Manifest).with("--choices", f.Choices).with("--only", f.Only).
		with("--restore-filter", f.RestoreFilter).on("--show-left-out", f.ShowLeftOut).with("--target", f.Target).with("--events", f.Events)
}

func (f PlanFlags) apply() ApplyFlags {
	return ApplyFlags{Manifest: f.Manifest, Choices: f.Choices, Only: f.Only, RestoreFilter: f.RestoreFilter, Events: f.Events}
}

func rollbackCommand(goos, run string) *nextCommand {
	return newCommand(goos, "rollback").with("--run-id", run).on("--enable-restore", true).on("--confirm", true)
}

func removalPreviewCommand(goos, app string) *nextCommand {
	return newCommand(goos, "rollback").with("--remove-apps", app).on("--dry-run", true)
}

// leftBehind has the command that writes what of the save does not come to this computer.
func (p *page) leftBehind(save, choices string) {
	home, err := os.UserHomeDir()
	if !p.stays || save == "" || err != nil {
		return
	}
	p.command("To get the settings that do not come, as ordinary files", newCommand(runtime.GOOS, "extract-settings").
		with("--from", save).with("--choices", choices).with("--out", freeFolder(filepath.Join(home, "Settings that stayed"))))
}

// freeFolder gives path, or path with the first number that nothing has yet.
func freeFolder(path string) string {
	free := path
	for i := 2; ; i++ {
		if _, err := os.Lstat(free); err != nil {
			return free
		}
		free = fmt.Sprintf("%s (%d)", path, i)
	}
}

func revertCommand(goos string) *nextCommand { return newCommand(goos, "revert") }

func nativePreviewCommand(goos, ref string) *nextCommand {
	return newCommand(goos, "native").with("--ref", ref).on("--dry-run", true)
}

// alone puts the real command into a remediation, which has it with a word for the setup.
func (f RestoreFlags) alone(remediation, module, goos string) (string, bool) {
	template := planner.RestoreAlone(module)
	if f.Manifest == "" || !strings.Contains(remediation, template) {
		return remediation, false
	}
	f = f.live()
	f.RestoreFilter = module
	command, hidden := f.command(goos).line()
	return strings.ReplaceAll(remediation, template, command), hidden
}

// lostHistory is what a run changed and its history does not have, so rollback cannot undo it.
type lostHistory struct {
	apps    map[string]bool // by historyKey
	removed bool            // what --prune removed
}

func historyKey(a ApplyAction) string { return a.Driver + "\x00" + derefRef(a.Ref) }

// added says that the run brought the app. An app that was there and changed its version stays.
func (a ApplyAction) added() bool {
	return (a.Status == driver.StatusInstalled || a.AddedOnFailure) && !a.WasPresent
}

// compareWithHistory asks the history itself what a rollback of run can undo.
func (r *ApplyResult) compareWithHistory(run string) {
	r.lost = lostHistory{apps: map[string]bool{}}
	all, err := provision.List()
	if err != nil {
		all = nil
	}
	recorded := func(a ApplyAction) bool {
		return slices.ContainsFunc(all, func(g *provision.Generation) bool {
			return g.RunID == run && (a.Driver == "" || a.Driver == g.Backend) && slices.Contains(g.AddedRefs, derefRef(a.Ref))
		})
	}
	for _, a := range r.Actions {
		if a.added() && !recorded(a) {
			r.lost.apps[historyKey(a)] = true
		}
	}
	r.lost.removed = len(r.Pruned) > 0 && !slices.ContainsFunc(all, func(g *provision.Generation) bool {
		return g.RunID == run && g.Native != "" && len(g.RemovedRefs) > 0
	})
}
