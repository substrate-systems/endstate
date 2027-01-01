// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package kconfig

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// maxFileBytes bounds every KConfig file the engine reads. KConfig's own line
// cap is 1.5 MB; a real settings file is a few kilobytes.
const maxFileBytes = 1 << 20

// userFile is the target file as the engine found it.
type userFile struct {
	exists  bool
	symlink bool // readable, never written: the writer tool replaces a link
	facts   facts
}

// readUserFile reads the user's own copy of the target file. A missing file or
// directory is absence; anything the engine cannot prove it read exactly is
// unavailable, never absence.
func (s *session) readUserFile() (userFile, error) {
	name := s.target.File
	info, err := os.Lstat(s.userPath)
	if errors.Is(err, fs.ErrNotExist) {
		return userFile{}, nil
	}
	if err != nil {
		return userFile{}, refuse(desktopsettings.ReasonDatabaseUnavailable, "cannot inspect "+name).Because(err).
			Fix("allow this user to read the folder of " + name)
	}
	file, readPath := userFile{exists: true}, s.userPath
	if info.Mode()&fs.ModeSymlink != 0 {
		file.symlink = true
		if readPath, err = filepath.EvalSymlinks(s.userPath); err == nil {
			info, err = os.Lstat(readPath)
		}
		if err != nil {
			return userFile{}, refuse(desktopsettings.ReasonDatabaseUnavailable, name+" is a link that cannot be followed").Because(err).
				Fix("correct or remove the link")
		}
	}
	if !info.Mode().IsRegular() {
		return userFile{}, refuse(desktopsettings.ReasonDatabaseUnavailable, name+" is not a regular file").
			Fix("move it to another place")
	}
	if owner, known := fileOwner(info); !known || int64(owner) != int64(s.host.UID) {
		return userFile{}, refuse(desktopsettings.ReasonDatabaseUnavailable, name+" is not owned by this user").
			Fix("make this user the owner of the file")
	}
	data, _, err := safepath.ReadRegularFileBounded(readPath, maxFileBytes)
	if err != nil {
		return userFile{}, unreadable(name, err)
	}
	file.facts = parse(data, s.tier, groupName(s.target), s.target.Key)
	return file, nil
}

// unreadable tells the causes of a failed read apart, because each has its own step.
func unreadable(name string, err error) error {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return refuse(desktopsettings.ReasonDatabaseUnavailable, "this user cannot read "+name).Because(err).
			Fix("allow this user to read the file")
	case errors.Is(err, safepath.ErrByteLimit):
		return refuse(desktopsettings.ReasonDatabaseUnavailable, name+" is larger than 1 MiB, the most that Endstate reads").Because(err).
			Fix("make the file smaller")
	}
	return refuse(desktopsettings.ReasonDatabaseUnavailable, name+" changed while it was read, or its disk failed").Because(err).
		Fix("wait until no program writes the file")
}

// fraction matches a number that KConfig stores with a decimal point.
var fraction = regexp.MustCompile(`^-?[0-9]+\.[0-9]+$`)

// value is what the user file holds for the target, or absence. It checks the
// target type's grammar and never the declared bounds: a stored value outside
// them still classifies, so a prior snapshot records exactly what was there.
func (f facts) value(target desktopsettings.Target) (desktopsettings.Value, error) {
	unsupported := func(detail string) error {
		return refuse(desktopsettings.ReasonValueUnsupported, target.Identity()+" "+detail)
	}
	switch {
	case f.hidden:
		return desktopsettings.Value{}, unsupported("lies beyond the point where KConfig stops reading the file")
	case f.backslashKey:
		return desktopsettings.Value{}, unsupported("shares its group with a key that holds an escape")
	case len(f.entries) > 1:
		return desktopsettings.Value{}, unsupported("is set more than once")
	case len(f.entries) == 0:
		return desktopsettings.Value{Type: target.Type}, nil
	}
	entry := f.entries[0]
	switch target.Type {
	case "integer":
		// A marker or locale changes meaning, and any spelling but the canonical
		// one may read differently in KConfig, so the engine refuses to guess.
		number, ok := desktopsettings.ParseInteger(entry.value)
		if entry.plain && fraction.MatchString(entry.value) {
			return desktopsettings.Value{}, unsupported("holds a number with a fraction, and Endstate handles only whole numbers there")
		}
		if !entry.plain || !ok {
			return desktopsettings.Value{}, unsupported("holds a value that is not a canonical signed 32-bit decimal, or a marked or localized entry")
		}
		return desktopsettings.Value{Type: "integer", Present: true, Integer: &number}, nil
	case "string":
		// Only the stored grammar is checked, never the declared format: a prior
		// outside the format must still be recorded and restored. A backslash is
		// outside the grammar, so KConfig's escapes never change the text.
		if !entry.plain || !desktopsettings.ValidString(entry.value) {
			return desktopsettings.Value{}, unsupported("holds text outside the stored grammar (printable ASCII, 1 to 255 bytes, no backslash, no edge space), or a marked or localized entry")
		}
		text := entry.value
		return desktopsettings.Value{Type: "string", Present: true, Text: &text}, nil
	}
	// Anything but the two spellings KConfig writes is not a value Endstate can
	// restore: an empty text reads as true, and a marker or locale changes meaning.
	if !entry.plain || (entry.value != "true" && entry.value != "false") {
		return desktopsettings.Value{}, unsupported("holds a value other than true or false, or a marked or localized entry")
	}
	value := entry.value == "true"
	return desktopsettings.Value{Type: "boolean", Present: true, Value: &value}, nil
}

// fileKind says how a cascade file takes part in the lookup.
type fileKind int

const (
	// globalFile is kdeglobals, system.kdeglobals or the machine-wide kderc. Its
	// file-level lock covers only the groups it defines.
	globalFile fileKind = iota
	// systemCopy is a copy of the target file in a system directory. A lock on
	// the file makes KConfig skip the user's copy.
	systemCopy
	// userCopy is the user's own copy of the target file.
	userCopy
)

// locks reports whether KConfig would ignore or refuse the user's value
// because of this file. A localized entry in a file that is read before the
// user's copy beats the user's plain entry; in the user's copy it is
// unsupported state, not a lock, and so is a key with an escape.
func (f facts) locks(kind fileKind) bool {
	if f.groupLock || f.keyLock {
		return true
	}
	switch kind {
	case globalFile:
		return f.fileLock && f.groupDefined || f.localized || f.escapedLock
	case systemCopy:
		return f.fileLock || f.localized || f.escapedLock
	}
	return f.fileLock
}

// readCascadeFile reads a file that other programs own, following links as
// KConfig does. A missing file returns fs.ErrNotExist.
func readCascadeFile(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxFileBytes {
		return nil, errors.New("file exceeds the size bound")
	}
	return data, nil
}
