// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package chocolatey

import (
	"cmp"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
)

var (
	_ driver.Updater     = (*ChocolateyDriver)(nil)
	_ driver.StateReader = (*ChocolateyDriver)(nil)
)

var (
	errRefused = errors.New("the person did not give the administrator rights")
	errBlocked = errors.New("a rule of the organisation blocks the program")
)

// Installed implements driver.Updater. It reads the folder of Chocolatey and starts no program.
func (c *ChocolateyDriver) Installed(_ context.Context, ref string) ([]string, error) {
	folders, err := c.packages()
	for _, folder := range folders {
		if strings.EqualFold(folder, ref) {
			state, err := c.state(folder)
			return state.Versions, err
		}
	}
	return nil, err
}

// States implements driver.StateReader. A package whose description cannot be read has the
// version "": it is there, and nobody knows more.
func (c *ChocolateyDriver) States(context.Context) (map[string]driver.AppState, error) {
	folders, err := c.packages()
	if err != nil {
		return nil, err
	}
	states := make(map[string]driver.AppState, len(folders))
	for _, folder := range folders {
		state, err := c.state(folder)
		if err != nil {
			state.Versions = []string{""}
		}
		states[strings.ToLower(folder)] = state
	}
	return states, nil
}

// packages gives the folders in lib. Chocolatey counts only a folder with the archive of its package.
func (c *ChocolateyDriver) packages() ([]string, error) {
	if c.Folder == "" {
		return nil, cmp.Or(c.resolveErr, ErrChocolateyNotAvailable)
	}
	folders, err := os.ReadDir(filepath.Join(c.Folder, "lib"))
	if err != nil {
		return nil, fmt.Errorf("the packages of Chocolatey cannot be read: %w", err)
	}
	var names []string
	for _, folder := range folders {
		if info, err := os.Stat(filepath.Join(c.Folder, "lib", folder.Name(), folder.Name()+".nupkg")); err == nil && info.Mode().IsRegular() {
			names = append(names, folder.Name())
		}
	}
	return names, nil
}

// Summary is the line of an installed package that says what it is. Its maker wrote it.
func (c *ChocolateyDriver) Summary(ref string) string {
	if c.Folder == "" || !packageName.MatchString(ref) {
		return ""
	}
	var description struct {
		Summary string `xml:"metadata>summary"`
	}
	raw, err := os.ReadFile(filepath.Join(c.Folder, "lib", ref, ref+".nuspec"))
	if err != nil || xml.Unmarshal(raw, &description) != nil {
		return ""
	}
	return description.Summary
}

func (c *ChocolateyDriver) state(folder string) (driver.AppState, error) {
	var description struct {
		Version string `xml:"metadata>version"`
		Title   string `xml:"metadata>title"`
	}
	raw, err := os.ReadFile(filepath.Join(c.Folder, "lib", folder, folder+".nuspec"))
	if err == nil {
		err = xml.Unmarshal(raw, &description)
	}
	version := strings.TrimSpace(description.Version)
	if err == nil && version == "" {
		err = errors.New("it has no version")
	}
	if err != nil {
		return driver.AppState{}, fmt.Errorf("the description of a Chocolatey package cannot be read: %w", err)
	}
	return driver.AppState{Name: strings.TrimSpace(description.Title), Versions: []string{version}}, nil
}

// SameVersion says whether two texts are one version. Chocolatey writes 1.4 also as 1.4.0.
func SameVersion(a, b string) bool { return plainVersion(a) == plainVersion(b) }

// packageName is a name as Chocolatey allows it for a package, so no option and no path.
var packageName = regexp.MustCompile(`^[\p{L}\p{N}_][\p{L}\p{N}_.-]*$`)

// OnePackage says that a name stands for one package. Chocolatey takes a name with ";" for several,
// "all" for each one that is installed, and the name of a file for what is in the file.
func OnePackage(ref string) bool {
	switch strings.ToLower(filepath.Ext(ref)) {
	case ".config", ".nupkg", ".nuspec":
		return false
	}
	return packageName.MatchString(ref) && !strings.EqualFold(ref, "all")
}

