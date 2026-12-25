// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver/dnf5"
	"github.com/Artexis10/endstate/go-engine/internal/driver/native"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// administratorEngine is an engine with the catalogue that it reads.
type administratorEngine struct{ program, root string }

// installedEngines are the copies that belong to the administrator: the one of the rpm and
// the deb of the desktop app, and the one that the readme says how to make.
var installedEngines = []administratorEngine{
	{"/usr/bin/endstate-engine", "/usr/lib/Endstate/engine"},
	{"/opt/endstate/endstate", "/opt/endstate"},
}

// administratorTrusts asks what native itself asks before it changes packages.
var administratorTrusts = func(e administratorEngine) bool {
	return native.CheckExecutable(e.program) == nil && native.CheckCatalog(e.root) == nil
}

// administratorFn decides only which line comes next, never what native may do.
var administratorFn = func() bool { return os.Geteuid() == 0 }

// administratorCopy is what a person needs before there is any line to type. The engine prints
// no download for the administrator: the readme has the steps, which check the archive first.
const administratorCopy = "That needs a copy of Endstate that belongs to the administrator and that no other user can change. " +
	"How to install one: https://github.com/substrate-systems/endstate#system-packages-on-linux"

var plainWord = regexp.MustCompile(`^[A-Za-z0-9@%+=:,./_~-]+$`)

