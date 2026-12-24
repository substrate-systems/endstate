// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package query

import (
	"context"
	"fmt"
	"testing"

	"golang.org/x/sys/windows"
)

func printSession() {
	window, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleWindow").Call()
	fmt.Print(window == 0)
}

// A package manager with a console window could ask there, and the window would open over the app.
func TestRun_TheProgramHasNoConsoleWindow(t *testing.T) {
	if out, _, err := Run(context.Background(), helper("session")); out != "true" || err != nil {
		t.Fatalf("has no console window = %q, %v; want true", out, err)
	}
}
