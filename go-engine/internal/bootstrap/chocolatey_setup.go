// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bootstrap

import (
	"bytes"
	"errors"
	"io"
	"os/exec"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/driver/winget"
)

// chocolateyInstall installs the package of Chocolatey from the catalogue of WinGet. WinGet checks the
// installer against the hash in the catalogue, and the installer brings all that it installs.
// Without --silent, WinGet starts it with /passive. With /quiet, Windows shows no permission window, and an
// installer for the whole computer then fails.
var chocolateyInstall = []string{"winget", "install", "--id", "Chocolatey.Chocolatey", "--exact", "--source", "winget",
	"--accept-source-agreements", "--accept-package-agreements"}

// chocolateySetup describes the setup on this computer. An installed Chocolatey belongs to the person, also
// one that does not answer, so nothing is installed over it.
func chocolateySetup() Setup {
	command := InstallerCommand(BackendChocolatey)
	setup := Setup{Command: command, TerminalCommand: command}
	if resolveBin(BackendChocolatey) != "" {
		setup.Failure = SetupFoundBroken
	} else if _, err := exec.LookPath(chocolateyInstall[0]); err != nil {
		setup.Failure = SetupNoWinget
	}
	return setup
}

// installChocolatey returns nil when Chocolatey answers afterwards, whatever WinGet says: its catalogue names
// a failed installer "already installed", and WinGet ends with an error when a restart is due.
func installChocolatey(stdin io.Reader, stdout, stderr io.Writer) error {
	var said bytes.Buffer
	cmd := exec.Command(chocolateyInstall[0], chocolateyInstall[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, io.MultiWriter(stdout, &said), stderr
	err := runInstallerCommandFn(cmd)
	if err == nil {
		return nil // Provision looks for Chocolatey next
	}
	if works, _ := realVerify(BackendChocolatey); works {
		return nil
	}
	code := -1
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	}
	failure := SetupFailed
	switch {
	case winget.CancelledByUser(code, said.String()):
		failure = SetupCancelled
	case winget.BlockedByPolicy(code, said.String()):
		failure = SetupNotAuthorized
	}
	return &SetupError{Failure: failure, Err: err}
}

func chocolateyCommand() string { return strings.Join(chocolateyInstall, " ") }
