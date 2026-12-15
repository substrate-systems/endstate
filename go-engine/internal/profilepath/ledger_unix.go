// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build linux || darwin

package profilepath

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

const ledgerName = "profile-path.json"

const ledgerVersion = 1

type ledger struct {
	Version int           `json:"version"`
	Home    string        `json:"home"`
	Profile string        `json:"profile"`
	Links   []ledgerEntry `json:"links"`
}

type ledgerEntry struct {
	Name     string       `json:"name"`
	Identity linkIdentity `json:"identity"`
}

type linkIdentity struct {
	Device   uint64 `json:"device"`
	Inode    uint64 `json:"inode"`
	Modified int64  `json:"modified"`
}

func identityOf(info os.FileInfo) linkIdentity {
	stat := info.Sys().(*syscall.Stat_t)
	return linkIdentity{Device: uint64(stat.Dev), Inode: stat.Ino, Modified: info.ModTime().UnixNano()}
}

func (id linkIdentity) matches(info os.FileInfo) bool {
	return info.Mode()&os.ModeSymlink != 0 && id == identityOf(info)
}

func validName(name string) bool {
	return name != "" && name != "." && name != ".." && utf8.ValidString(name) &&
		!strings.ContainsAny(name, "/\x00")
}

func (paths exposurePaths) readLedger() (map[string]linkIdentity, error) {
	owned := map[string]linkIdentity{}
	data, mode, err := safepath.ReadRegularFile(filepath.Join(paths.state, ledgerName))
	if errors.Is(err, fs.ErrNotExist) {
		return owned, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read profile exposure ledger: %w", err)
	}
	if mode.Perm()&0077 != 0 {
		return nil, errors.New("profile exposure ledger must be private")
	}
	var saved ledger
	reader := json.NewDecoder(bytes.NewReader(data))
	reader.DisallowUnknownFields()
	if err := reader.Decode(&saved); err != nil {
		return nil, fmt.Errorf("decode profile exposure ledger: %w", err)
	}
	if reader.Decode(new(json.RawMessage)) != io.EOF {
		return nil, errors.New("profile exposure ledger has trailing data")
	}
	if saved.Version != ledgerVersion || saved.Home != paths.home || saved.Profile != paths.profile || saved.Links == nil {
		return nil, errors.New("profile exposure ledger has the wrong version, home, profile, or link list")
	}
	for _, entry := range saved.Links {
		if !validName(entry.Name) || entry.Identity.Inode == 0 || entry.Identity.Modified == 0 {
			return nil, fmt.Errorf("profile exposure ledger has an invalid entry %q", entry.Name)
		}
		if _, duplicate := owned[entry.Name]; duplicate {
			return nil, fmt.Errorf("profile exposure ledger repeats %q", entry.Name)
		}
		owned[entry.Name] = entry.Identity
	}
	return owned, nil
}

func (paths exposurePaths) writeLedger(owned map[string]linkIdentity) error {
	entries := make([]ledgerEntry, 0, len(owned))
	for name, identity := range owned {
		entries = append(entries, ledgerEntry{Name: name, Identity: identity})
	}
	slices.SortFunc(entries, func(a, b ledgerEntry) int { return strings.Compare(a.Name, b.Name) })
	saved := ledger{Version: ledgerVersion, Home: paths.home, Profile: paths.profile, Links: entries}
	data, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	return safepath.AtomicWriteFile(filepath.Join(paths.state, ledgerName), data, 0600)
}
