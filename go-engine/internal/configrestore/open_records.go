// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// A restore entry that has no config set keeps what is needed to undo it in
// config-restore/open/<ID>/<number>.json before it writes. The restore ends with a journal that
// is built from these records. After a restore that stopped early, the next command builds it.
//
// The folder is beside the store v1, not in it, because the store check of an older engine
// refuses an unknown folder there. A later format must keep the names of the files and raise
// the version in them, so that this engine leaves its records alone.
const (
	openRecordFormat  = "endstate.open-restore-entry"
	openRecordVersion = 1
	closedSuffix      = ".done"
	unreadableSuffix  = ".damaged"
)

var openRecordName = regexp.MustCompile(`^([0-9]{6})(\.json|\.done)$`)

// RestoreJournal says where a restore writes its journal, and for which setup.
type RestoreJournal struct {
	LogsDir      string `json:"logsDir"`
	ManifestPath string `json:"manifestPath"`
	ManifestDir  string `json:"manifestDir"`
	ExportRoot   string `json:"exportRoot,omitempty"`
}

type openRecordDisk struct {
	Format          string               `json:"format"`
	Version         int                  `json:"version"`
	RecordsID       string               `json:"recordsId"`
	Number          int                  `json:"number"`
	RestoreRunID    string               `json:"restoreRunId"`
	RunID           string               `json:"runId"`
	RunStartedAtUTC string               `json:"runStartedAtUtc"`
	MutationOrdinal uint64               `json:"mutationOrdinal"`
	Journal         RestoreJournal       `json:"journal"`
	Entry           restore.JournalEntry `json:"entry"`
	RecordDigest    string               `json:"recordDigest,omitempty"`
}

// openRun is one folder of records.
type openRun struct {
	// id is the name of the folder: the ID of the restore run, or of the config set that a
	// recovery could not undo completely.
	id           string
	restoreRunID string
	runID        string
	started      time.Time
	ordinal      uint64
	journal      RestoreJournal
	entries      []openEntry
	// last is the highest number that was used, also for a record that failed.
	last int
	// damaged holds the names of the records that cannot be used.
	damaged []string
	// unreadable says that the folder cannot be read at all.
	unreadable bool
	// newer says that a newer Endstate wrote the records.
	newer bool
	// journalData and journalPath are what a preview shows of a run that is not registered yet.
	journalData []byte
	journalPath string
	undone      bool
}

type openEntry struct {
	number   int
	entry    restore.JournalEntry
	finished bool
}

// StoppedRestore is a restore that stopped before it wrote its journal.
type StoppedRestore struct {
	// RestoreRunID identifies the run in the history, and RunID in the messages.
	RestoreRunID string
	RunID        string
	StartedAt    time.Time
	// Unfinished holds each target whose write is not known to have finished.
	Unfinished []string
	// LeftValues holds the registry values that revert cannot give back.
	LeftValues []LeftValue
	// Undone says that revert has nothing of the restore to undo any more.
	Undone bool
	// Damaged holds the paths of the records that cannot be used, where they are after the
	// command.
	Damaged []string
	// Newer is the folder of records that a newer Endstate wrote, or empty.
	Newer string
}

func (g *Guard) openFolder() string    { return filepath.Join(filepath.Dir(g.storeRoot), "open") }
func (g *Guard) damagedFolder() string { return filepath.Join(filepath.Dir(g.storeRoot), "damaged") }

// member stands for the journal of run in a preview.
func (run *openRun) member(g *Guard) (*StoreMember, error) {
	path, err := projectFilesystemIdentity(g.boundary, run.journalPath)
	if err != nil {
		return nil, err
	}
	return &StoreMember{
		kind: StoreMemberLegacy, ordinal: run.ordinal, legacyPath: path, storeRoot: g.storeRoot,
		restoreRun: run.restoreRunID, memberID: run.id, unregistered: run,
	}, nil
}

