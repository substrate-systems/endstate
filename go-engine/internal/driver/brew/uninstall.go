// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/macpassword"
)

// compile-time assertion: the brew driver implements driver.Uninstaller, so the
// rollback command can discover best-effort rollback by type-assertion.
var _ driver.Uninstaller = (*BrewDriver)(nil)

// noPackageFoundPattern matches brew output indicating nothing matched the
// uninstall request. ASSUMPTION (see brew.go header #4): `brew uninstall` of an
// absent package exits non-zero with one of these substrings; this output match
// is the primary "absent" signal because the exit code alone is ambiguous (any
// failure is non-zero). The phrasings below are assumed and MUST be confirmed on
// real macOS.
var noPackageFoundPattern = regexp.MustCompile(`(?i)(no such keg|not installed|no available formula|no installed keg|no cask(s)? found|is not installed)`)

// Uninstall removes the package identified by ref via brew, satisfying
// driver.Uninstaller. It is NON-DESTRUCTIVE: it never passes `--zap` (which
// would also remove app data/config), honoring Endstate's non-destructive
// defaults.
//
// The command spawned is:
//
//	brew uninstall <name>            (formula)
//	brew uninstall --cask <name>     (cask)
//
// Exit/output semantics:
//   - 0                                    → StatusUninstalled
//   - already-absent output substring      → StatusAbsent (no-op)
//   - other non-zero                       → StatusFailed
//
// Homebrew removes the package of this name from any tap. So the installed one stays, with StatusLeft, when it is
// from another tap than the one of ref, which is Homebrew's own for a ref without a tap, or when Homebrew does not
// name its tap. When Homebrew does not answer, the uninstall has failed, and a later one can do it.
//
// A former name and an alias mean the package that Homebrew has for them today, see find. The tap must be the one of
// that package, and it goes by its name of today.
//
// If the brew binary is not found, Uninstall returns (nil, ErrBrewNotAvailable).
func (b *BrewDriver) Uninstall(ref string) (*driver.UninstallResult, error) {
	name, isCask := parseRef(ref)
	one, err := b.findOne(name, isCask)
	if err != nil {
		return nil, err
	}
	switch {
	case !one.there && one.unsure:
		return &driver.UninstallResult{Status: driver.StatusFailed, Message: ErrNoAnswer.Error()}, nil
	case one.err != nil, one.there && one.listErr != nil:
		return &driver.UninstallResult{Status: driver.StatusFailed, Message: cmp.Or(one.err, one.listErr).Error()}, nil
	case !one.there:
		return &driver.UninstallResult{Status: driver.StatusAbsent, Message: "Package was not installed"}, nil
	case one.name == "":
		return &driver.UninstallResult{Status: driver.StatusLeft, Message: "Homebrew does not say which tap the installed one is from."}, nil
	case one.isFrom(one.means, isCask):
		name = one.name // ref can have a former one
	case withTap(one.name):
		return &driver.UninstallResult{Status: driver.StatusLeft, Message: fmt.Sprintf("The installed one is %s, from another tap.", one.name)}, nil
	default:
		return &driver.UninstallResult{Status: driver.StatusLeft, Message: "The installed one is from Homebrew's own tap."}, nil
	}

	args := []string{"uninstall"}
	if isCask {
		args = append(args, "--cask")
	}
	args = append(args, name)

	cmd := b.ExecCommand("brew", args...)
	window := b.passwordWindow(macpassword.Remove, name, isCask, false)
	window.Give(cmd)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := driver.RunToEnd(cmd)
	refused, _ := window.End()

	// Detect missing binary before inspecting exit code.
	if runErr != nil {
		var execErr *exec.Error
		if errors.As(runErr, &execErr) && execErr.Err == exec.ErrNotFound {
			return nil, ErrBrewNotAvailable
		}
	}

	combined := stdout.String() + stderr.String()

	exitCode := 0
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			// Process did not exit normally (e.g. killed); treat as failure.
			return &driver.UninstallResult{
				Status:  driver.StatusFailed,
				Message: fmt.Sprintf("brew did not exit normally: %v", runErr),
			}, nil
		}
	}

	switch {
	case exitCode == 0:
		// A step that Homebrew can leave out does not stop it, so Refused can come with a removed app.
		return &driver.UninstallResult{
			Status:  driver.StatusUninstalled,
			Message: "Uninstalled successfully",
			Refused: refused || macpassword.Missed(combined),
		}, nil

	case noPackageFoundPattern.MatchString(combined):
		// Already not installed — a successful no-op for rollback idempotency.
		return &driver.UninstallResult{
			Status:  driver.StatusAbsent,
			Message: "Package was not installed",
		}, nil

	case strings.Contains(combined, noAppPermission):
		return &driver.UninstallResult{Status: driver.StatusFailed, Message: "macOS did not let Endstate remove the app. " +
			"Allow Endstate in System Settings, Privacy & Security, App Management, then try again."}, nil

	case refused:
		return &driver.UninstallResult{Status: driver.StatusFailed, Message: "Not removed. " + passwordNotGiven, Refused: true}, nil

	case macpassword.Missed(combined):
		return &driver.UninstallResult{Status: driver.StatusFailed, Message: "Not removed. " + passwordNotRight, Refused: true}, nil

	default:
		return &driver.UninstallResult{
			Status:  driver.StatusFailed,
			Message: fmt.Sprintf("brew exited with code %d", exitCode),
		}, nil
	}
}