// Update brings one package to exactly the version of the request. Only an administrator can do
// that, so Windows asks the person first, unless this process has the rights already.
func (c *ChocolateyDriver) Update(ctx context.Context, request driver.UpdateRequest) (driver.UpdateResult, error) {
	old := cmp.Or(request.Installed...)
	failed := func(reason string, err error) (driver.UpdateResult, error) {
		return driver.UpdateResult{Status: driver.StatusFailed, Reason: reason, Version: old}, err
	}
	switch {
	case !OnePackage(request.Ref):
		return failed(driver.ReasonUpdateFailed, fmt.Errorf("%q is not the name of one package", request.Ref))
	case request.Version == "":
		return driver.UpdateResult{Status: driver.StatusSkipped, Reason: driver.ReasonNewVersionUnknown, Version: old}, nil
	case c.resolveErr != nil:
		return failed(driver.ReasonNotAvailable, c.resolveErr)
	case c.pinned(request.Ref, old):
		return driver.UpdateResult{Status: driver.StatusSkipped, Reason: driver.ReasonHeldByManager, Version: old}, nil
	}
	// Without the third option, Chocolatey installs a package that is gone.
	args := []string{"upgrade", request.Ref, "--version", request.Version, "--skip-if-not-installed", "--yes", "--no-progress", "--limit-output"}
	code, err := c.change(request.Watch, args)
	if errors.Is(err, errRefused) {
		return driver.UpdateResult{Status: driver.StatusSkipped, Reason: driver.ReasonCancelledByUser, Version: old}, nil
	}
	if errors.Is(err, errBlocked) {
		return failed(driver.ReasonBlockedByPolicy, err)
	}
	if err != nil {
		return failed(driver.ReasonUpdateFailed, err)
	}
	now, err := c.Installed(context.WithoutCancel(ctx), request.Ref)
	if err != nil {
		old = ""
		return failed(driver.ReasonUpdateFailed, fmt.Errorf("the version after the update cannot be read: %w", err))
	}
	result := upgradeOutcome(code, request, now)
	if result.Version = cmp.Or(now...); result.Status == driver.StatusFailed {
		return result, fmt.Errorf("choco upgrade ended with exit code %d", code)
	}
	return result, nil
}

// administratorRights stands for the system in tests.
type administratorRights interface {
	have() bool
	run(watch driver.UpdateWatch, program string, args []string) (int, error)
}

// change runs choco to its end and returns its exit code. A program with other rights than this
// process gives no output, so the outcome never depends on it.
func (c *ChocolateyDriver) change(watch driver.UpdateWatch, args []string) (int, error) {
	program := cmp.Or(c.Executable, executable)
	rights := c.rights
	if rights == nil {
		rights = windowsRights{}
	}
	if rights.have() {
		_, code, err := query.Change(watch, c.ExecCommand(program, args...))
		return code, err
	}
	watch.Ask()
	return rights.run(watch, program, args)
}

func (c *ChocolateyDriver) pinned(ref, version string) bool {
	record := c.record(ref, version)
	if record == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(record, ".pin"))
	return err == nil
}

// Exit codes of Chocolatey itself (ApplicationParameters.cs), and those of an installer, which it
// passes on.
const (
	exitNothingToDo      = 2 // only with the feature useEnhancedExitCodes
	exitRestartFirst     = 350
	exitUserCancelled    = 1223
	exitInstallerStopped = 1602
	exitRestartToGoOn    = 1604 // only with the feature exitOnRebootDetected
	exitOtherInstaller   = 1618
)

func upgradeOutcome(code int, request driver.UpdateRequest, now []string) driver.UpdateResult {
	failed := func(reason string) driver.UpdateResult {
		return driver.UpdateResult{Status: driver.StatusFailed, Reason: reason}
	}
	skipped := func(reason string) driver.UpdateResult {
		return driver.UpdateResult{Status: driver.StatusSkipped, Reason: reason}
	}
	restart := rebootExit(code) || code == exitRestartToGoOn
	switch {
	case code == exitUserCancelled || code == exitInstallerStopped:
		return skipped(driver.ReasonInstallerClosed)
	case code == exitRestartFirst:
		return failed(driver.ReasonRebootRequired)
	case code == exitOtherInstaller:
		return failed(driver.ReasonInstallerBusy)
	case !restart && code != exitSuccess && code != exitNothingToDo && code != exitSoftwareNotInstalled && code != exitProductUninstalled:
		return failed(driver.ReasonUpdateFailed)
	case len(now) == 0:
		return skipped(driver.ReasonNotInstalled)
	case !slices.EqualFunc(now, request.Installed, SameVersion):
		return driver.UpdateResult{Status: driver.StatusUpdated, RebootRequired: restart}
	case SameVersion(now[0], request.Version):
		return driver.UpdateResult{Status: driver.StatusPresent, Reason: driver.ReasonAlreadyCurrent}
	}
	return failed(driver.ReasonVersionUnchanged)
}