func encodeOpenRecord(run *openRun, number int, entry restore.JournalEntry) ([]byte, error) {
	disk := openRecordDisk{
		Format: openRecordFormat, Version: openRecordVersion, RecordsID: run.id, Number: number,
		RestoreRunID: run.restoreRunID, RunID: run.runID, RunStartedAtUTC: run.started.UTC().Format(time.RFC3339Nano),
		MutationOrdinal: run.ordinal, Journal: run.journal, Entry: entry,
	}
	identity, err := json.Marshal(disk)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(identity)
	disk.RecordDigest = hex.EncodeToString(digest[:])
	encoded, err := json.Marshal(disk)
	return append(encoded, '\n'), err
}

var errNewerOpenRecord = errors.New("a newer version wrote the record")

func decodeOpenRecord(data []byte, id string, number int) (openRecordDisk, time.Time, error) {
	var version struct {
		Format  string `json:"format"`
		Version int    `json:"version"`
	}
	if err := json.Unmarshal(data, &version); err != nil {
		return openRecordDisk{}, time.Time{}, err
	}
	if version.Format == openRecordFormat && version.Version > openRecordVersion {
		return openRecordDisk{}, time.Time{}, errNewerOpenRecord
	}
	var disk openRecordDisk
	if err := json.Unmarshal(data, &disk); err != nil {
		return openRecordDisk{}, time.Time{}, err
	}
	started, err := time.Parse(time.RFC3339Nano, disk.RunStartedAtUTC)
	if err != nil {
		return openRecordDisk{}, time.Time{}, err
	}
	run := &openRun{
		id: id, restoreRunID: disk.RestoreRunID, runID: disk.RunID, started: started, ordinal: disk.MutationOrdinal,
		journal: disk.Journal,
	}
	// The digest covers every field, so a record that differs from its canonical bytes is damaged.
	canonical, err := encodeOpenRecord(run, number, disk.Entry)
	if err != nil {
		return openRecordDisk{}, time.Time{}, err
	}
	if !bytes.Equal(data, canonical) || !isOpaqueStoreID(disk.RestoreRunID) || disk.Entry.TargetPath == "" || disk.Entry.Action != "restored" {
		return openRecordDisk{}, time.Time{}, fmt.Errorf("the record is not valid")
	}
	return disk, started, nil
}

// entryRecorder writes the records of the running command.
type entryRecorder struct {
	guard   *Guard
	journal RestoreJournal
}

