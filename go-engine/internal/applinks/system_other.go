// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package applinks

import (
	"errors"
	"os"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
)

var errOnlyWindows = errors.New("only Windows has this")

// thisSystem refuses every app outside Windows, because it cannot mark a file.
func thisSystem() system {
	return system{
		free:      bundle.FreeSpace,
		mark:      func(string, string) error { return errOnlyWindows },
		marked:    func(string) error { return errOnlyWindows },
		signature: func(*os.File, string) Signature { return Signature{State: NotChecked, Cause: errOnlyWindows} },
		shortcut:  func(string, string) error { return errOnlyWindows },
	}
}

// StartMenu gives the folders with the entries in the start menu, which only Windows has.
func StartMenu() (own, common string) { return "", "" }
