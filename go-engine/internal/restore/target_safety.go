// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// ValidateFilesystemTarget rejects existing link/reparse components, names of
// streams and non-directory parents so a lexical restore target cannot alias elsewhere.
func ValidateFilesystemTarget(target string) error {
	if strings.TrimSpace(target) == "" {
		return fmt.Errorf("restore target is empty")
	}
	if err := safepath.RefuseStream(target); err != nil {
		return err
	}
	clean, err := filepath.Abs(filepath.Clean(target))
	if err != nil {
		return err
	}
	clean, err = safepath.CanonicalizePlatformRootAlias(clean)
	if err != nil {
		return err
	}
	chain := make([]string, 0, 8)
	for current := clean; ; current = filepath.Dir(current) {
		chain = append(chain, current)
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
	}
	for index := len(chain) - 1; index >= 0; index-- {
		current := chain[index]
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if isLinkOrReparse(info) {
			if !safepath.IsHomeAncestorLink(current) {
				return &safepath.UnsupportedPathError{Path: current, Info: info, Err: fmt.Errorf("restore target component %q is a link or reparse point", current)}
			}
			if info, err = os.Stat(current); err != nil {
				return err
			}
		}
		if index > 0 && !info.IsDir() {
			return &safepath.UnsupportedPathError{Path: current, Info: info, Err: fmt.Errorf("restore target parent %q is not a directory", current)}
		}
	}
	return nil
}

// ConcreteFilesystemTarget returns a stable lexical identity using the actual
// names of existing filesystem entries and the host volume's case semantics
// for a missing suffix. Link/reparse aliases are rejected by validation.
func ConcreteFilesystemTarget(target string) (string, error) {
	return NewTargetNames().Concrete(target)
}

// FilesystemTargetIdentity identifies a lexical path without granting mutation
// authority or following a leaf symlink. Direct writers must still validate it.
func FilesystemTargetIdentity(target string) (string, error) {
	return NewTargetNames().identity(target)
}

// Concrete is ConcreteFilesystemTarget.
func (n *TargetNames) Concrete(target string) (string, error) {
	if err := ValidateFilesystemTarget(target); err != nil {
		return "", err
	}
	return n.identity(target)
}

func (n *TargetNames) identity(target string) (string, error) {
	if strings.TrimSpace(target) == "" {
		return "", fmt.Errorf("filesystem target is empty")
	}
	abs, err := filepath.Abs(safepath.PlainPath(target))
	if err != nil {
		return "", err
	}
	abs, err = safepath.CanonicalizePlatformRootAlias(abs)
	if err != nil {
		return "", err
	}
	volume := filepath.VolumeName(abs)
	rest := strings.TrimPrefix(abs, volume)
	// Windows accepts '/' as well as its native separator.
	isSeparator := func(r rune) bool { return r == '/' || r == filepath.Separator }
	rest = strings.TrimLeftFunc(rest, isSeparator)
	root := string(filepath.Separator)
	if volume != "" {
		root = volume + string(filepath.Separator)
	}
	components := strings.FieldsFunc(rest, isSeparator)
	current := filepath.Clean(root)
	caseInsensitive := runtime.GOOS == "windows"
	caseKnown := caseInsensitive
	for index, component := range components {
		candidate := filepath.Join(current, component)
		info, statErr := os.Lstat(candidate)
		if statErr == nil {
			actual, err := n.actualName(current, component, info)
			if err != nil {
				return "", err
			}
			current = filepath.Join(current, actual)
			continue
		}
		if !os.IsNotExist(statErr) {
			return "", statErr
		}
		if !caseKnown {
			caseInsensitive = n.caseInsensitive(current)
			caseKnown = true
		}
		for _, missing := range components[index:] {
			if caseInsensitive {
				missing = strings.ToLower(missing)
			}
			current = filepath.Join(current, missing)
		}
		break
	}
	if runtime.GOOS == "windows" {
		current = strings.ToLower(current)
	}
	return filepath.Clean(current), nil
}

