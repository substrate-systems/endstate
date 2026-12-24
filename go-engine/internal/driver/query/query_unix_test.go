// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package query

import (
	"context"
	"fmt"
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

func printSession() {
	session, err := unix.Getsid(0)
	fmt.Print(err == nil && session == os.Getpid())
}

// sudo and ssh ask for a password on the terminal of their session, also without standard input.
func TestRun_TheProgramHasNoTerminalToAskIn(t *testing.T) {
	if out, _, err := Run(context.Background(), helper("session")); out != "true" || err != nil {
		t.Fatalf("leads its own session = %q, %v; want true", out, err)
	}
}
