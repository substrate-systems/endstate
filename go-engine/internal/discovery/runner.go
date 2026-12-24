// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package discovery

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
)

// MaxCommandOutputBytes is the absolute ceiling for one adapter command. Each
// declaration normally chooses a smaller source-specific bound.
const MaxCommandOutputBytes = 4 << 20

// ErrNotAvailable marks a command/database absent from this host. It is not a
// source failure and discovery continues without attempting installation.
var ErrNotAvailable = errors.New("discovery source is not available")

// ErrEmptyList is a list without any package from a source that certainly has one, such as the
// packages that a person installed on a distribution. The source was not read.
var ErrEmptyList = errors.New("the list has no package")

// ErrIncomplete is a list from a command that succeeded and named an error all the same, such as a
// damaged record of one package. The rest of the list is right.
var ErrIncomplete = errors.New("the list can lack a package")

var forbiddenShells = map[string]struct{}{
	"sh": {}, "bash": {}, "dash": {}, "zsh": {}, "fish": {},
	"cmd": {}, "cmd.exe": {}, "powershell": {}, "powershell.exe": {}, "pwsh": {}, "pwsh.exe": {},
}

// Command is an argv-only, bounded, read-only inventory invocation. Adapters
// own its fixed Path/Args; user input is never concatenated into a shell string.
type Command struct {
	Path           string
	Args           []string
	MaxOutputBytes int
	// NamesErrors is for a program that skips what it cannot read, says so in a line "error: ...", and
	// succeeds. Run then returns the output together with ErrIncomplete.
	NamesErrors bool
}

// errorLine is how rpm and pacman start such a line. Only the plain language is known.
var errorLine = regexp.MustCompile(`(?m)^error: `)

// Validate rejects declarations that could evaluate a shell or retain
// unbounded output.
func (command Command) Validate() error {
	path := strings.TrimSpace(command.Path)
	if path == "" || path != command.Path || strings.ContainsRune(path, '\x00') {
		return fmt.Errorf("inventory command path is empty or invalid")
	}
	if _, forbidden := forbiddenShells[strings.ToLower(filepath.Base(path))]; forbidden {
		return fmt.Errorf("inventory command %q is a shell", command.Path)
	}
	if command.MaxOutputBytes <= 0 || command.MaxOutputBytes > MaxCommandOutputBytes {
		return fmt.Errorf("inventory command output bound %d is outside 1..%d", command.MaxOutputBytes, MaxCommandOutputBytes)
	}
	for _, arg := range command.Args {
		if strings.ContainsRune(arg, '\x00') {
			return fmt.Errorf("inventory command argument contains NUL")
		}
	}
	return nil
}

// CommandRunner executes one validated inventory declaration.
type CommandRunner interface {
	Run(context.Context, Command) ([]byte, error)
}

// nixCommand is the declared Path of an inventory that asks Nix.
const nixCommand = "nix"

// ExecRunner is the production argv-only runner.
type ExecRunner struct{}

// OutputLimitError reports that normalized parsing must not proceed because a
// source exceeded its reviewed output bound.
type OutputLimitError struct {
	Path  string
	Limit int
}

func (err *OutputLimitError) Error() string {
	return fmt.Sprintf("inventory source %q exceeded its %d-byte output bound", err.Path, err.Limit)
}

// CommandError reports a bounded command failure without retaining raw output
// in discovery results.
type CommandError struct {
	Path     string
	ExitCode int
}

func (err *CommandError) Error() string {
	return fmt.Sprintf("inventory source %q exited with code %d", err.Path, err.ExitCode)
}

// Run executes a command without a shell and without a terminal. Both stdout and
// stderr are memory-bounded; only stdout is returned to an adapter parser.
func (ExecRunner) Run(ctx context.Context, command Command) ([]byte, error) {
	if err := command.Validate(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name := command.Path
	if name == nixCommand {
		// The engine's own finder also knows the fixed places. A systemd user unit
		// has no Nix on its PATH.
		if name = bootstrap.NixBinary(); name == "" {
			return nil, ErrNotAvailable
		}
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return nil, ErrNotAvailable
	}
	stdout := &query.Buffer{Max: command.MaxOutputBytes}
	stderr := &query.Buffer{Max: command.MaxOutputBytes}
	cmd := query.Within(ctx, exec.Command)(path, command.Args...)
	if command.NamesErrors {
		cmd.Env = append(cmd.Environ(), "LC_ALL=C.UTF-8")
	}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	runErr := cmd.Run()
	if stdout.Cut || stderr.Cut {
		return nil, &OutputLimitError{Path: command.Path, Limit: command.MaxOutputBytes}
	}
	if runErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			return nil, &CommandError{Path: command.Path, ExitCode: exitErr.ExitCode()}
		}
		if errors.Is(runErr, exec.ErrNotFound) {
			return nil, ErrNotAvailable
		}
		return nil, fmt.Errorf("run inventory source %q: %w", command.Path, runErr)
	}
	if command.NamesErrors && errorLine.Match(stderr.Bytes()) {
		return stdout.Bytes(), ErrIncomplete
	}
	return stdout.Bytes(), nil
}
