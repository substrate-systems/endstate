// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package query runs a package manager without a terminal and with a bounded answer. A question
// also has an end.
package query

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// maxOutput is far above the longest list of a real computer.
const maxOutput = 4 << 20

// drainTime limits the wait for output after the program ended.
var drainTime = 5 * time.Second

// Run runs cmd with the extra environment variables and returns its standard output and exit code.
// The program gets no input and no terminal, so a question to the person fails at once. When ctx
// ends, Run ends the program with everything that it started and returns the error of ctx.
func Run(ctx context.Context, cmd *exec.Cmd, env ...string) (string, int, error) {
	if err := ctx.Err(); err != nil {
		return "", 0, err
	}
	out := Buffer{Max: maxOutput}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, &out, nil
	cmd.Env = append(cmd.Environ(), env...)
	cmd.WaitDelay = drainTime
	hideFromPerson(cmd)
	if err := cmd.Start(); err != nil {
		if needsAdministrator(err) {
			err = driver.ErrUpdatesNeedAdministrator
		}
		return "", 0, err
	}
	stop := context.AfterFunc(ctx, func() { endTree(cmd.Process) })
	err := cmd.Wait()
	stop()
	if ctx.Err() != nil {
		return "", 0, ctx.Err()
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return "", 0, err
	}
	if out.Cut {
		return "", 0, fmt.Errorf("%w: it has more than %d bytes", driver.ErrUpdatesUnreadable, maxOutput)
	}
	return string(out.Bytes()), cmd.ProcessState.ExitCode(), nil
}

// RunToEnd is Run for a program that also changes something of its own before it answers. When ctx ends, it returns,
// and the program goes on: half of such a change can leave it broken. The output goes to a file, so the program can also
// go on when this process ends.
func RunToEnd(ctx context.Context, cmd *exec.Cmd, env ...string) (string, int, error) {
	if err := ctx.Err(); err != nil {
		return "", 0, err
	}
	file, err := os.CreateTemp("", safepath.Mine("endstate-answer-")+".txt")
	if err != nil {
		return "", 0, err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, file, nil
	cmd.Env = append(cmd.Environ(), env...)
	hideFromPerson(cmd)
	remove := func() { _, _ = file.Close(), os.Remove(file.Name()) }
	if err := cmd.Start(); err != nil {
		remove()
		return "", 0, err
	}
	_ = os.Remove(file.Name()) // the program keeps writing to it, and nobody has to clean up later
	type answer struct {
		text string
		err  error
	}
	ended := make(chan answer, 1)
	go func() {
		defer remove()
		err := cmd.Wait()
		out := Buffer{Max: maxOutput}
		_, _ = io.Copy(&out, io.NewSectionReader(file, 0, maxOutput+1))
		if exit := (*exec.ExitError)(nil); err == nil || errors.As(err, &exit) {
			if err = nil; out.Cut {
				err = fmt.Errorf("%w: it has more than %d bytes", driver.ErrUpdatesUnreadable, maxOutput)
			}
		}
		ended <- answer{string(out.Bytes()), err}
	}()
	select {
	case <-ctx.Done():
		return "", 0, ctx.Err()
	case got := <-ended:
		if got.err != nil {
			return "", 0, got.err
		}
		return got.text, cmd.ProcessState.ExitCode(), nil
	}
}

// Within changes command so that each program ends with ctx as in Run, with everything that it
// started, and has no terminal. It is for a function that runs the program itself. That function
// sees only a program that failed, so its caller asks ctx for the reason.
func Within(ctx context.Context, command func(string, ...string) *exec.Cmd) func(string, ...string) *exec.Cmd {
	return func(name string, args ...string) *exec.Cmd {
		made := command(name, args...)
		cmd := exec.CommandContext(ctx, made.Path)
		cmd.Args, cmd.Env, cmd.Dir, cmd.Err = made.Args, made.Env, made.Dir, made.Err
		cmd.WaitDelay = drainTime
		hideFromPerson(cmd)
		cmd.Cancel = func() error {
			endTree(cmd.Process)
			return nil
		}
		return cmd
	}
}

// Change runs a program that changes the computer to its end, however long that takes, and returns
// the start of its whole output with its exit code. Like in Run, it gets no input and no terminal.
// It writes to a file and not to this process, so it can go on when this process ends.
func Change(watch driver.UpdateWatch, cmd *exec.Cmd, env ...string) (string, int, error) {
	out := Buffer{Max: maxOutput}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, &out, &out
	file, err := os.CreateTemp("", safepath.Mine("endstate-update-")+".txt")
	if err == nil {
		defer func() { _, _ = file.Close(), os.Remove(file.Name()) }()
		cmd.Stdout, cmd.Stderr = file, file
	}
	cmd.Env = append(cmd.Environ(), env...)
	cmd.WaitDelay = drainTime
	hideFromPerson(cmd)
	watch.Prepare()
	if err := cmd.Start(); err != nil {
		return "", 0, err
	}
	watch.Start(cmd.Process.Pid)
	err = cmd.Wait()
	watch.End()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) && !errors.Is(err, exec.ErrWaitDelay) {
		return "", 0, err
	}
	if cmd.Stdout == file {
		_, _ = io.Copy(&out, io.NewSectionReader(file, 0, maxOutput))
	}
	return string(out.Bytes()), cmd.ProcessState.ExitCode(), nil
}

// Buffer keeps the first Max bytes that a program writes. Cut says that there were more. The program
// never waits for it and never fails for it. It does not embed the bytes.Buffer: io.Copy would then
// use the ReadFrom method of that, which has no limit.
type Buffer struct {
	Max  int
	Cut  bool
	kept bytes.Buffer
}

func (b *Buffer) Write(p []byte) (int, error) {
	fits := min(len(p), b.Max-b.kept.Len())
	b.Cut = b.Cut || fits < len(p)
	b.kept.Write(p[:fits])
	return len(p), nil
}

// Bytes returns what the buffer kept.
func (b *Buffer) Bytes() []byte { return b.kept.Bytes() }