// RecordEntries returns the recorder for the entries of this restore. FinishEntries ends it.
func (g *Guard) RecordEntries(journal RestoreJournal) (restore.EntryRecorder, error) {
	if g == nil {
		return nil, fmt.Errorf("live config restore guard is nil")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.requireLeaseLocked(); err != nil {
		return nil, err
	}
	logsDir, err := filepath.Abs(cmp.Or(journal.LogsDir, "logs"))
	if err != nil {
		return nil, err
	}
	journal.LogsDir = logsDir
	if journal.ManifestPath != "" {
		if journal.ManifestPath, err = filepath.Abs(journal.ManifestPath); err != nil {
			return nil, err
		}
	}
	for _, path := range []*string{&journal.LogsDir, &journal.ManifestPath, &journal.ManifestDir, &journal.ExportRoot} {
		if g.boundary == nil || !filepath.IsAbs(*path) {
			continue
		}
		if *path, err = projectFilesystemIdentity(g.boundary, filepath.Clean(*path)); err != nil {
			return nil, fmt.Errorf("project restore journal identity: %w", err)
		}
	}
	g.running = &openRun{
		id: g.restoreRunID, restoreRunID: g.restoreRunID, runID: g.runID, started: g.runStartedAt, journal: journal,
	}
	return &entryRecorder{guard: g, journal: journal}, nil
}

func (r *entryRecorder) ID() string { return r.guard.restoreRunID }

func (r *entryRecorder) Begin(entry restore.JournalEntry) (int, func(), error) {
	g := r.guard
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.requireLeaseLocked(); err != nil {
		return 0, nil, err
	}
	run := g.running
	if run == nil {
		return 0, nil, fmt.Errorf("the restore is finished")
	}
	if run.last == 0 {
		run.ordinal = g.nextOrdinal
		g.nextOrdinal++
	}
	run.last++
	number := run.last
	if err := g.publishOpenRecord(run, number, entry); err != nil {
		return 0, nil, err
	}
	run.entries = append(run.entries, openEntry{number: number, entry: entry})
	index := len(run.entries) - 1
	return number, func() { g.markFinished(run, index) }, nil
}

// publishOpenRecord returns after the record and each folder entry that leads to it are on the
// disk.
func (g *Guard) publishOpenRecord(run *openRun, number int, entry restore.JournalEntry) error {
	data, err := encodeOpenRecord(run, number, entry)
	if err != nil {
		return err
	}
	folder := filepath.Join(g.openFolder(), run.id)
	if len(run.entries) == 0 {
		if err := ensureStoreDirectories(g.boundary, g.openFolder(), folder); err != nil {
			return err
		}
		// A command that was stopped can have created a folder without syncing it.
		for _, path := range []string{folder, g.openFolder(), filepath.Dir(g.openFolder())} {
			if err := syncDurableDirectory(path); err != nil {
				return err
			}
		}
	}
	name := fmt.Sprintf("%06d.json", number)
	if err := publishImmutableStoreRecord(folder, name, data, g.boundary); err != nil {
		return err
	}
	checkpoint.Reached("recorded", filepath.Join(folder, name))
	return nil
}

// markFinished says that the write of a record is complete. The mark is not synced: without it,
// the next command only names a target that was finished.
func (g *Guard) markFinished(run *openRun, index int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	run.entries[index].finished = true
	path := filepath.Join(g.openFolder(), run.id, fmt.Sprintf("%06d%s", run.entries[index].number, closedSuffix))
	if g.requireLeaseLocked() != nil || validateBoundaryHostIO(g.boundary, path) != nil {
		return
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_ = file.Close()
	checkpoint.Reached("marked", path)
}

// FinishEntries ends the restore that RecordEntries started. It writes and registers the
// journal of its records and results, and returns the path of the journal. A restore that changed
// nothing gets no journal, because it must not become the newest one to undo.
func (g *Guard) FinishEntries(results []restore.RestoreResult) (string, error) {
	if g == nil {
		return "", fmt.Errorf("live config restore guard is nil")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.requireLeaseLocked(); err != nil {
		return "", err
	}
	run := g.running
	if run == nil {
		return "", fmt.Errorf("the restore is finished already")
	}
	g.running = nil
	if changedNothing(run, results) {
		if len(run.entries) > 0 {
			g.closeOpenRun(run)
		}
		return "", nil
	}
	if run.last == 0 {
		run.ordinal = g.nextOrdinal
		g.nextOrdinal++
	}
	data, err := encodeRunJournal(run, results, time.Now())
	if err != nil {
		return "", err
	}
	path, err := g.publishRestoreJournal(run, data)
	if err != nil {
		return "", err
	}
	if _, err := g.registerLegacyJournalLocked(path, run); err != nil {
		return path, &JournalRegistrationError{Err: err}
	}
	g.closeOpenRun(run)
	return path, nil
}

// changedNothing reports that each target of run is as it was before: it was as the save has it, the save
// lacks the file, or the entry failed before its write or left its target untouched.
func changedNothing(run *openRun, results []restore.RestoreResult) bool {
	untouched := 0
	for _, result := range results {
		switch {
		case result.Status == "failed" && result.Record != 0 && result.Untouched:
			untouched++
		case result.Record != 0:
			return false
		case result.Status != "failed" && result.Status != "skipped_up_to_date" && result.Status != "skipped_missing_source":
			return false
		}
	}
	return untouched == len(run.entries) // a record without a result can be of a target that changed
}

// JournalRegistrationError says that the journal was written, but is not in the history yet.
// The next live command registers it.
type JournalRegistrationError struct{ Err error }

func (e *JournalRegistrationError) Error() string {
	return "register restore journal: " + e.Err.Error()
}
func (e *JournalRegistrationError) Unwrap() error { return e.Err }

// encodeRunJournal lists the records of run in their order, each one as an entry that revert
// undoes unless it left its target untouched, and then the results that have no record.
func encodeRunJournal(run *openRun, results []restore.RestoreResult, written time.Time) ([]byte, error) {
	journal := restore.Journal{
		RunID: run.runID, Timestamp: written.UTC().Format(time.RFC3339),
		ManifestPath: run.journal.ManifestPath, ManifestDir: run.journal.ManifestDir, ExportRoot: run.journal.ExportRoot,
		OpenRecordsID: run.id, Entries: make([]restore.JournalEntry, 0, len(run.entries)+len(results)),
	}
	recordedResults := make(map[int]restore.RestoreResult, len(results))
	for _, result := range results {
		if result.Record != 0 {
			recordedResults[result.Record] = result
		}
	}
	for _, recorded := range run.entries {
		entry := recorded.entry
		result, known := recordedResults[recorded.number]
		if known && result.Untouched {
			entry.Action = "untouched"
		}
		if known && result.Status == "failed" {
			entry.Error = result.Error
		} else if !recorded.finished {
			entry.Error = "The restore stopped before it finished this entry."
		}
		journal.Entries = append(journal.Entries, entry)
	}
	for _, result := range results {
		if result.Record == 0 {
			journal.Entries = append(journal.Entries, restore.NewJournalEntry(result))
		}
	}
	return restore.EncodeJournal(journal)
}

// closeOpenRun removes the folder of a run whose journal is registered. The run is finished then, so
// a folder that cannot be closed is no error of the restore.
func (g *Guard) closeOpenRun(run *openRun) {
	folder := filepath.Join(g.openFolder(), run.id)
	if validateBoundaryHostIO(g.boundary, folder) != nil {
		return
	}
	closed := folder + closedSuffix
	if os.Rename(folder, closed) != nil {
		// Without a record in it, the next command does not take the folder for a stopped restore.
		g.removeRecordFolder(folder)
		return
	}
	// Without this sync, a power loss can bring the old name back with a part of the records.
	if syncDurableDirectory(g.openFolder()) != nil {
		return // the next command removes the closed folder
	}
	checkpoint.Reached("closed", folder)
	g.removeRecordFolder(closed)
}

// removeRecordFolder removes the files that this package writes into a folder of records, and
// then the folder. A folder that holds something else stays.
func (g *Guard) removeRecordFolder(folder string) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return
	}
	// Each record goes before the mark that its target is finished.
	for _, entry := range slices.Backward(entries) {
		if entry.Type().IsRegular() && (openRecordName.MatchString(entry.Name()) || isStorePublicationTemp(entry.Name())) {
			if os.Remove(filepath.Join(folder, entry.Name())) != nil {
				return
			}
		}
	}
	if os.Remove(folder) == nil {
		checkpoint.Reached("removed", folder)
	}
}

// readOpenRuns reads the folders of records, the oldest run first. closed holds the paths of the
// folders whose journal is registered.
func (g *Guard) readOpenRuns() (runs []*openRun, closed []string, err error) {
	open := g.openFolder()
	if err := validateBoundaryHostIO(g.boundary, open); err != nil {
		return nil, nil, err
	}
	if err := rejectExistingTargetLinks(open); err != nil {
		return nil, nil, err
	}
	entries, err := os.ReadDir(open)
	if os.IsNotExist(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read the records of stopped restores: %w", err)
	}
	for _, entry := range entries {
		id, isClosed := strings.CutSuffix(entry.Name(), closedSuffix)
		if !entry.IsDir() || !isOpaqueStoreID(id) {
			continue
		}
		path := filepath.Join(open, entry.Name())
		if isClosed {
			closed = append(closed, path)
			continue
		}
		run, err := g.readOpenRun(path, id)
		if err != nil {
			return nil, nil, err
		}
		runs = append(runs, run)
	}
	slices.SortStableFunc(runs, func(left, right *openRun) int {
		return cmp.Or(left.started.Compare(right.started), cmp.Compare(left.ordinal, right.ordinal), cmp.Compare(left.id, right.id))
	})
	return runs, closed, nil
}

func (g *Guard) readOpenRun(folder, id string) (*openRun, error) {
	if err := validateBoundaryHostIO(g.boundary, folder); err != nil {
		return nil, err
	}
	run := &openRun{id: id}
	files, err := os.ReadDir(folder)
	if err != nil {
		run.unreadable = true
		return run, nil
	}
	finished := make(map[int]bool)
	for _, file := range files {
		if parts := openRecordName.FindStringSubmatch(file.Name()); parts != nil && parts[2] == closedSuffix {
			number, _ := strconv.Atoi(parts[1])
			finished[number] = true
		}
	}
	for _, file := range files {
		parts := openRecordName.FindStringSubmatch(file.Name())
		if parts == nil || parts[2] != ".json" {
			continue
		}
		number, _ := strconv.Atoi(parts[1])
		run.last = max(run.last, number)
		disk, started, err := g.readOpenRecord(filepath.Join(folder, file.Name()), id, number)
		if errors.Is(err, errNewerOpenRecord) {
			run.newer = true
			continue
		}
		if err == nil && len(run.entries) > 0 &&
			(disk.RestoreRunID != run.restoreRunID || disk.RunID != run.runID || !started.Equal(run.started) ||
				disk.MutationOrdinal != run.ordinal || disk.Journal != run.journal) {
			err = fmt.Errorf("the record is of another restore")
		}
		if err != nil {
			run.damaged = append(run.damaged, file.Name())
			continue
		}
		run.restoreRunID, run.runID, run.started, run.ordinal, run.journal = disk.RestoreRunID, disk.RunID, started, disk.MutationOrdinal, disk.Journal
		run.entries = append(run.entries, openEntry{number: number, entry: disk.Entry, finished: finished[number]})
	}
	return run, nil
}

func (g *Guard) readOpenRecord(path, id string, number int) (openRecordDisk, time.Time, error) {
	data, _, err := safepath.ReadRegularFile(path)
	if err != nil {
		return openRecordDisk{}, time.Time{}, err
	}
	return decodeOpenRecord(data, id, number)
}

// takeStoppedRestores puts each stopped restore into the history, so that revert can undo it. It
// writes no target. Close removes the records, so that a command which stops before then leaves
// the message to the next one. A preview only reads.
func (g *Guard) takeStoppedRestores(ctx context.Context) error {
	runs, closed, err := g.readOpenRuns()
	if err != nil {
		return err
	}
	if !g.preview {
		for _, folder := range closed {
			g.removeRecordFolder(folder)
		}
	}
	for _, run := range runs {
		folder := filepath.Join(g.openFolder(), run.id)
		if run.newer {
			g.stopped = append(g.stopped, StoppedRestore{RunID: run.runID, StartedAt: run.started, Newer: folder})
			continue
		}
		if len(run.entries) == 0 && len(run.damaged) == 0 && !run.unreadable {
			if !g.preview {
				g.removeRecordFolder(folder)
			}
			continue
		}
		if len(run.entries) > 0 {
			if !g.preview {
				g.removeOwnedTemporaries(ctx, run)
			}
			if err := g.settleStoppedRun(ctx, run); err != nil {
				return fmt.Errorf("the journal of a restore that stopped early cannot be written: %w", err)
			}
		}
		stopped := StoppedRestore{RestoreRunID: run.restoreRunID, RunID: run.runID, StartedAt: run.started, Undone: run.undone}
		for _, entry := range run.entries {
			if !entry.finished && !slices.Contains(stopped.Unfinished, entry.entry.TargetPath) {
				stopped.Unfinished = append(stopped.Unfinished, entry.entry.TargetPath)
			}
		}
		for _, name := range run.damaged {
			stopped.Damaged = append(stopped.Damaged, g.damagedPath(run, name))
		}
		if run.unreadable {
			stopped.Damaged = []string{folder + unreadableSuffix}
		}
		if !run.undone || len(stopped.Damaged) > 0 {
			g.reportStopped(stopped)
		}
		g.toClose = append(g.toClose, run)
	}
	return nil
}

// reportStopped keeps one report for each run: a run can have records of its entries and of its
// config sets.
func (g *Guard) reportStopped(stopped StoppedRestore) {
	for index := range g.stopped {
		known := &g.stopped[index]
		if stopped.RestoreRunID == "" || known.RestoreRunID != stopped.RestoreRunID || known.Newer != "" {
			continue
		}
		for _, target := range stopped.Unfinished {
			if !slices.Contains(known.Unfinished, target) {
				known.Unfinished = append(known.Unfinished, target)
			}
		}
		known.LeftValues = append(known.LeftValues, stopped.LeftValues...)
		known.Damaged = append(known.Damaged, stopped.Damaged...)
		known.Undone = known.Undone && stopped.Undone
		return
	}
	g.stopped = append(g.stopped, stopped)
}

// StoppedRestores returns the restores that stopped early and that this command is the first
// one to report.
func (g *Guard) StoppedRestores() []StoppedRestore { return slices.Clone(g.stopped) }

// settleStoppedRun registers the journal of run, unless a journal of its records is registered
// already. On a preview it only finds out what the journal holds.
func (g *Guard) settleStoppedRun(ctx context.Context, run *openRun) error {
	members, err := g.legacyMembersLocked()
	if err != nil {
		return err
	}
	logsDir, err := resolveLegacyJournalIdentity(run.journal.LogsDir, g.boundary)
	if err != nil {
		return err
	}
	if !g.preview {
		g.removeJournalTemporaries(logsDir)
	}
	if run.journalPath, run.journalData, err = g.findRunJournal(logsDir, run); err != nil {
		return err
	}
	for _, member := range members {
		path, err := resolveLegacyJournalIdentity(member.JournalPath, g.boundary)
		if err != nil {
			return err
		}
		// An older engine that found the journal registered it under a run of its own.
		if (member.RestoreRunID != run.restoreRunID || member.MutationOrdinal != run.ordinal) &&
			(run.journalPath == "" || path != run.journalPath) {
			continue
		}
		run.journalData = nil
		run.undone, err = memberReverted(
			filepath.Join(g.legacyReverts, member.MemberID+".json"), StoreMemberLegacy, member.MemberID, member.MemberDigest, g.boundary,
		)
		return err
	}
	if run.journalPath == "" {
		if run.journalData, err = encodeRunJournal(run, nil, run.started); err != nil {
			return err
		}
	}
	if g.preview {
		run.journalPath = cmp.Or(run.journalPath, filepath.Join(logsDir, restoreJournalName(run.runID)))
		g.unregistered = append(g.unregistered, run)
		return nil
	}
	if run.journalPath == "" {
		if run.journalPath, err = g.publishRestoreJournal(run, run.journalData); err != nil {
			return err
		}
	}
	_, err = g.registerLegacyJournalLocked(run.journalPath, run)
	return err
}

// findRunJournal returns the journal that an earlier command wrote from the records of run.
func (g *Guard) findRunJournal(logsDir string, run *openRun) (string, []byte, error) {
	entries, err := os.ReadDir(logsDir)
	if os.IsNotExist(err) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	prefix := strings.TrimSuffix(restoreJournalName(run.runID), ".json")
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), prefix) || filepath.Ext(entry.Name()) != ".json" || !entry.Type().IsRegular() {
			continue
		}
		path := filepath.Join(logsDir, entry.Name())
		if err := validateBoundaryHostIO(g.boundary, path); err != nil {
			return "", nil, err
		}
		data, _, err := safepath.ReadRegularFile(path)
		if err != nil {
			return "", nil, err
		}
		if journal, err := restore.ParseJournal(data); err == nil && journal.OpenRecordsID == run.id {
			return path, data, nil
		}
	}
	return "", nil, nil
}

