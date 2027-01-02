// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package personalfiles takes the documents and photos of a person along on a disk, brings
// them to another computer, and takes them back there.
//
// It never changes, moves or deletes a file on the old computer, and never replaces one on
// the new computer. The disk is not trusted: see splitPath, checkStored and the limits here.
package personalfiles

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// Limits for what the engine reads from a disk that anybody can have written.
const (
	maxLineBytes  = 1 << 18
	maxListBytes  = 2 << 30
	maxListsBytes = 16 << 30
	maxLists      = 100_000
	maxRunIDs     = 100 // that files places names for one copy
	maxVersions   = 100
	maxFolders    = 1000 // copies on one disk
)

// Limits for what the lists of one copy take in memory. Only a test changes them.
// maxNamesBytes counts everything that stays: the names, the versions, the places and the
// first lines, each with what holds it.
var (
	maxPaths      int64 = 2_000_000
	maxNamesBytes int64 = 512 << 20
)

// What one version of a file, and one list or place, take in memory beside their names.
const (
	versionBytes = 128
	headBytes    = 1024
)

const listFormat = "endstate-files"

// ErrTooLarge says that the lists on the disk are larger than any that the engine writes.
var ErrTooLarge = errors.New("the lists on the disk are too large")

// record is one line of a list. The first one says whose list it is; then there is one for
// each chosen file, and one for each place of which a part does not come along; at the end
// stands the check, also when the run could make none. A list without that last line is one of
// a run that stopped.
type record struct {
	Type string `json:"type"` // list, left, file, check

	Format   string            `json:"format,omitempty"`
	Version  int               `json:"version,omitempty"`
	Run      string            `json:"run,omitempty"`
	Computer string            `json:"computer,omitempty"`
	Account  string            `json:"account,omitempty"`
	System   string            `json:"system,omitempty"`
	Date     string            `json:"date,omitempty"`
	Chosen   *Count            `json:"chosen,omitempty"`
	Added    map[string]string `json:"added,omitempty"` // where each folder that the person added was
	// Selected are the places of the run, each as the start of its paths. The answer of every
	// later run and of a restore speaks for them too.
	Selected []string `json:"selected,omitempty"`
	// Absent are the chosen places that were not there.
	Absent []string `json:"absent,omitempty"`
	// Connection names the time since the disk was connected; see connectionOf.
	Connection string `json:"connection,omitempty"`

	Path     string `json:"path,omitempty"`
	RawPath  string `json:"rawPath,omitempty"` // base64 of a path that is no valid text
	Stored   string `json:"stored,omitempty"`
	Size     int64  `json:"size,omitempty"`
	Modified string `json:"modified,omitempty"`
	SHA256   string `json:"sha256,omitempty"`
	CanRun   bool   `json:"canRun,omitempty"`
	Internet bool   `json:"internet,omitempty"`
	Result   string `json:"result,omitempty"`

	State string `json:"state,omitempty"` // of the check: passed, failed, not_run
	// Count is, of a left line, what does not come along; of the check, what all runs together
	// brought to the disk.
	Count *Count `json:"count,omitempty"`
}

// Count is a number of files and their size.
type Count struct {
	Files int64 `json:"files"`
	Bytes int64 `json:"bytes"`
}

func (c *Count) add(size int64) {
	c.Files++
	if size > 0 && c.Bytes+size >= c.Bytes {
		c.Bytes += size
	}
}

const (
	resultCopied = "copied"
	resultKept   = "kept"
)

var crcTable = crc32.MakeTable(crc32.Castagnoli)

// encodeRecord gives the line of r. The number at its end shows a line that the disk damaged
// but that still reads as JSON.
func encodeRecord(r any) ([]byte, error) {
	body, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	line := fmt.Appendf(body[:len(body)-1:len(body)-1], `,"crc":"%08x"}`, crc32.Checksum(body, crcTable))
	if len(line) >= maxLineBytes {
		return nil, fmt.Errorf("an entry of %d bytes is too long", len(line))
	}
	return append(line, '\n'), nil
}

func decodeRecord(line []byte, into any) error {
	const tail = len(`,"crc":"00000000"}`)
	if len(line) <= tail {
		return errors.New("short line")
	}
	end := line[len(line)-tail:]
	if !bytes.HasPrefix(end, []byte(`,"crc":"`)) || !bytes.HasSuffix(end, []byte(`"}`)) {
		return errors.New("line without its number")
	}
	body := append(slices.Clone(line[:len(line)-tail]), '}')
	if string(end[8:16]) != fmt.Sprintf("%08x", crc32.Checksum(body, crcTable)) {
		return errors.New("damaged line")
	}
	return json.Unmarshal(body, into)
}