// FilesystemTargetIdentities retains lexical containment and known identities
// through existing ancestors. The leaf remains a link that activation replaces.
func FilesystemTargetIdentities(target string) ([]string, error) {
	lexical, err := FilesystemTargetIdentity(target)
	if err != nil {
		return nil, err
	}
	identities := []string{lexical}
	seen := map[string]bool{lexical: true}
	for ancestor := filepath.Dir(lexical); ; ancestor = filepath.Dir(ancestor) {
		resolved, err := filepath.EvalSymlinks(ancestor)
		if err == nil {
			suffix, relErr := filepath.Rel(ancestor, lexical)
			if relErr == nil {
				identity, identityErr := FilesystemTargetIdentity(filepath.Join(resolved, suffix))
				if identityErr == nil && !seen[identity] {
					identities = append(identities, identity)
					seen[identity] = true
				}
			}
		}
		// Missing or unreadable ancestors add no known alias; retain the lexical
		// claim and inspect earlier ancestors for a resolvable missing suffix.
		if filepath.Dir(ancestor) == ancestor {
			break
		}
	}
	return identities, nil
}

// TargetNames finds the actual names of targets, and looks at each folder once. So one serves
// the targets that are compared with each other while nothing writes them.
type TargetNames struct {
	folders map[string]*folderNames
	folds   map[string]bool // whether a folder finds a name in any letter case
}

// NewTargetNames gives one that has looked at nothing yet.
func NewTargetNames() *TargetNames {
	return &TargetNames{folders: map[string]*folderNames{}, folds: map[string]bool{}}
}

func (n *TargetNames) caseInsensitive(folder string) bool {
	folds, known := n.folds[folder]
	if !known {
		folds = filesystemCaseInsensitive(folder)
		n.folds[folder] = folds
	}
	return folds
}

// actualName gives the name that parent lists for the file that requested finds: the first one
// that is this file or has this name.
func (n *TargetNames) actualName(parent, requested string, info os.FileInfo) (string, error) {
	if folder := n.folders[parent]; folder != nil {
		name, err := folder.nameOf(requested, info)
		if err != nil || name == requested {
			return name, err
		}
		if now, err := os.Lstat(filepath.Join(parent, name)); name != "" && err == nil && os.SameFile(now, info) {
			return name, nil
		}
		// The folder has changed since it was read: the file is new, or has the identity that
		// a file had that is gone.
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		return "", err
	}
	folder := &folderNames{path: parent, entries: entries, at: make(map[string]int, len(entries)), first: map[fileKey]int{}}
	for index, entry := range entries {
		folder.at[entry.Name()] = index
	}
	n.folders[parent] = folder
	if name, err := folder.nameOf(requested, info); name != "" || err != nil {
		return name, err
	}
	// Windows also finds a file by a short name such as PROGRA~1, which no list of a folder has.
	if _, told := identityOf(filepath.Join(parent, requested), info); !told && strings.Contains(requested, "~") {
		//lint:ignore ST1005 a person reads this sentence
		return "", fmt.Errorf("restore target component %q: Endstate cannot tell which file this short name means on this drive. Write the long name.", filepath.Join(parent, requested))
	}
	return "", fmt.Errorf("restore target component %q changed during validation", filepath.Join(parent, requested))
}

// folderNames are the entries of a folder. It looks at each of them at most once, and only as
// far as a question needs.
type folderNames struct {
	path    string
	entries []os.DirEntry
	at      map[string]int
	looked  int             // at so many entries
	first   map[fileKey]int // the first of these with each identity
	err     error           // of the last entry looked at, which ends the look
}