// legacyMembersLocked returns every registered journal, also the ones that are undone.
func (g *Guard) legacyMembersLocked() ([]legacyMemberDisk, error) {
	entries, err := os.ReadDir(g.legacyMembers)
	if err != nil {
		return nil, fmt.Errorf("read registered legacy member store: %w", err)
	}
	var members []legacyMemberDisk
	for _, entry := range entries {
		id, isRecord := strings.CutSuffix(entry.Name(), ".json")
		if !isRecord || !isOpaqueStoreID(id) {
			continue
		}
		disk, err := g.loadLegacyMemberByID(id)
		if err != nil {
			return nil, fmt.Errorf("read registered legacy member %q: %w", id, err)
		}
		members = append(members, disk)
	}
	return members, nil
}

// damagedPath is where a record that cannot be used is kept.
func (g *Guard) damagedPath(run *openRun, name string) string {
	return filepath.Join(g.damagedFolder(), run.id+"-"+name)
}

// closeStoppedRestores ends the report of the stopped restores. A failure leaves the records, so
// the next command reports them again.
func (g *Guard) closeStoppedRestores() {
	for _, run := range g.toClose {
		if g.keepDamagedRecords(run) == nil {
			g.closeOpenRun(run)
		}
	}
	g.toClose = nil
}

