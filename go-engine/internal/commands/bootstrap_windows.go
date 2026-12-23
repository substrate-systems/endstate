// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/registryvalue"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// shimContent is the endstate.cmd shim that delegates to the Go binary.
const shimContent = `@echo off
set "ENDSTATE_ENTRYPOINT=%~f0"
"%~dp0lib\endstate.exe" %*
`

// RunBootstrap installs the running binary to the user-local Endstate
// directory and creates a .cmd shim on the user PATH.
//
// Steps:
//  1. Determine install dir: %LOCALAPPDATA%\Endstate\bin\
//  2. Create install dir and lib\ subdirectory.
//  3. Copy running binary to lib\endstate.exe.
//  4. Write endstate.cmd shim to install dir.
//  5. Add install dir to user PATH if not already present.
func RunBootstrap(flags BootstrapFlags) (interface{}, *envelope.Error) {
	installDir := os.ExpandEnv("${LOCALAPPDATA}\\Endstate\\bin")
	libDir := filepath.Join(installDir, "lib")

	// Create directories.
	if err := os.MkdirAll(libDir, 0755); err != nil {
		return nil, envelope.NewError(
			envelope.ErrInternalError,
			fmt.Sprintf("Failed to create install directory: %s", err.Error()),
		)
	}

	// Get the path of the currently running binary.
	exePath, err := os.Executable()
	if err != nil {
		return nil, envelope.NewError(
			envelope.ErrInternalError,
			fmt.Sprintf("Failed to determine executable path: %s", err.Error()),
		)
	}

	// Resolve symlinks to get the real path.
	exePath, err = filepath.EvalSymlinks(exePath)
	if err != nil {
		return nil, envelope.NewError(
			envelope.ErrInternalError,
			fmt.Sprintf("Failed to resolve executable path: %s", err.Error()),
		)
	}

	// Copy binary to lib\endstate.exe.
	destBinary := filepath.Join(libDir, "endstate.exe")
	resolved, _ := filepath.EvalSymlinks(destBinary)
	if !strings.EqualFold(exePath, resolved) {
		err = safepath.AtomicCopyFile(exePath, destBinary, 0755)
	}
	if err != nil {
		return nil, envelope.NewError(
			envelope.ErrInternalError,
			fmt.Sprintf("Failed to copy binary: %s", err.Error()),
		)
	}

	// Write the .cmd shim.
	shimPath := filepath.Join(installDir, "endstate.cmd")
	if err := os.WriteFile(shimPath, []byte(shimContent), 0755); err != nil {
		return nil, envelope.NewError(
			envelope.ErrInternalError,
			fmt.Sprintf("Failed to write shim: %s", err.Error()),
		)
	}

	// Install the module catalog alongside the binary. Without it a PATH-invoked
	// endstate resolves no catalog and capture silently emits an app list with no
	// settings. Non-fatal: a bare binary outside a repo or GUI layout has no
	// source to copy from, and the shim is still worth installing.
	sourceRoot := flags.RepoRoot
	if sourceRoot == "" {
		sourceRoot = config.ResolveRepoRoot()
	}
	catalogInstalled, catalogErr := installCatalog(sourceRoot, installDir, "bundles")
	if catalogErr != nil {
		return nil, envelope.NewError(
			envelope.ErrInternalError,
			fmt.Sprintf("Failed to install module catalog: %s", catalogErr.Error()),
		)
	}

	// Check if installDir is already in the user PATH and add it if not.
	addedToPath := false
	if !isInUserPath(installDir) {
		var err error
		if addedToPath, err = addToUserPath(installDir); err != nil {
			// Not fatal, and the PATH is unchanged.
			fmt.Fprintf(os.Stderr, "bootstrap: could not add %s to your PATH (%v). Add it yourself to use endstate in a terminal.\n", installDir, err)
		}
	}

	return &BootstrapData{
		InstallPath:      installDir,
		ShimPath:         shimPath,
		AddedToPath:      addedToPath,
		CatalogInstalled: catalogInstalled,
	}, nil
}

// isInUserPath checks whether dir is present in the current PATH environment
// variable (case-insensitive on Windows).
func isInUserPath(dir string) bool {
	pathEnv := os.Getenv("PATH")
	normalised := strings.ToLower(filepath.Clean(dir))

	for _, entry := range filepath.SplitList(pathEnv) {
		if strings.ToLower(filepath.Clean(entry)) == normalised {
			return true
		}
	}
	return false
}

// userEnvironmentKey is the key below HKCU that holds the person's own variables. Tests replace it.
var userEnvironmentKey = "Environment"

// longestUserPath is the most characters that Windows gives to one variable.
const longestUserPath = 32766

// addToUserPath adds dir to the person's own PATH in the registry, and reports whether it was
// missing there. It keeps what the value holds, with its type and its variables. The PATH of this process
// is no source for it: that one also has the entries of the machine. setx is no way to write it, because
// setx cuts a value at 1024 characters.
func addToUserPath(dir string) (bool, error) {
	place := `HKCU\` + userEnvironmentKey
	path, found, _, err := registryvalue.Read(place, "Path")
	if err != nil {
		return false, err
	}
	if found {
		if path.Type != "REG_SZ" && path.Type != "REG_EXPAND_SZ" {
			return false, fmt.Errorf("the user PATH has the type %s", path.Type)
		}
		_, stored, _, err := registryvalue.ReadRaw(place, "Path")
		if err != nil {
			return false, err
		}
		if !registryvalue.Holds(path.Data, stored) {
			return false, fmt.Errorf("the user PATH holds more than its text")
		}
	}
	for _, entry := range filepath.SplitList(path.Data) {
		if expanded, err := registry.ExpandString(entry); err == nil && entry != "" && strings.EqualFold(filepath.Clean(expanded), filepath.Clean(dir)) {
			return false, nil
		}
	}
	text := path.Data
	switch {
	case text == "":
		text = dir
	case strings.Count(text, `"`)%2 == 1:
		text = dir + ";" + text // behind an open quote it would be a part of the last entry
	default:
		text = strings.TrimSuffix(text, ";") + ";" + dir
	}
	if len(utf16.Encode([]rune(text))) > longestUserPath {
		return false, fmt.Errorf("the user PATH has no room for another folder")
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, userEnvironmentKey, registry.SET_VALUE)
	if err != nil {
		return false, err
	}
	defer key.Close()
	if path.Type == "REG_SZ" {
		err = key.SetStringValue("Path", text)
	} else {
		err = key.SetExpandStringValue("Path", text)
	}
	if err != nil {
		return false, err
	}
	announceEnvironmentFn()
	return true, nil
}

// announceEnvironmentFn tells the running programs that the variables changed, as setx does. Without it a
// new terminal does not see the change before the next sign-in. Tests replace it.
var announceEnvironmentFn = func() {
	const everyWindow, settingChange, abortIfHung, wait = 0xffff, 0x001a, 0x0002, 1000 // milliseconds for each window
	name, err := windows.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	var result uintptr
	_, _, _ = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(
		everyWindow, settingChange, 0, uintptr(unsafe.Pointer(name)), abortIfHung, wait, uintptr(unsafe.Pointer(&result)))
}
