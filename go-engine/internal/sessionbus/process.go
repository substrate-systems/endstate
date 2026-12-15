// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package sessionbus

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// maxEnvironBytes is a bound larger than any real session manager's
// environment, so truncation is an exceptional, reported state.
const maxEnvironBytes = 1 << 20

// Process is what /proc reports for one process. EnvironDenied means the kernel
// refused the initial environment to this user, as it does for a process that
// carries a file capability. Truncated means Environ ended at the read bound,
// so a variable may be missing.
type Process struct {
	UID, Parent   uint32
	Environ       []byte
	EnvironDenied bool
	Truncated     bool
}

// ReadProcess reads /proc/<pid>/status and the initial environment. The kernel
// fixes both formats. A refused environment is a state of its own, because a
// caller may have a fallback for it; any other failure is an error.
func ReadProcess(pid uint32) (Process, error) {
	dir := "/proc/" + strconv.FormatUint(uint64(pid), 10)
	status, err := os.ReadFile(dir + "/status")
	if err != nil {
		return Process{}, err
	}
	process, err := parseStatus(status)
	if err != nil {
		return Process{}, err
	}
	file, err := os.Open(dir + "/environ")
	if errors.Is(err, fs.ErrPermission) {
		process.EnvironDenied = true
		return process, nil
	}
	if err != nil {
		return Process{}, err
	}
	defer file.Close()
	environ, err := io.ReadAll(io.LimitReader(file, maxEnvironBytes+1))
	if errors.Is(err, fs.ErrPermission) {
		process.EnvironDenied = true
		return process, nil
	}
	if err != nil {
		return Process{}, err
	}
	process.Truncated = len(environ) > maxEnvironBytes
	process.Environ = environ[:min(len(environ), maxEnvironBytes)]
	return process, nil
}

// parseStatus reads the effective user ID (the second "Uid:" value; the bus
// reports the effective ID that the peer socket carried) and the parent process.
func parseStatus(status []byte) (Process, error) {
	var process Process
	var haveUID, haveParent bool
	for _, line := range strings.Split(string(status), "\n") {
		fields := strings.Fields(line)
		switch {
		case len(fields) >= 3 && fields[0] == "Uid:":
			uid, err := strconv.ParseUint(fields[2], 10, 32)
			if err != nil {
				return Process{}, err
			}
			process.UID, haveUID = uint32(uid), true
		case len(fields) >= 2 && fields[0] == "PPid:":
			parent, err := strconv.ParseUint(fields[1], 10, 32)
			if err != nil {
				return Process{}, err
			}
			process.Parent, haveParent = uint32(parent), true
		}
	}
	if !haveUID || !haveParent {
		return Process{}, errors.New("process status has no Uid or PPid line")
	}
	return process, nil
}

// ParseEnvironment reads KEY=VALUE entries into a map. The first entry for a
// key wins, as getenv does.
func ParseEnvironment(entries []string) map[string]string {
	env := map[string]string{}
	for _, entry := range entries {
		if key, value, ok := strings.Cut(entry, "="); ok {
			if _, seen := env[key]; !seen {
				env[key] = value
			}
		}
	}
	return env
}

// SameDirectory compares two directories by identity. Two missing directories
// are the same only when their cleaned paths are, because no identity exists yet.
func SameDirectory(a, b string) bool {
	left, leftErr := os.Stat(a)
	right, rightErr := os.Stat(b)
	switch {
	case leftErr == nil && rightErr == nil:
		return os.SameFile(left, right)
	case errors.Is(leftErr, fs.ErrNotExist) && errors.Is(rightErr, fs.ErrNotExist):
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return false
}