// nameOf gives "" when no entry has this name or is this file.
func (f *folderNames) nameOf(requested string, info os.FileInfo) (string, error) {
	end, listed := f.at[requested]
	if !listed {
		end = len(f.entries)
	}
	for f.looked < end && f.err == nil {
		index := f.looked
		f.looked++
		info, err := f.entries[index].Info()
		if err != nil {
			// A sibling entry can vanish between ReadDir and Info() when the
			// parent is a shared, high-churn directory — e.g. the system temp
			// root while `go test ./...` runs package binaries concurrently, on
			// platforms where Info() lstats lazily (Unix) rather than returning
			// cached readdir data (Windows). Such an entry is not the component
			// being resolved, so skip it rather than failing target resolution
			// on an unrelated race.
			if !os.IsNotExist(err) {
				f.err = err
			}
			continue
		}
		if key, ok := identityOf(filepath.Join(f.path, f.entries[index].Name()), info); ok {
			if _, seen := f.first[key]; !seen {
				f.first[key] = index
			}
		}
	}
	key, told := identityOf(filepath.Join(f.path, requested), info)
	if told {
		if index, same := f.first[key]; same && index < end {
			return f.entries[index].Name(), nil
		}
	}
	if f.err != nil && f.looked <= end {
		return "", f.err
	}
	if listed {
		return requested, nil
	}
	if !told { // the folder finds the file by another form of its name, most likely in letter case
		for _, entry := range f.entries {
			if strings.EqualFold(entry.Name(), requested) {
				return entry.Name(), nil
			}
		}
	}
	return "", nil
}

// identityOf reports false when the file system gives no number that tells the file from others.
// All files of such a folder would look like one.
func identityOf(path string, info os.FileInfo) (fileKey, bool) {
	key, ok := keyOfFile(path, info)
	return key, ok && safepath.TellsFiles(key.index)
}

// keyOfFile is fileKeyOf, for a test to replace.
var keyOfFile = fileKeyOf

func filesystemCaseInsensitive(directory string) bool {
	for current := directory; ; current = filepath.Dir(current) {
		entries, err := os.ReadDir(current)
		if err == nil {
			for _, entry := range entries {
				alternate, ok := toggledCase(entry.Name())
				if !ok {
					continue
				}
				actualInfo, infoErr := entry.Info()
				alternateInfo, alternateErr := os.Lstat(filepath.Join(current, alternate))
				return infoErr == nil && alternateErr == nil && os.SameFile(actualInfo, alternateInfo)
			}
		}
		parent := filepath.Dir(current)
		if parent == current {
			return false
		}
	}
}

func toggledCase(value string) (string, bool) {
	for index, r := range value {
		var replacement rune
		switch {
		case r >= 'a' && r <= 'z':
			replacement = r - ('a' - 'A')
		case r >= 'A' && r <= 'Z':
			replacement = r + ('a' - 'A')
		default:
			continue
		}
		return value[:index] + string(replacement) + value[index+1:], true
	}
	return value, false
}

// atomicRestoreWrite puts the ID of owner in the name of the temporary file, if there is one.
func atomicRestoreWrite(owner, target string, data []byte, mode os.FileMode) error {
	if err := ValidateFilesystemTarget(target); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if err := ValidateFilesystemTarget(target); err != nil {
		return err
	}
	write := safepath.AtomicWriteFile
	if owner != "" {
		write = func(target string, data []byte, mode os.FileMode) error {
			return safepath.AtomicWriteFileFor(owner, target, data, mode)
		}
	}
	if err := write(target, data, mode); err != nil {
		return err
	}
	return ValidateFilesystemTarget(target)
}

// atomicRestoreCopy puts the ID of owner in the name of the temporary file, if there is one.
func atomicRestoreCopy(owner, source, target string) error {
	if err := ValidateFilesystemTarget(target); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if err := ValidateFilesystemTarget(target); err != nil {
		return err
	}
	boundary := legacyValidationBoundary{}
	info, err := boundary.regularSource(source)
	if err != nil {
		return err
	}
	copyFile := safepath.AtomicCopyFile
	if owner != "" {
		copyFile = func(source, target string, mode os.FileMode) error {
			return safepath.AtomicCopyFileFor(owner, source, target, mode)
		}
	}
	if err := copyFile(source, target, boundary.copyMode(info.Mode(), target)); err != nil {
		return err
	}
	return ValidateFilesystemTarget(target)
}
