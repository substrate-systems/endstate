// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package saves

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

const switchesName = "switches.json"

// Switches is what the person turned on for the saves. It is beside them, because every client finds
// the same folder there.
type Switches struct {
	// SaveChanges saves what changed on this computer by itself. It is nil until somebody has chosen.
	SaveChanges *bool `json:"saveChanges,omitempty"`
	// StateRoot is the state folder of the daily run.
	StateRoot string `json:"stateRoot,omitempty"`
	// Program is the engine that the daily run starts. Only an engine that knows the switch writes it, so
	// nobody has to start that program to find out.
	Program string `json:"program,omitempty"`
}

// On says that the engine may save by itself.
func (s Switches) On() bool { return s.SaveChanges != nil && *s.SaveChanges }

// Switches reads what the person turned on. A damaged file says nothing, so they choose again.
func (s *Store) Switches() (Switches, error) {
	data, _, err := safepath.ReadRegularFile(filepath.Join(s.dir, switchesName))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Switches{}, failed("read the switches", err)
	}
	var switches Switches
	if json.Unmarshal(data, &switches) != nil {
		return Switches{}, nil
	}
	return switches, nil
}

// SetSwitches writes what the person turned on.
func (s *Store) SetSwitches(switches Switches) error {
	if err := s.prepare(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(switches, "", "  ")
	if err == nil {
		err = safepath.Insist(func() error { return safepath.AtomicWriteFile(filepath.Join(s.dir, switchesName), data, 0o600) })
	}
	if err != nil {
		return failed("write the switches", err)
	}
	return nil
}