// setPath puts a path into r, also one that is no valid text.
func (r *record) setPath(path string) {
	r.Path, r.RawPath = path, ""
	if !utf8.ValidString(path) {
		r.Path, r.RawPath = strings.ToValidUTF8(path, "\uFFFD"), base64.StdEncoding.EncodeToString([]byte(path))
	}
}

func (r *record) path() (string, error) {
	if r.RawPath == "" {
		return r.Path, nil
	}
	raw, err := base64.StdEncoding.DecodeString(r.RawPath)
	return string(raw), err
}

// readLines calls each for every line of a file, with nil for a line that is too long. It
// never holds more than one line.
func readLines(ctx context.Context, file io.Reader, each func(line []byte) error) error {
	reader := bufio.NewReaderSize(io.LimitReader(file, maxListBytes+1), maxLineBytes)
	var read int64
	for {
		line, err := reader.ReadSlice('\n')
		read += int64(len(line))
		tooLong := errors.Is(err, bufio.ErrBufferFull)
		for errors.Is(err, bufio.ErrBufferFull) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			var more []byte
			more, err = reader.ReadSlice('\n')
			read += int64(len(more))
		}
		if err != nil && err != io.EOF {
			return err
		}
		if read > maxListBytes {
			return ErrTooLarge
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		switch whole := err == nil; {
		case tooLong:
			line = nil
		case whole:
			line = line[:len(line)-1]
		case len(line) == 0:
			return nil
		}
		if failed := each(line); failed != nil {
			return failed
		}
		if err == io.EOF {
			return nil
		}
	}
}

func listName(number int) string  { return fmt.Sprintf("files-%04d.jsonl", number) }
func setupName(number int) string { return fmt.Sprintf("setup-%04d.endstate", number) }

func numberIn(name, prefix, suffix string) (int, bool) {
	digits, ok := strings.CutPrefix(name, prefix)
	if digits, ok = cutSuffixIf(digits, suffix, ok); !ok || len(digits) < 4 || len(digits) > 9 {
		return 0, false
	}
	number, err := strconv.Atoi(digits)
	if err != nil || number < 1 || digits != fmt.Sprintf("%04d", number) {
		return 0, false
	}
	return number, true
}

func cutSuffixIf(value, suffix string, ok bool) (string, bool) {
	if !ok {
		return value, false
	}
	return strings.CutSuffix(value, suffix)
}

// version is one content that a path had, as a list tells it.
type version struct {
	stored   string
	size     int64
	modified time.Time
	sha256   [32]byte
	canRun   bool
	internet bool
	run      int // the number of the newest list that holds it
	written  int // the number of the list whose run wrote it to the disk
	mark     mark
}

// mark says what a new run knows of the newest version of a path.
type mark uint8

const (
	markNone  mark = iota
	markFound      // the file is on this computer, but this run does not bring it
	markTaken      // it stands in the list of this run
)

// parseVersion reads an entry for a file that is on the disk, and refuses unsafe names.
func parseVersion(r *record, number int) (string, version, error) {
	path, err := r.path()
	if err != nil {
		return "", version{}, err
	}
	names, err := splitPath(path)
	if err != nil {
		return "", version{}, err
	}
	if err := checkStored(r.Stored); err != nil {
		return "", version{}, err
	}
	if strings.Count(r.Stored, "/") != len(names)-1 || r.Size < 0 {
		return "", version{}, errUnsafeEntry
	}
	v := version{stored: r.Stored, size: r.Size, canRun: r.CanRun, internet: r.Internet, run: number, written: number}
	sum, err := hex.DecodeString(r.SHA256)
	if err != nil || len(sum) != len(v.sha256) {
		return "", version{}, errUnsafeEntry
	}
	copy(v.sha256[:], sum)
	if v.modified, err = time.Parse(time.RFC3339Nano, r.Modified); err != nil {
		return "", version{}, errUnsafeEntry
	}
	return path, v, nil
}

func (v version) record(path, result string) record {
	r := record{Type: "file", Stored: v.stored, Size: v.size, Modified: v.modified.UTC().Format(time.RFC3339Nano),
		SHA256: hex.EncodeToString(v.sha256[:]), CanRun: v.canRun, Internet: v.internet, Result: result}
	r.setPath(path)
	return r
}

// listHead is what the first line and the end of one list say.
type listHead struct {
	Number int
	record
	readable bool
	state    string // of the check
	ended    bool   // the run came to its end
}

