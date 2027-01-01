// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package commandpath finds the program of a command, also one that was installed after this process began.
package commandpath

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/registryvalue"
)

// The keys with the variables that Windows gives to a new process: of the computer, and of the person.
const (
	machineKey = `HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Environment`
	personKey  = `HKCU\Environment`
)

// ReadValue reads one of these variables. Only Windows has them. Tests replace it.
var ReadValue = registryvalue.Read

// Look finds the program of a command as exec.LookPath does. That one knows only the PATH with which this
// process began, and an installer adds its folder to the PATH in the registry. So Look then searches that
// one too, as a new terminal does.
func Look(name string) (string, error) {
	path, err := exec.LookPath(name)
	if err == nil || name == "" || strings.ContainsAny(name, `:\/`) {
		return path, err
	}
	for _, key := range []string{machineKey, personKey} {
		text, _ := read(key, "Path")
		for _, folder := range filepath.SplitList(text) {
			if !filepath.IsAbs(folder) {
				continue
			}
			if path, err := exec.LookPath(filepath.Join(folder, name)); err == nil {
				return path, nil
			}
		}
	}
	return path, err
}

// read gives the text of a variable of the registry, with the variables in it. within names the variables
// in whose text it stands.
func read(key, name string, within ...string) (string, bool) {
	value, found, _, err := ReadValue(key, name)
	switch {
	case err != nil || !found:
		return "", false
	case value.Type == "REG_SZ":
		return value.Data, true
	case value.Type == "REG_EXPAND_SZ":
		return expand(value.Data, append(slices.Clone(within), name)), true
	}
	return "", false
}

var reference = regexp.MustCompile(`%([^%]+)%`)

// expand puts in the value that a new process has. A variable that the registry does not have, such as
// USERPROFILE, comes from this process, and an unknown one stays as it is written.
func expand(text string, within []string) string {
	return reference.ReplaceAllStringFunc(text, func(written string) string {
		name := strings.Trim(written, "%")
		if !slices.ContainsFunc(within, func(outer string) bool { return strings.EqualFold(outer, name) }) {
			if value, found := read(personKey, name, within...); found {
				return value
			}
			// For the computer, USERNAME is the account of the system.
			if value, found := read(machineKey, name, within...); found && !strings.EqualFold(name, "USERNAME") {
				return value
			}
		}
		if value, found := os.LookupEnv(name); found {
			return value
		}
		return written
	})
}
