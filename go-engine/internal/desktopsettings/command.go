// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package desktopsettings

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Output is one finished command. Stderr is bounded and only explains failures.
type Output struct {
	Stdout   []byte
	Stderr   string
	ExitCode int
}

const maxStderrBytes = 2 << 10

// boundedBuffer keeps the first max bytes and drops the rest without failing
// the child's write, so a chatty command cannot block or exhaust memory.
type boundedBuffer struct {
	data     bytes.Buffer
	max      int
	overflow bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if room := b.max - b.data.Len(); len(p) <= room {
		b.data.Write(p)
	} else {
		b.data.Write(p[:max(room, 0)])
		b.overflow = true
	}
	return len(p), nil
}

// RunCommand runs one fixed argument vector with exactly the given environment.
// A non-zero exit is data in the Output, not an error. The timeout ends the
// command, and output beyond maxStdout is an error, because a truncated reply
// would read as a different value.
func RunCommand(ctx context.Context, timeout time.Duration, maxStdout int, argv, env []string) (Output, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stdout, stderr := &boundedBuffer{max: maxStdout}, &boundedBuffer{max: maxStderrBytes}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env, cmd.Stdout, cmd.Stderr = env, stdout, stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return Output{}, ctx.Err()
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		// A result shows this error, and the tool's path may name the home directory.
		var start *fs.PathError
		if errors.As(err, &start) {
			err = start.Err
		}
		return Output{}, err
	}
	if stdout.overflow {
		return Output{}, fmt.Errorf("output exceeds %d bytes", maxStdout)
	}
	code := 0
	if exit != nil {
		code = exit.ExitCode()
	}
	return Output{Stdout: stdout.data.Bytes(), Stderr: strings.TrimSpace(stderr.data.String()), ExitCode: code}, nil
}

// SystemToolDir is where a distribution installs its desktop's own tools. It is a
// variable only for tests.
var SystemToolDir = "/usr/bin"

// LookTool resolves a desktop command to the distribution's build, and through
// PATH only when the distribution installs none there. Another build that comes
// first in PATH can read other system files than the desktop does, so it could
// miss an administrator's lock.
func LookTool(name string) (string, error) {
	if tool, err := exec.LookPath(filepath.Join(SystemToolDir, name)); err == nil {
		return tool, nil
	}
	return exec.LookPath(name)
}
