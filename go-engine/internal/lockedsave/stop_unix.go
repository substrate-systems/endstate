// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package lockedsave

import (
	"os"

	"golang.org/x/sys/unix"
)

// stopSignals are those that end a program of Go and that it can notice before. SIGHUP comes when the
// window is closed. SIGUSR1 and others that end most programs do nothing to one of Go.
var stopSignals = []os.Signal{unix.SIGINT, unix.SIGTERM, unix.SIGHUP, unix.SIGQUIT, unix.SIGABRT}

// pipeName matters only on Windows.
func pipeName(*os.File) string { return "" }
