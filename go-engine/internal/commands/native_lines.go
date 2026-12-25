// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver/dnf5"
	"github.com/Artexis10/endstate/go-engine/internal/driver/native"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// administratorEngine is an engine with the catalogue that it reads.
type administratorEngine struct{ program, root string }

// installedEngines are the copies that belong to the administrator: the one of the rpm and
// the deb of the desktop app, and the last one, which copyForAdministrator makes.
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

var plainWord = regexp.MustCompile(`^[A-Za-z0-9@%+=:,./_~-]+$`)

func shellWord(word string) string {
	if plainWord.MatchString(word) && !strings.HasPrefix(word, "~") {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

// nativeLine is the whole line that a person types to run native with args as the
// administrator. copies says that no engine on this computer belongs to the administrator,
// so the line first unpacks the latest release for the administrator. It never takes the
// catalogue of a home folder: any program of that person could have changed it.
func nativeLine(args ...string) (line string, copies bool) {
	engine := installedEngines[len(installedEngines)-1]
	copies = true
	for _, candidate := range append([]administratorEngine{runningEngine()}, installedEngines...) {
		if candidate.root != "" && administratorTrusts(candidate) {
			engine, copies = candidate, false
			break
		}
	}
	if copies {
		line = copyForAdministrator(engine.root) + " && "
	}
	// sudo keeps no ENDSTATE_ROOT, and may refuse one that is not behind env.
	words := append([]string{"sudo", "env", "ENDSTATE_ROOT=" + engine.root, engine.program, "native"}, args...)
	for i, word := range words {
		words[i] = shellWord(word)
	}
	return line + strings.Join(words, " "), copies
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

func copyForAdministrator(folder string) string {
	folder = shellWord(folder)
	return fmt.Sprintf("sudo install -d -m 755 %s && curl -fL https://github.com/substrate-systems/endstate/releases/latest/download/endstate-linux-%s.tar.gz | sudo tar -xz --no-same-owner -C %s",
		folder, runtime.GOARCH, folder)
}

// nativeRemediation says what to type when this call of native cannot go on.
func nativeRemediation(request []string) string {
	line, copies := nativeLine(append(request, "--dry-run")...)
	if copies {
		return "The administrator needs an engine and a catalogue that no other user can change. This line unpacks the latest release in " +
			installedEngines[len(installedEngines)-1].root + " and makes the preview: " + line
	}
	return "Make the preview as the administrator: " + line
}

// nativeApproval is the line after a preview. An approval is for the administrator's own
// preview, so an ordinary user gets the line for that one first. key is what missingKeyFn gives.
func nativeApproval(request []string, digest, key string) string {
	if !administratorFn() {
		line, _ := nativeLine(append(request, "--dry-run")...)
		return line
	}
	line, _ := nativeLine(append(request, "--approve", digest)...)
	if key != "" {
		line = "sudo rpmkeys --import " + shellWord(key) + " && " + line
	}
	return line
}

// missingKeyFn is the file with the distribution's own key when the RPM database has no key at
// all. DNF adds that key by itself. The engine does not: the person's line does.
var missingKeyFn = func(ctx context.Context, release distro.Release) string {
	arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	if release.Manager != distro.DNF || arch == "" || dnf5.HasKeys(ctx) {
		return ""
	}
	for _, folder := range []string{"/usr/share/pki/rpm-gpg", "/etc/pki/rpm-gpg"} {
		file := filepath.Join(folder, "RPM-GPG-KEY-"+release.ID+"-"+release.Version+"-"+arch)
		if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() {
			return file
		}
	}
	return ""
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
	line, copies := nativeLine("--ref", strings.Join(p.nativeRefs, ","), "--dry-run")
	p.nativeStep = "The administrator installs this system package. "
	if copies {
		p.nativeStep += "That needs an Endstate that no other user can change, so this line first unpacks the latest release in " +
			installedEngines[len(installedEngines)-1].root + ". It then"
	} else {
		p.nativeStep += "This line"
	}
	p.nativeStep += " shows what would be installed and gives the line that installs it: " + line
}

func (p *hostPlacement) nativeMessage(r modules.AppResolution) string {
	if p.nativeStep != "" && (p.nativeRefs == nil || slices.Contains(p.nativeRefs, r.Ref)) {
		return p.nativeStep
	}
	name := r.Ref
	if r.Native != nil {
		name = r.Native.Package
	}
	return "Endstate cannot install this system package. Install " + name + " with the package manager of the distribution"
}

// nativeAnswer is what native prints. The receipt holds only the nativeResult.
type nativeAnswer struct {
	nativeResult
	// NextCommand is the whole line for the next step: the approval, or the preview of the undo.
	NextCommand string `json:"nextCommand,omitempty"`
	key         string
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
		if a.key != "" {
			next = "This system has no key of the distribution yet. To add it and to install the packages, type:"
		}
		if !administratorFn() {
			next = "To go on, make the preview as the administrator. It gives the line that installs:"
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
	}
	return strings.TrimSuffix(b.String(), "\n")
}
