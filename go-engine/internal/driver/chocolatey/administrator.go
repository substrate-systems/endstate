// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package chocolatey

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

var _ driver.GroupChanger = (*ChocolateyDriver)(nil)

const (
	notInstalledRefused = "Not installed. Windows asked for an administrator's permission and did not get it."
	notRemovedRefused   = "Not removed. Windows asked for an administrator's permission and did not get it."
	changeBlocked       = "A rule of the organisation does not let Chocolatey start as an administrator."
)

// namesInOneCall is how many characters of names one command line takes. The shell of Windows, which
// opens the permission window, cuts a command line of more than about 2000.
const namesInOneCall = 1500

// changed is the end of one start of Chocolatey. With group its code is of several packages.
type changed struct {
	code  int
	group bool
}

// Together implements driver.GroupChanger. A process with administrator rights asks nobody, so there
// each package keeps its own call.
func (c *ChocolateyDriver) Together(refs []string) {
	c.together = nil
	for _, ref := range refs {
		if OnePackage(ref) && !containsFold(c.together, ref) {
			c.together = append(c.together, ref)
		}
	}
}

func containsFold(refs []string, ref string) bool {
	return slices.ContainsFunc(refs, func(other string) bool { return strings.EqualFold(other, ref) })
}

func (c *ChocolateyDriver) isAdministrator() bool {
	if c.rights == nil {
		return windowsRights{}.have()
	}
	return c.rights.have()
}

// changeAsAdministrator runs one action of Chocolatey for ref, and for the packages of Together with it,
// when Windows has to ask the person first. An answer that is no yes counts for the rest of the run.
func (c *ChocolateyDriver) changeAsAdministrator(watch driver.UpdateWatch, action, ref string, options ...string) (changed, error) {
	key := strings.ToLower(ref)
	if done, ok := c.changed[key]; ok {
		delete(c.changed, key)
		return done, nil
	}
	if c.refused != nil {
		return changed{}, c.refused
	}
	refs := []string{ref}
	if len(options) == 0 && containsFold(c.together, ref) {
		length := len(ref)
		c.together = slices.DeleteFunc(c.together, func(other string) bool {
			if strings.EqualFold(other, ref) {
				return true
			}
			if length+1+len(other) > namesInOneCall {
				return false
			}
			refs, length = append(refs, other), length+1+len(other)
			return true
		})
	}
	args := slices.Concat([]string{action}, refs, []string{"--yes", "--no-progress", "--limit-output"}, options)
	code, err := c.change(watch, args)
	if errors.Is(err, errRefused) || errors.Is(err, errBlocked) {
		c.refused = err
	}
	if err != nil {
		return changed{}, err
	}
	done := changed{code: code, group: len(refs) > 1}
	if c.changed == nil {
		c.changed = map[string]changed{}
	}
	for _, other := range refs[1:] {
		c.changed[strings.ToLower(other)] = done
	}
	return done, nil
}

// installAsAdministrator reads the outcome from the records of Chocolatey: the program gives no output,
// and one exit code can stand for several packages.
func (c *ChocolateyDriver) installAsAdministrator(action, ref, version string, options []string) (*driver.InstallResult, error) {
	done, err := c.changeAsAdministrator(driver.UpdateWatch{}, action, ref, options...)
	switch {
	case errors.Is(err, errRefused):
		return &driver.InstallResult{Status: driver.StatusFailed, Reason: driver.ReasonCancelledByUser, Message: notInstalledRefused}, nil
	case errors.Is(err, errBlocked):
		return &driver.InstallResult{Status: driver.StatusFailed, Reason: driver.ReasonInstallFailed, Message: changeBlocked}, nil
	case err != nil:
		return nil, err
	}
	now, err := c.Installed(context.Background(), ref)
	if err != nil {
		return nil, fmt.Errorf("the result of the installation cannot be read: %w", err)
	}
	isThere := len(now) > 0 && (version == "" || SameVersion(now[0], version))
	if isThere && done.group && !successfulExit(done.code) {
		done.code = exitSuccess // the code is of another package
	}
	result := classifyInstallResult(commandResult{exitCode: done.code}, version)
	if !isThere && result.Status == driver.StatusInstalled {
		return &driver.InstallResult{Status: driver.StatusFailed, Reason: driver.ReasonInstallFailed,
			Message: "Chocolatey reported no error, and the package is not there"}, nil
	}
	return result, nil
}

func (c *ChocolateyDriver) uninstallAsAdministrator(ref string, watch driver.UpdateWatch) (*driver.UninstallResult, error) {
	now, err := c.Installed(context.Background(), ref)
	if err != nil {
		return nil, err
	}
	_, isDone := c.changed[strings.ToLower(ref)]
	if len(now) == 0 && !isDone {
		return &driver.UninstallResult{Status: driver.StatusAbsent, Message: "Package was not installed"}, nil
	}
	done, err := c.changeAsAdministrator(watch, "uninstall", ref)
	switch {
	case errors.Is(err, errRefused):
		return &driver.UninstallResult{Status: driver.StatusFailed, Message: notRemovedRefused, Refused: true}, nil
	case errors.Is(err, errBlocked):
		return &driver.UninstallResult{Status: driver.StatusFailed, Message: changeBlocked}, nil
	case err != nil:
		return nil, err
	}
	if now, err = c.Installed(context.Background(), ref); err != nil {
		return nil, fmt.Errorf("the result of the removal cannot be read: %w", err)
	}
	if len(now) == 0 {
		return &driver.UninstallResult{Status: driver.StatusUninstalled, Message: "Uninstalled successfully"}, nil
	}
	return &driver.UninstallResult{Status: driver.StatusFailed, Message: fmt.Sprintf("chocolatey exited with code %d", done.code)}, nil
}