func (g *Guard) keepDamagedRecords(run *openRun) error {
	if run.unreadable {
		// The system does not let a folder that this user may not write move to another one.
		folder := filepath.Join(g.openFolder(), run.id)
		if err := os.Rename(folder, folder+unreadableSuffix); err != nil {
			return err
		}
		return syncDurableDirectory(g.openFolder())
	}
	if len(run.damaged) == 0 {
		return nil
	}
	if err := ensureStoreDirectory(g.boundary, g.damagedFolder()); err != nil {
		return err
	}
	for _, name := range run.damaged {
		source, kept := filepath.Join(g.openFolder(), run.id, name), g.damagedPath(run, name)
		data, _, err := safepath.ReadRegularFile(source)
		if err == nil {
			// A copy, so that a command which is stopped here leaves the message to the next one.
			if err := safepath.AtomicWriteFile(kept, data, 0o600); err != nil {
				return err
			}
			continue
		}
		if err := os.Rename(source, kept); err != nil {
			return err
		}
	}
	return syncDurableDirectory(g.damagedFolder())
}

// removeOwnedTemporaries removes the temporary files that the stopped run left beside its
// unfinished targets, inside a target that is a folder, and in the folder for its copies. Files of any
// other name stay.
func (g *Guard) removeOwnedTemporaries(ctx context.Context, run *openRun) {
	if g.boundary != nil {
		return // The storage of a validation run is disposable, and its names carry no ID.
	}
	prefix := safepath.OwnedTemporaryPrefix(run.restoreRunID)
	for _, entry := range run.entries {
		target := entry.entry.TargetPath
		if entry.finished || strings.HasPrefix(entry.entry.RestoreType, "registry-") || !filepath.IsAbs(target) {
			continue
		}
		removeTemporaries(ctx, target, prefix)
	}
	copies := filepath.Join(filepath.Dir(filepath.Dir(g.storeRoot)), "backups", run.runID)
	removeTemporaries(ctx, filepath.Join(copies, prefix), prefix)
	_ = os.Remove(copies) // it stays when it has copies
}