func shellWord(word string) string {
	if plainWord.MatchString(word) && !strings.HasPrefix(word, "~") {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

// nativeLine is the whole line that a person types to run native with args as the
// administrator. It is empty when no engine on this computer belongs to the administrator. It
// never takes the catalogue of a home folder: any program of that person could have changed it.
func nativeLine(args ...string) string {
	for _, engine := range append([]administratorEngine{runningEngine()}, installedEngines...) {
		if engine.root == "" || !administratorTrusts(engine) {
			continue
		}
		// sudo keeps no ENDSTATE_ROOT, and may refuse one that is not behind env.
		words := append([]string{"sudo", "env", "ENDSTATE_ROOT=" + engine.root, engine.program, "native"}, args...)
		for i, word := range words {
			words[i] = shellWord(word)
		}
		return strings.Join(words, " ")
	}
	return ""
}

func runningEngine() administratorEngine {
	program, err := os.Executable()
	if err == nil {
		program, err = filepath.EvalSymlinks(program)
	}
	if err != nil {
		return administratorEngine{}
	}
	return administratorEngine{program, resolveRepoRootFn()}
}

// nativeRemediation says what to type when this call of native cannot go on.
func nativeRemediation(request []string) string {
	if line := nativeLine(append(request, "--dry-run")...); line != "" {
		return "Make the preview as the administrator: " + line
	}
	return administratorCopy
}

// nativeUpdateFirst says how to update and then make the preview again. The package manager
// itself downloads the update, with the signature checks that its settings ask for.
func nativeUpdateFirst(manager distro.Manager, needs *native.UpdateFirst, request []string) string {
	line := "sudo dnf upgrade --refresh"
	if manager == distro.APT {
		line = "sudo apt update"
		if needs.Missing == nil {
			// "apt upgrade" holds back packages, for example while Ubuntu gives out an update in
			// steps. Then the same preview would ask for the same update again.
			line += " && sudo apt install --only-upgrade"
			for _, name := range needs.Packages {
				line += " " + shellWord(name)
			}
		}
	}
	preview := nativeLine(append(request, "--dry-run")...)
	if preview == "" {
		return "The administrator updates first: " + line + "\nThen the administrator makes the preview. " + administratorCopy
	}
	return "Update first, then make the preview again: " + line + " && " + preview
}

// nativeNotFound names the refs whose packages no repository has, and gives the line for the
// others. names are the packages of a ref on this distribution.
func nativeNotFound(code envelope.ErrorCode, missing *native.NotFound, refs string, names func(ref string) []string) *envelope.Error {
	named := &native.NotFound{}
	var left []string
	for _, ref := range strings.Split(refs, ",") {
		gone := false
		for _, name := range names(ref) {
			if !slices.Contains(missing.Packages, name) {
				continue
			}
			gone = true
			if name != ref {
				name += " (for " + ref + ")"
			}
			named.Packages = append(named.Packages, name)
		}
		if !gone {
			left = append(left, ref)
		}
	}
	if len(named.Packages) == 0 { // a package that no ref of the request explains
		named.Packages, left = missing.Packages, nil
	}
	message := named.Error()
	if missing.Said != nil {
		message += ". " + missing.Said.Error()
	}
	failed := envelope.NewError(code, message)
	if len(left) == 0 {
		return failed.WithRemediation("Add a repository that has it, or install the program in another way.")
	}
	line := nativeLine("--ref", strings.Join(left, ","), "--dry-run")
	if line == "" {
		return failed.WithRemediation("The administrator can install the others without it. " + administratorCopy)
	}
	return failed.WithRemediation("Leave it out. The preview of the others: " + line)
}

// missingKeys are the signing keys that the packages need and that the RPM database does not
// have. file is the distribution's own key file, when it has all of them.
type missingKeys struct {
	ids  []string
	file string
}

func (k missingKeys) String() string {
	return "The packages are signed with a key that this system does not have: " + strings.Join(k.ids, ", ")
}

// nativeApproval is the line after a preview. An approval is for the administrator's own
// preview, so an ordinary user gets the line for that one first. Without a file for a missing
// key there is no line, because DNF5 would refuse the packages.
func nativeApproval(request []string, digest string, keys missingKeys) string {
	if !administratorFn() {
		return nativeLine(append(request, "--dry-run")...)
	}
	line := nativeLine(append(request, "--approve", digest)...)
	if line == "" || len(keys.ids) == 0 {
		return line
	}
	if keys.file == "" {
		return ""
	}
	return "sudo rpmkeys --import " + shellWord(keys.file) + " && " + line
}

// distributionKeysFn are the files with the distribution's own key. DNF adds that key by
// itself. The engine does not: the person's line does, and only from a file that a package of
// the system brought.
var distributionKeysFn = func(ctx context.Context, release distro.Release) []string {
	arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	var files []string
	for _, folder := range []string{"/usr/share/pki/rpm-gpg", "/etc/pki/rpm-gpg"} {
		file := filepath.Join(folder, "RPM-GPG-KEY-"+release.ID+"-"+release.Version+"-"+arch)
		if dnf5.FromPackage(ctx, file) {
			files = append(files, file)
		}
	}
	return files
}

func findMissingKeys(ctx context.Context, tx *native.Transaction, release distro.Release) (keys missingKeys, err error) {
	if tx.MissingKeys == nil {
		return keys, nil
	}
	keys.ids, keys.file, err = tx.MissingKeys(ctx, distributionKeysFn(ctx, release))
	return keys, err
}

// planNativeStep puts each package that waits for the administrator in one line. A ref that
// native refuses stays out, because it would stop the whole line.
func (p *hostPlacement) planNativeStep(ask bool, catalog map[string]*modules.Module, prefs modules.Preferences) {
	var waiting []string
	for _, r := range p.skipped {
		if r.Reason == "native_preview_required" && !slices.Contains(waiting, r.Ref) {
			waiting = append(waiting, r.Ref)
		}
	}
	if len(waiting) == 0 {
		return
	}
	if !ask {
		p.nativeStep = "The administrator installs this system package in a separate step. A plan that is made on that computer gives the line to type"
		return
	}
	release, releaseErr := hostReleaseFn()
	data, dataErr := modules.LoadNative(resolveRepoRootFn())
	if releaseErr != nil || dataErr != nil {
		return
	}
	accepted := nativeRefs(catalog, data, prefs, release)
	p.nativeRefs = slices.DeleteFunc(waiting, func(ref string) bool { return !accepted[ref] })
	if len(p.nativeRefs) == 0 {
		return
	}
	line := nativeLine("--ref", strings.Join(p.nativeRefs, ","), "--dry-run")
	if line == "" {
		p.nativeStep = "The administrator installs this system package. " + administratorCopy + " Then make this plan again. It gives the line to type"
		return
	}
	p.nativeStep = "The administrator installs this system package. This line shows what would be installed and gives the line that installs it: " + line
}

func (p *hostPlacement) nativeMessage(r modules.AppResolution) string {
	if p.nativeStep != "" && (p.nativeRefs == nil || slices.Contains(p.nativeRefs, r.Ref)) {
		return p.nativeStep
	}
	name := r.Ref
	if r.Native != nil {
		name = strings.Join(r.Native.Names(), ", ")
	}
	return "Endstate cannot install this system package. Install " + name + " with the package manager of the distribution"
}

// nativeAnswer is what native prints. The receipt holds only the nativeResult.
type nativeAnswer struct {
	nativeResult
	// NextCommand is the whole line for the next step: the approval, or the preview of the undo.
	NextCommand string `json:"nextCommand,omitempty"`
	// MissingKeys are the signing keys that the system needs before this installation.
	MissingKeys []string `json:"missingKeys,omitempty"`
}

// String is the answer for a person, who ends with the line to copy.
func (a nativeAnswer) String() string {
	var b strings.Builder
	next := ""
	switch {
	case a.Status == "installed":
		b.WriteString("Installed as " + a.StateRunID + ":\n")
		next = "To see what an undo removes, type:"
	case a.Status == "undone":
		b.WriteString("Removed:\n")
	case a.Undo:
		b.WriteString("The undo would remove these packages. No package has changed yet:\n")
		next = "To remove them, type:"
	default:
		b.WriteString("These packages would be installed. No package has changed yet:\n")
		next = "To install them, type:"
		if len(a.MissingKeys) > 0 {
			next = missingKeys{ids: a.MissingKeys}.String() + ".\n"
			if a.NextCommand != "" {
				next += "To add the key that the distribution brought and to install the packages, type:"
			} else {
				next += "No package of the distribution brought it. Add it as the source of the packages says, then make this preview again."
			}
		}
		if !administratorFn() {
			next = "To go on, make the preview as the administrator. It gives the line that installs:"
			if a.NextCommand == "" {
				next = "To go on, the administrator makes this preview. " + administratorCopy
			}
		}
	}
	for _, effect := range a.Effects {
		b.WriteString("  " + effect.NEVRA + effect.Deb)
		if effect.Action == "Install" {
			if effect.Reason != "User" {
				b.WriteString(", which the others need")
			}
			b.WriteString(", from " + effect.Repository)
		}
		b.WriteString("\n")
	}
	if a.NextCommand != "" {
		b.WriteString("\n" + next + "\n\n  " + a.NextCommand + "\n")
	} else if a.Status == "preview" {
		b.WriteString("\n" + next + "\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}