// copyIndex is everything that the lists of one copy say.
type copyIndex struct {
	folder string
	lists  []listHead // from the oldest to the newest
	files  map[string][]version
	// refused are entries with a path that leaves its folder, and the like.
	refused int64
	// Of the newest list: entries that nobody can read, and chosen files that are not on the
	// disk, by reason.
	damaged   int64
	notCopied map[string]Count
	listed    int64 // files in the newest list, whatever their result is
	names     int64 // bytes, to hold the limit
	last      int   // the highest number of a run that left something here
	// ended says of each list, by its number, that the run came to its end. Everything that
	// such a list names is on the disk, whatever happened to the computer afterwards.
	ended map[int]bool
	// What earlier runs left open, by place.
	open    map[string]map[string]openCount
	covered map[string]int // the newest run that came to its end for a place
	absent  map[string]int // the newest run that did not find a place
	lost    int            // the newest list that nobody can read, or that is not there
	lostWhy string
	// connected says of each list of this computer, by its number, how the disk was connected.
	connected map[int]string
}

func newIndex(folder string) *copyIndex {
	return &copyIndex{folder: folder, files: map[string][]version{}, notCopied: map[string]Count{}, ended: map[int]bool{},
		open: map[string]map[string]openCount{}, covered: map[string]int{}, absent: map[string]int{}, connected: map[int]string{}}
}

func (x *copyIndex) newest() *listHead {
	if len(x.lists) == 0 {
		return nil
	}
	return &x.lists[len(x.lists)-1]
}

// listNumbers gives the numbers of the lists in folder, from the oldest to the newest.
func listNumbers(folder string) ([]int, error) {
	numbers, _, err := runNumbers(folder)
	return numbers, err
}

// runNumbers gives the lists too, and the highest number that a list or a setup file has.
func runNumbers(folder string) (numbers []int, last int, err error) {
	err = eachEntry(folder, func(entry os.DirEntry) error {
		if number, ok := numberIn(entry.Name(), "setup-", ".endstate"); ok {
			last = max(last, number)
		}
		if number, ok := numberIn(entry.Name(), "files-", ".jsonl"); ok && entry.Type().IsRegular() {
			last = max(last, number)
			if numbers = append(numbers, number); len(numbers) > maxLists {
				return ErrTooLarge
			}
		}
		return nil
	})
	slices.Sort(numbers)
	return numbers, last, err
}