// removeTransactionTemporaries removes the ones that a stopped command left for a config set, so that
// none of them counts as an edit.
func (g *Guard) removeTransactionTemporaries(ctx context.Context, plan *generationRevertPlan) {
	if g.boundary != nil {
		return // as above
	}
	for _, action := range plan.actions {
		if action.Kind != ActionRegistrySet && action.Kind != ActionDesktopValue {
			removeTemporaries(ctx, action.Target, transactionTemporaryPrefix(ctx))
		}
	}
}

// removeTemporaries removes the regular files with prefix beside target and inside it. It
// follows no link and reports nothing: a file that stays does no harm.
func removeTemporaries(ctx context.Context, target, prefix string) {
	remove := func(path string, entry os.DirEntry) {
		if entry.Type().IsRegular() && strings.HasPrefix(entry.Name(), prefix) {
			_ = os.Remove(path)
		}
	}
	parent := filepath.Dir(target)
	if rejectExistingTargetLinks(parent) != nil {
		return
	}
	beside, _ := os.ReadDir(parent)
	for _, entry := range beside {
		remove(filepath.Join(parent, entry.Name()), entry)
	}
	if info, err := os.Lstat(target); err != nil || !info.IsDir() || isLinkOrReparse(info) {
		return
	}
	_ = filepath.WalkDir(target, func(path string, entry os.DirEntry, err error) error {
		if ctx.Err() != nil {
			return filepath.SkipAll
		}
		if err == nil {
			remove(path, entry)
		}
		return nil
	})
}
