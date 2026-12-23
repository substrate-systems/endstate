// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
)

func restoreJournalName(runID string) string { return "restore-journal-" + runID + ".json" }

// publishRestoreJournal writes the journal of run under a name that no other journal has, and
// returns its path after the file and each folder entry that leads to it are on the disk.
func (g *Guard) publishRestoreJournal(run *openRun, data []byte) (string, error) {
	logsDir, err := resolveLegacyJournalIdentity(run.journal.LogsDir, g.boundary)
	if err != nil {
		return "", err
	}
	if err := validateBoundaryHostIO(g.boundary, logsDir); err != nil {
		return "", err
	}
	if err := ensureDurableDirectory(logsDir, 0o755); err != nil {
		return "", err
	}
	g.removeJournalTemporaries(logsDir)
	taken, err := g.registeredJournalPaths()
	if err != nil {
		return "", err
	}
	name := restoreJournalName(run.runID)
	for attempt := range int64(16) {
		if attempt > 0 {
			sequence, err := nextRestoreJournalSequence(logsDir, run.runID)
			if err != nil {
				return "", err
			}
			var suffix [8]byte
			if _, err := rand.Read(suffix[:]); err != nil {
				return "", err
			}
			name = fmt.Sprintf(
				"restore-journal-%s_collision_%020d-%s.json", run.runID, sequence+attempt-1, hex.EncodeToString(suffix[:]),
			)
		}
		path := filepath.Join(logsDir, name)
		// The history can hold a journal that is gone. Its path must not get other content.
		if taken[path] {
			continue
		}
		if _, err := os.Lstat(path); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return "", err
		}
		err := publishStoreRecordWithBoundary(logsDir, name, data, g.boundary)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		checkpoint.Reached("published", path)
		return path, nil
	}
	return "", fmt.Errorf("could not allocate a collision-safe restore journal path")
}

// removeJournalTemporaries removes what a stopped publication left in the logs folder. A file
// that stays does no harm.
func (g *Guard) removeJournalTemporaries(logsDir string) {
	_ = reconcileStorePublicationTemps(logsDir, g.boundary)
}

func (g *Guard) registeredJournalPaths() (map[string]bool, error) {
	members, err := g.legacyMembersLocked()
	if err != nil {
		return nil, err
	}
	paths := make(map[string]bool, len(members))
	for _, member := range members {
		path, err := resolveLegacyJournalIdentity(member.JournalPath, g.boundary)
		if err != nil {
			return nil, err
		}
		paths[path] = true
	}
	return paths, nil
}

// ensureDurableDirectory creates a missing directory chain one component at a time and syncs
// each parent immediately after linking its new child. MkdirAll alone can leave an
// otherwise-written journal unreachable after a crash when more than the leaf directory was
// newly created.
func ensureDurableDirectory(path string, permissions os.FileMode) error {
	missing := []string{}
	for current := path; ; current = filepath.Dir(current) {
		err := safeDirectory(current)
		if err == nil {
			break
		}
		if !os.IsNotExist(err) {
			return err
		}
		missing = append(missing, current)
		if parent := filepath.Dir(current); parent == current {
			return fmt.Errorf("configuration journal directory root %q does not exist", current)
		}
	}
	for index := len(missing) - 1; index >= 0; index-- {
		directory := missing[index]
		if err := os.Mkdir(directory, permissions); os.IsExist(err) {
			if err := safeDirectory(directory); err != nil {
				return err
			}
			continue
		} else if err != nil {
			return err
		}
		if err := syncDurableDirectory(filepath.Dir(directory)); err != nil {
			return fmt.Errorf("sync parent of configuration journal directory %q: %w", directory, err)
		}
	}
	return nil
}

func safeDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || isLinkOrReparse(info) {
		return fmt.Errorf("configuration journal path %q is not a safe directory", path)
	}
	return nil
}

func nextRestoreJournalSequence(logsDir, runID string) (int64, error) {
	sequence := time.Now().UTC().UnixNano()
	entries, err := os.ReadDir(logsDir)
	if err != nil {
		return 0, err
	}
	for _, entry := range entries {
		tail, found := strings.CutPrefix(entry.Name(), "restore-journal-"+runID+"_collision_")
		if !found {
			tail, found = strings.CutPrefix(entry.Name(), "restore-journal-"+runID+"~")
		}
		number, _, separated := strings.Cut(tail, "-")
		if !found || !separated || entry.IsDir() {
			continue
		}
		if value, err := strconv.ParseInt(number, 10, 64); err == nil && value >= sequence {
			sequence = value + 1
		}
	}
	return sequence, nil
}