// eachEntry calls each for every entry of folder and holds only some of them at a time.
func eachEntry(folder string, each func(os.DirEntry) error) error {
	file, err := os.Open(folder)
	if err != nil {
		return err
	}
	defer file.Close()
	for {
		entries, err := file.ReadDir(256)
		for _, entry := range entries {
			if failed := each(entry); failed != nil {
				return failed
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func openList(folder string, number int) (*os.File, int64, error) {
	path := filepath.Join(folder, listName(number))
	info, err := os.Lstat(path)
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() || safepath.IsLinkOrReparse(info) {
		return nil, 0, safepath.ErrLinkUnsupported
	}
	if info.Size() > maxListBytes {
		return nil, 0, ErrTooLarge
	}
	file, err := os.Open(path)
	return file, info.Size(), err
}

var errStop = errors.New("enough")

// readHead reads only the first line of a list.
func readHead(ctx context.Context, folder string, number int) (listHead, error) {
	head := listHead{Number: number, state: checkNotRun}
	file, _, err := openList(folder, number)
	if err != nil {
		return head, err
	}
	defer file.Close()
	err = readLines(ctx, file, func(line []byte) error {
		head.setHead(line)
		return errStop
	})
	if err == errStop {
		err = nil
	}
	return head, err
}

func (h *listHead) setHead(line []byte) {
	var r record
	if line == nil || decodeRecord(line, &r) != nil || r.Type != "list" || r.Format != listFormat || r.Version != 1 || !validRunID(r.Run) {
		return
	}
	if r.Chosen == nil || r.Chosen.Files < 0 || r.Chosen.Bytes < 0 {
		r.Chosen = &Count{}
	}
	h.record, h.readable = r, true
}

// readCopy reads all lists of a copy. The newest entry of a path wins, by the number of its
// list. A line that cannot be read counts for its one file only. The folders that the person
// added stay in memory only for a list of which ours says that this computer wrote it.
func readCopy(ctx context.Context, folder string, ours func(*listHead) bool) (*copyIndex, error) {
	x := newIndex(folder)
	numbers, last, err := runNumbers(folder)
	if err != nil {
		return nil, err
	}
	x.last = last
	var total int64
	for i, number := range numbers {
		if before := i; before == 0 && number > 1 || before > 0 && numbers[i-1] != number-1 {
			x.lost, x.lostWhy = number-1, openMissing
		}
		file, size, err := openList(folder, number)
		if errors.Is(err, safepath.ErrLinkUnsupported) {
			x.lists = append(x.lists, listHead{Number: number, state: checkNotRun})
			x.lost, x.lostWhy = number, openDamaged
			continue
		}
		if err != nil {
			return nil, err
		}
		if total += size; total > maxListsBytes {
			_ = file.Close()
			return nil, ErrTooLarge
		}
		err = x.readList(ctx, file, number, ours)
		_ = file.Close()
		if err != nil {
			return nil, err
		}
	}
	if len(numbers) > 0 && last > numbers[len(numbers)-1] {
		x.lost, x.lostWhy = last, openMissing
	}
	return x, nil
}

func (x *copyIndex) take(bytes int) error {
	if x.names += int64(bytes); x.names > maxNamesBytes {
		return ErrTooLarge
	}
	return nil
}

func (x *copyIndex) readList(ctx context.Context, file io.Reader, number int, ours func(*listHead) bool) error {
	head := listHead{Number: number, state: checkNotRun}
	x.damaged, x.listed = 0, 0
	clear(x.notCopied)
	own := map[string]map[string]openCount{} // what this run left open
	refused := x.refused
	first := true
	err := readLines(ctx, file, func(line []byte) error {
		if first {
			first = false
			if head.setHead(line); !head.readable {
				x.damaged++
			}
			if ours == nil || !ours(&head) {
				head.Added, head.Connection = nil, ""
			}
			bytes := headBytes + len(head.Connection)
			for name, from := range head.Added {
				bytes += len(name) + len(from) + versionBytes
			}
			for _, start := range slices.Concat(head.Selected, head.Absent) {
				bytes += len(start) + versionBytes
			}
			return x.take(bytes)
		}
		var r record
		if line == nil || decodeRecord(line, &r) != nil {
			x.damaged++
			return nil
		}
		return x.addRecord(&head, own, &r)
	})
	x.lists = append(x.lists, head)
	x.ended[number], x.connected[number] = head.ended, head.Connection
	x.settle(&head, own, x.damaged+x.refused-refused)
	return err
}

func (x *copyIndex) addRecord(head *listHead, own map[string]map[string]openCount, r *record) error {
	switch {
	case r.Type == "check" && r.Path != "":
		return x.leaveOpen(own, r, failedReason(r.Result), 1)
	case r.Type == "check":
		if head.ended = r.State == checkPassed || r.State == checkFailed || r.State == checkNotRun; head.ended {
			head.state = r.State
		}
	case r.Type == "left":
		files, reason := int64(1), leftReason(r.Result)
		if r.Count != nil {
			if files = r.Count.Files; files < 0 {
				x.damaged++
				return nil
			}
		}
		if reason == ReasonPlaceMissing {
			files = -1 // nobody can say how many it holds
		}
		return x.leaveOpen(own, r, reason, files)
	case r.Type == "file" && (r.Result == resultCopied || r.Result == resultKept):
		path, v, err := parseVersion(r, head.Number)
		if err != nil {
			x.refused++
			return nil
		}
		if old := x.files[path]; r.Result == resultKept && len(old) > 0 && old[0].stored == v.stored && old[0].size == v.size && old[0].sha256 == v.sha256 {
			v.written = old[0].written
		}
		return x.add(path, v)
	case r.Type == "file":
		x.listed++
		reason := knownReason(r.Result)
		count := x.notCopied[reason]
		count.add(r.Size)
		x.notCopied[reason] = count
		return x.leaveOpen(own, r, reason, 1)
	default:
		x.damaged++
	}
	return nil
}

// add puts a version before the earlier ones of its path.
func (x *copyIndex) add(path string, v version) error {
	old, known := x.files[path]
	if !known {
		if int64(len(x.files)) >= maxPaths {
			return ErrTooLarge
		}
		x.names += int64(len(path)) + versionBytes
	}
	if v.stored == path { // share the text
		v.stored = path
	}
	if known && old[0].stored == v.stored {
		v.stored = old[0].stored
	} else {
		x.names += int64(len(v.stored))
	}
	if !known || old[0].run != v.run {
		x.listed++
	}
	versions := make([]version, 1, len(old)+1)
	versions[0] = v
	for _, o := range old {
		if (o.sha256 != v.sha256 || o.size != v.size || o.stored != v.stored) && len(versions) < maxVersions {
			versions = append(versions, o)
		}
	}
	x.files[path] = versions
	return x.take(versionBytes * (len(versions) - len(old)))
}
