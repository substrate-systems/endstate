// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
)

var _ driver.InstalledEnumerator = (*BrewDriver)(nil)

// ErrListIncomplete comes with the packages that brew named before it failed.
var ErrListIncomplete = errors.New("brew did not finish its list of packages")

// onRequest are the calls that name the formulae which the person asked for. An older
// Homebrew knows only the second one. It leaves out those that another formula needs too.
var onRequest = [][]string{{"list", "--installed-on-request", "--full-name"}, {"leaves", "--installed-on-request"}}

// EnumerateInstalled lists the brew packages to record in a captured manifest:
// the formulae that the person asked for and installed Casks (`brew list --cask`).
// Every other installed formula comes too, as a Dependency. Versions come from
// `brew list --versions` (formulae) and `brew list --cask --versions` (Casks),
// matched by name; a package with no exposed version is recorded with an empty
// Version rather than failing the capture.
//
// REAL-OUTPUT ANCHORS ARE ASSUMPTIONS (the winget lesson — see brew.go header):
//   - both calls of onRequest print one formula per line.
//   - `brew list --cask` prints one installed Cask token per line.
//   - both `--versions` variants follow the `<name> <version> ...` shape parsed
//     by parseVersions.
//
// These are validated ONLY by the real-macOS smoke; the hermetic tests lock the
// assumed shapes. A missing brew binary surfaces as ErrBrewNotAvailable so the
// caller treats it as backend-unavailable rather than per-package. When brew fails
// after it started, the packages that it named come with ErrListIncomplete.
func (b *BrewDriver) EnumerateInstalled() ([]driver.InstalledPackage, error) {
	var formulae, casks []string
	var formulaVersions, caskVersions map[string]string
	var incomplete, err, versionsErr error
	var calls sync.WaitGroup // these only read, and no one needs the answer of another
	calls.Go(func() {
		formulae, incomplete = b.listLines(onRequest[0]...)
		if len(formulae) == 0 && errors.Is(incomplete, ErrListIncomplete) {
			formulae, incomplete = b.listLines(onRequest[1]...)
		}
	})
	calls.Go(func() { casks, err = b.listLines("list", "--cask") })
	// Versions, best-effort: a non-fatal parse, keyed case-insensitively by name.
	calls.Go(func() { formulaVersions, versionsErr = b.listVersions(false) })
	calls.Go(func() { caskVersions, _ = b.listVersions(true) })
	calls.Wait()
	if incomplete != nil && !errors.Is(incomplete, ErrListIncomplete) {
		return nil, incomplete
	}
	if err != nil && !errors.Is(err, ErrListIncomplete) {
		return nil, err
	}
	incomplete = cmp.Or(incomplete, err, versionsErr)

	sort.Strings(formulae)
	sort.Strings(casks)
	apps := make([]driver.InstalledPackage, 0, len(formulae)+len(casks))
	for _, name := range formulae {
		// The versions have the name without its tap, and no two installed formulae share it.
		installed := strings.ToLower(name[strings.LastIndexByte(name, '/')+1:])
		apps = append(apps, driver.InstalledPackage{
			DisplayName: name,
			Ref:         name,
			Version:     formulaVersions[installed],
		})
		delete(formulaVersions, installed)
	}
	for _, name := range slices.Sorted(maps.Keys(formulaVersions)) {
		apps = append(apps, driver.InstalledPackage{DisplayName: name, Ref: name, Version: formulaVersions[name], Dependency: true})
	}
	for _, name := range casks {
		apps = append(apps, driver.InstalledPackage{
			DisplayName: name,
			Ref:         caskPrefix + name,
			Version:     caskVersions[strings.ToLower(name)],
		})
	}
	return apps, incomplete
}

// EnumerateInstalledWithin satisfies driver.TimedEnumerator.
func (b *BrewDriver) EnumerateInstalledWithin(ctx context.Context) ([]driver.InstalledPackage, error) {
	limited := *b
	limited.ExecCommand = query.Within(ctx, b.ExecCommand)
	return limited.EnumerateInstalled()
}

// listLines runs `brew <args...>` and returns the non-empty, trimmed stdout
// lines (each a package token). A missing brew binary surfaces as
// ErrBrewNotAvailable. A non-zero exit gives the lines that were printed, with
// ErrListIncomplete.
func (b *BrewDriver) listLines(args ...string) ([]string, error) {
	cmd := b.reads(args...)
	var stdout strings.Builder
	cmd.Stdout = &stdout

	var incomplete error
	if err := cmd.Run(); err != nil {
		var execErr *exec.Error
		if errors.As(err, &execErr) && execErr.Err == exec.ErrNotFound {
			return nil, ErrBrewNotAvailable
		}
		incomplete = ErrListIncomplete
	}

	var out []string
	for _, raw := range strings.Split(stdout.String(), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		// These calls print a bare token per line, but guard
		// against any trailing columns by taking the first field.
		out = append(out, strings.Fields(line)[0])
	}
	return out, incomplete
}

// reads makes a brew command that only reads, and that does not update Homebrew first.
func (b *BrewDriver) reads(args ...string) *exec.Cmd {
	cmd := b.ExecCommand("brew", args...)
	cmd.Env = append(cmd.Environ(), "HOMEBREW_NO_AUTO_UPDATE=1")
	return cmd
}
