// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package proclist

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// List gives the programs that run now.
func List() ([]Process, error) {
	folders, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var list []Process
	for _, folder := range folders {
		id, err := strconv.Atoi(folder.Name())
		if err != nil {
			continue
		}
		stat, err := os.ReadFile(filepath.Join("/proc", folder.Name(), "stat"))
		if err != nil {
			continue // it has ended
		}
		if process, runs := parseStat(id, string(stat)); runs {
			list = append(list, process)
		}
	}
	return list, nil
}

// parseStat reads /proc/<id>/stat (proc_pid_stat(5)). The name stands in brackets and can hold any text.
func parseStat(id int, stat string) (process Process, runs bool) {
	open, end := strings.IndexByte(stat, '('), strings.LastIndexByte(stat, ')')
	if open < 0 || end < open {
		return Process{}, false
	}
	fields := strings.Fields(stat[end+1:])
	if len(fields) < 20 || fields[0] == "Z" || fields[0] == "X" { // it has ended, and nobody has asked for its code yet
		return Process{}, false
	}
	parent, _ := strconv.Atoi(fields[1])
	born, _ := strconv.ParseUint(fields[19], 10, 64) // counted from the start of the computer
	return Process{ID: id, Parent: parent, Born: born, Name: stat[open+1 : end]}, true
}

// Path gives the file of a program, or an empty text when the system does not say it.
func Path(id int) string {
	path, _ := os.Readlink(filepath.Join("/proc", strconv.Itoa(id), "exe"))
	return path
}

// Boot names this start of the computer. Born counts from it.
func Boot() string {
	id, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(id))
}

// ComputerStarted says when the computer started last.
func ComputerStarted() (time.Time, error) {
	stat, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Time{}, err
	}
	for line := range strings.Lines(string(stat)) {
		if text, found := strings.CutPrefix(line, "btime "); found {
			seconds, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
			return time.Unix(seconds, 0), err
		}
	}
	return time.Time{}, errors.New("the system does not say when it started")
}
