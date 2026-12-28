// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

// Package snapshot captures the current system state by running winget list
// and parsing the tabular output into structured SnapshotApp entries.
// Reader.Export uses winget export for authoritative package enumeration;
// TakeSnapshot (winget list) gives names and versions.
package snapshot

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
	"github.com/Artexis10/endstate/go-engine/internal/wingettable"
)

// SnapshotApp represents one installed application from winget list.
type SnapshotApp struct {
	Name                       string
	ID                         string
	Version                    string
	Source                     string
	InventoryLocalIdentifiers  []string
	InventoryRelationshipKnown bool
	StorePackage               string // as in driver.InstalledPackage
}

// ExecCommand is injectable for tests. Default runs actual command.
var ExecCommand = defaultExecCommand

// defaultExecCommand runs the real OS command. It captures stdout only;
// winget writes progress spinners to stderr which would corrupt the tabular
// output if captured together.
func defaultExecCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	out, err := query.Within(ctx, exec.Command)(name, args...).Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return out, err // Winget writes its errors to stdout, so out alone says nothing
}

// RuntimePatterns lists winget IDs that represent runtime/framework packages
// rather than user-installed applications. Capture filters these out unless
// --include-runtimes is set.
var RuntimePatterns = []string{
	"Microsoft.VCRedist.*",
	"Microsoft.VCLibs.*",
	"Microsoft.UI.Xaml.*",
	"Microsoft.DotNet.*",
	"Microsoft.WindowsAppRuntime.*",
	"Microsoft.DirectX.*",
}

// StoreIdPatterns lists regex patterns for Microsoft Store IDs (not winget-sourced).
// Capture filters these out unless --include-store-apps is set.
var StoreIdPatterns = []string{
	`^9[A-Z0-9]{10,}$`,
	`^XP[A-Z0-9]{10,}$`,
}

// compiledRuntimePatterns caches compiled regexps for RuntimePatterns.
var compiledRuntimePatterns []*regexp.Regexp

// compiledStorePatterns caches compiled regexps for StoreIdPatterns.
var compiledStorePatterns []*regexp.Regexp

func init() {
	for _, p := range RuntimePatterns {
		compiledRuntimePatterns = append(compiledRuntimePatterns, regexp.MustCompile("^"+p+"$"))
	}
	for _, p := range StoreIdPatterns {
		compiledStorePatterns = append(compiledStorePatterns, regexp.MustCompile(p))
	}
}

// IsRuntimePackage returns true if the winget ID matches a runtime/framework pattern.
func IsRuntimePackage(wingetID string) bool {
	for _, re := range compiledRuntimePatterns {
		if re.MatchString(wingetID) {
			return true
		}
	}
	return false
}

// IsStoreID returns true if the winget ID matches a Microsoft Store ID pattern.
func IsStoreID(wingetID string) bool {
	for _, re := range compiledStorePatterns {
		if re.MatchString(wingetID) {
			return true
		}
	}
	return false
}

// TakeSnapshot runs `winget list --source winget --accept-source-agreements`
// and parses the tabular output into a slice of SnapshotApp.
func TakeSnapshot() ([]SnapshotApp, error) {
	return TakeSnapshotSource("winget")
}

// Reader asks Winget for the installed packages. The zero value is for a run that the person
// starts to save, install or check something. It accepts the agreements of the sources.
type Reader struct {
	ctx   context.Context
	looks bool
}

// Looking returns the reader for a command that only looks. It accepts no agreement for the
// person, so a source that waits for one gives driver.ErrUpdatesNeedPersonalAnswer. When ctx
// ends, it ends Winget and returns the error of ctx.
func Looking(ctx context.Context) Reader { return Reader{ctx: ctx, looks: true} }

// Within returns the zero Reader with an end: it ends Winget with ctx, like Looking.
func Within(ctx context.Context) Reader { return Reader{ctx: ctx} }

func (r Reader) context() context.Context {
	if r.ctx == nil {
		return context.Background()
	}
	return r.ctx
}

// ErrNoSource means that Winget does not have a source, or that a policy forbids it.
//
//lint:ignore ST1005 the sentence begins with a name
var ErrNoSource = errors.New("Winget does not have this source")

// ErrNoInstalledApp means that Winget found no app at all on the computer. Windows always has some, so
// Winget could not read them, for example because another program uses its data.
//
//lint:ignore ST1005 the sentence begins with a name
var ErrNoInstalledApp = errors.New("Winget could not read the installed apps")

// ErrNoDetails means that Winget is older than 1.28 and cannot give the details of the apps.
var ErrNoDetails = errors.New("this Winget has no details of the apps")

var errUnreadable = errors.New("the answer of Winget cannot be read")

// Unsure goes with a list that can lack an installed app.
type Unsure struct {
	IDs []string // parts of rows that are not clear, among them each ID that Winget cut
	Err error    // why the list is not whole, nil when only IDs are missing
}

func (u *Unsure) Error() string {
	if u.Err != nil {
		return "the list of Winget is not whole: " + u.Err.Error()
	}
	return "some rows of the list of Winget are not clear"
}

func (u *Unsure) Unwrap() error { return u.Err }

// MayLack says that the app ref can be installed although the list does not have it.
func (u *Unsure) MayLack(ref string) bool {
	return u.Err != nil || slices.ContainsFunc(u.IDs, func(id string) bool { return wingettable.IsRef(id, ref) })
}

// exitError is err, or the error with a name for one of the exit codes of Winget.
func exitError(err error) error {
	var ended interface{ ExitCode() int }
	if errors.As(err, &ended) {
		switch uint32(ended.ExitCode()) {
		case 0x8A150012, 0x8A15003A: // no source has the name, or a policy blocks it
			return ErrNoSource
		case 0x8A150014:
			return ErrNoInstalledApp
		case 0x8A150002: // it does not know an option of the call
			return ErrNoDetails
		}
	}
	return err
}

type exitCode int

func (c exitCode) ExitCode() int { return int(c) }
func (c exitCode) Error() string { return fmt.Sprintf("winget ended with exit code %#x", uint32(c)) }

// runLook is a seam for tests.
var runLook = query.Run

// agreementsNotAccepted is the exit code of Winget for a source whose agreements nobody accepted.
const agreementsNotAccepted = 0x8A150046

func (r Reader) lookFor(args []string) (string, error) {
	out, code, err := runLook(r.ctx, exec.Command("winget", append(args, "--disable-interactivity")...))
	switch {
	case err != nil:
		return "", err
	case uint32(code) == agreementsNotAccepted:
		return "", driver.ErrUpdatesNeedPersonalAnswer
	case code != 0:
		return out, exitError(exitCode(code))
	}
	return out, nil
}

// ListLimit is the longest time of one list when the caller of the Reader set no end. On a new computer the
// first list also loads the index of the source, which takes long over a slow line.
const ListLimit = 10 * time.Minute

// list runs one form of winget list.
func (r Reader) list(args ...string) ([]byte, error) {
	args = append([]string{"list"}, args...)
	if !r.looks {
		ctx, cancel := r.context(), context.CancelFunc(func() {})
		if r.ctx == nil {
			ctx, cancel = context.WithTimeout(ctx, ListLimit)
		}
		defer cancel()
		out, err := ExecCommand(ctx, "winget", append(args, "--accept-source-agreements", "--disable-interactivity")...)
		if r.ctx == nil && ctx.Err() != nil {
			return nil, driver.ErrUpdatesUnreachable
		}
		return out, exitError(err)
	}
	out, err := r.lookFor(args)
	return []byte(out), err
}

// TakeSnapshotSource lists installed packages from one explicit built-in
// WinGet source. It never enumerates third-party or font sources.
func TakeSnapshotSource(source string) ([]SnapshotApp, error) { return Reader{}.Installed(source) }

// Installed lists the installed packages of one source. Beside a list that can lack one, it returns Unsure. An
// empty list without an error is an answer too: Winget read the installed apps and found none of this source
// among them. From version 1.29 on it says so itself, and before that storeOfAll finds it out for the Store.
func (r Reader) Installed(source string) ([]SnapshotApp, error) {
	source = strings.ToLower(strings.TrimSpace(source))
	output, err := r.list("--source", source)
	if ended := r.context().Err(); ended != nil {
		return nil, ended
	}
	apps, err := InstalledIn(string(output), err, source)
	if source == packagesource.MSStore && errors.Is(err, ErrNoInstalledApp) {
		if apps, reads := r.storeOfAll(); reads {
			return apps, nil
		}
	}
	return apps, err
}

// AsksOnlyItsOwn says that a question without a source goes to the community source and the Store alone. Winget
// also searches each source that a person or a company added, and that one has nothing to do with this question.
// Without a clear answer it says no.
func (r Reader) AsksOnlyItsOwn() bool {
	out, err := ExecCommand(r.context(), "winget", "source", "export", "--disable-interactivity")
	if err != nil {
		return false
	}
	known := false
	for lines := json.NewDecoder(bytes.NewReader(out)); ; known = true {
		var source struct {
			Name     string
			Explicit bool // searched only when a question names it
		}
		if err := lines.Decode(&source); err != nil {
			return known && errors.Is(err, io.EOF)
		}
		if name := strings.ToLower(source.Name); name != packagesource.Winget && name != packagesource.MSStore && !source.Explicit {
			return false
		}
	}
}

// storeOfAll gives the apps of the Store in the list of every app. reads says that Winget read the installed apps
// and searched the Store. An older Winget can end the list of a source with the same exit code when it cannot read
// the apps and when none is from that source. The list without a source tells the two apart: it has every app of
// the computer, and names the Store beside the apps from it.
func (r Reader) storeOfAll() (store []SnapshotApp, reads bool) {
	if !r.AsksOnlyItsOwn() {
		return nil, false
	}
	output, _ := r.list()
	answer := wingettable.Read(string(output))
	if r.context().Err() != nil || len(answer.Rows)+len(answer.Unclear) == 0 || wingettable.NotSearched(strings.Join(answer.Before, "\n"), packagesource.MSStore) {
		return nil, false
	}
	for _, row := range answer.Rows {
		if !strings.EqualFold(row.Source, packagesource.MSStore) {
			continue
		}
		if row.Cut() {
			return nil, false
		}
		store = append(store, SnapshotApp{Name: row.Name, ID: row.Ref, Version: row.Version, Source: row.Source})
	}
	return store, !slices.ContainsFunc(answer.Unclear, func(line string) bool { return strings.HasSuffix(strings.TrimSpace(line), packagesource.MSStore) })
}

// InstalledIn is Installed for an answer of `winget list` that the caller has. err is the error of the call.
func InstalledIn(output string, err error, source string) ([]SnapshotApp, error) {
	answer := wingettable.Read(output)
	apps, unclear := appsOf(answer)
	before := strings.Join(answer.Before, "\n")
	switch {
	case err != nil:
	case wingettable.NotSearched(before, source):
		err = driver.ErrUpdatesUnreachable
	case answer.Tables == 0 && !wingettable.ListsNoApp(before):
		err = errUnreadable
	}
	if err != nil && len(apps) == 0 {
		return nil, err
	}
	if err != nil || len(unclear) > 0 {
		return apps, &Unsure{IDs: unclear, Err: err}
	}
	return apps, nil
}

// List is Installed for a caller that only wants the names of apps that it knows already.
func (r Reader) List(source string) ([]SnapshotApp, error) {
	apps, err := r.Installed(source)
	if unsure := (*Unsure)(nil); errors.As(err, &unsure) {
		return apps, nil
	}
	return apps, err
}

func appsOf(answer wingettable.Answer) (apps []SnapshotApp, unclear []string) {
	for _, row := range answer.Rows {
		if row.Cut() {
			unclear = append(unclear, row.Ref)
			continue
		}
		if strings.HasSuffix(row.Version, "…") {
			row.Version = ""
		}
		apps = append(apps, SnapshotApp{Name: row.Name, ID: row.Ref, Version: row.Version, Source: row.Source})
	}
	for _, line := range answer.Unclear {
		unclear = append(unclear, wingettable.Mentions(line)...)
	}
	return apps, unclear
}

// wingetExportJSON mirrors the top-level structure of the file produced by
// `winget export`.  Only the fields that Endstate needs are represented.
type wingetExportJSON struct {
	Sources []wingetExportSource `json:"Sources"`
}

type wingetExportSource struct {
	SourceDetails wingetExportSourceDetails `json:"SourceDetails"`
	Packages      []wingetExportPackage     `json:"Packages"`
}

type wingetExportSourceDetails struct {
	Name string `json:"Name"`
}

type wingetExportPackage struct {
	PackageIdentifier string `json:"PackageIdentifier"`
	Version           string `json:"Version"`
}

// ExecCommandWithFile is injectable for tests that need to intercept the
// winget export command and supply a fake output file.  It receives the
// desired output file path so tests can write fixture data there.
//
// It returns what winget printed.
var ExecCommandWithFile = defaultExecCommandWithFile

func defaultExecCommandWithFile(ctx context.Context, outFile string, name string, args ...string) (string, error) {
	out, err := query.Within(ctx, exec.Command)(name, args...).Output()
	return string(out), err
}

// Export runs `winget export` for one source and returns the packages with their IDs and versions. The
// source keeps the Microsoft Store apps out of the list of winget. When Winget wrote only a part of the
// list, Export returns that part and driver.ErrUpdatesUnreachable.
//
// Without a source, Winget searches all of them at once, and names each package in one only: an app that
// two sources have is in the list of one of them.
func (r Reader) Export(source string) ([]SnapshotApp, error) {
	source = strings.ToLower(strings.TrimSpace(source))
	args, searched := []string{"export"}, []string{packagesource.Winget, packagesource.MSStore}
	if source != "" {
		args, searched = append(args, "--source", source), []string{source}
	}
	// Create a temp file atomically so the path definitely exists before
	// winget writes to it. Using os.CreateTemp avoids issues where
	// os.TempDir() resolves to a different or unwritable path (e.g. when
	// spawned as a Tauri sidecar).
	f, createErr := os.CreateTemp("", "endstate-winget-export-*.json")
	if createErr != nil {
		return nil, fmt.Errorf("creating temp file for winget export: %w", createErr)
	}
	tmpFile := f.Name()
	f.Close()
	defer os.Remove(tmpFile) //nolint:errcheck

	var out string
	var err error
	if !r.looks {
		out, err = ExecCommandWithFile(r.context(), tmpFile, "winget", append(args,
			"--accept-source-agreements",
			"--disable-interactivity",
			"--include-versions",
			"-o", tmpFile)...)
	} else {
		out, err = r.lookFor(append(args, "--include-versions", "-o", tmpFile))
	}
	if ended := r.context().Err(); ended != nil {
		return nil, ended // the file can have a part of the list
	}
	if err = exitError(err); errors.Is(err, ErrNoSource) || errors.Is(err, driver.ErrUpdatesNeedPersonalAnswer) {
		return nil, err
	}
	if err != nil {
		var execErr *exec.Error
		if errors.As(err, &execErr) && errors.Is(execErr.Err, exec.ErrNotFound) {
			return nil, err
		}
		// winget may exit non-zero but still write a valid file; check below.
	}

	data, readErr := os.ReadFile(tmpFile)
	if readErr != nil {
		// File missing and the command itself failed — surface the run error.
		if err != nil {
			return nil, err
		}
		return nil, readErr
	}
	if err != nil && len(bytes.TrimSpace(data)) == 0 {
		return nil, err
	}

	apps, err := parseWingetExport(data)
	if err == nil && slices.ContainsFunc(searched, func(source string) bool { return wingettable.NotSearched(out, source) }) { // it writes the other apps and ends with 0
		err = fmt.Errorf("winget could not search it for each app: %w", driver.ErrUpdatesUnreachable)
	}
	return apps, err
}

// Details reads WinGet 1.29's per-package details blocks. The
// field labels are localized, so only the stable "Display Name [Package.ID]"
// heading and the ARP identifier value itself are parsed.
func (r Reader) Details(source string) (map[string]SnapshotApp, error) {
	source = strings.ToLower(strings.TrimSpace(source))
	out, err := r.list("--details", "--source", source)
	if details := parseWingetDetails(out); len(details) > 0 && r.context().Err() == nil {
		return details, nil
	}
	if text := string(out); err == nil && wingettable.NotSearched(text, source) {
		err = driver.ErrUpdatesUnreachable
	} else if err == nil && !wingettable.ListsNoApp(text) {
		err = errUnreadable
	}
	return nil, err
}

var arpLocalIdentifier = regexp.MustCompile(`ARP\\(?:Machine|User)\\(?i:X64|X86|ARM64)\\[^\r\n]+`)
var storeLocalIdentifier = regexp.MustCompile(`MSIX\\([\w.~-]+)`)
var wingetDetailsOrdinal = regexp.MustCompile(`^\(\d+/\d+\)\s+`)

func parseWingetDetails(output []byte) map[string]SnapshotApp {
	result := map[string]SnapshotApp{}
	currentID, numbered := "", false
	scanner := bufio.NewScanner(bytes.NewReader(output))
	for scanner.Scan() {
		line := cleanCR(scanner.Text())
		// With several packages, each heading has its number. A field such as the publisher can end like a heading.
		if number := wingetDetailsOrdinal.MatchString(line); len(line) > 0 && line[0] != ' ' && line[0] != '\t' && (number || !numbered && currentID == "") {
			if start := strings.LastIndex(line, " ["); start > 0 && strings.HasSuffix(strings.TrimSpace(line), "]") {
				id := strings.TrimSuffix(strings.TrimSpace(line[start+2:]), "]")
				currentID, numbered = strings.TrimSpace(id), numbered || number
				key := strings.ToLower(currentID)
				evidence := result[key]
				evidence.Name = wingetDetailsOrdinal.ReplaceAllString(strings.TrimSpace(line[:start]), "")
				evidence.ID = currentID
				evidence.InventoryRelationshipKnown = true
				result[key] = evidence
				continue
			}
		}
		if currentID == "" {
			continue
		}
		if local := storeLocalIdentifier.FindStringSubmatch(line); local != nil {
			evidence := result[strings.ToLower(currentID)]
			evidence.StorePackage = cmp.Or(evidence.StorePackage, local[1])
			result[strings.ToLower(currentID)] = evidence
		}
		if local := arpLocalIdentifier.FindString(line); local != "" {
			evidence := result[strings.ToLower(currentID)]
			if !containsLocalIdentifier(evidence.InventoryLocalIdentifiers, local) {
				evidence.InventoryLocalIdentifiers = append(evidence.InventoryLocalIdentifiers, local)
			}
			result[strings.ToLower(currentID)] = evidence
		}
	}
	return result
}

func containsLocalIdentifier(identifiers []string, local string) bool {
	for _, identifier := range identifiers {
		if strings.EqualFold(strings.TrimSpace(identifier), strings.TrimSpace(local)) {
			return true
		}
	}
	return false
}

// parseWingetExport parses the JSON produced by `winget export` and returns
// one SnapshotApp per package entry.  Source is set from SourceDetails.Name.
func parseWingetExport(data []byte) ([]SnapshotApp, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}

	var export wingetExportJSON
	if err := json.Unmarshal(data, &export); err != nil {
		return nil, fmt.Errorf("parsing winget export JSON: %w", err)
	}

	var apps []SnapshotApp
	for _, source := range export.Sources {
		sourceName := source.SourceDetails.Name
		for _, pkg := range source.Packages {
			id := strings.TrimSpace(pkg.PackageIdentifier)
			if id == "" {
				continue
			}
			apps = append(apps, SnapshotApp{
				ID:      id,
				Source:  sourceName,
				Version: strings.TrimSpace(pkg.Version),
			})
		}
	}

	return apps, nil
}

// cleanCR strips carriage-return based progress spinners from a line.
// Winget writes progress animations using \r to overwrite the same line on a
// terminal.  When captured programmatically the \r characters are preserved,
// leaving spinner garbage before the real content.  Taking everything after
// the last \r simulates what a terminal would display.
func cleanCR(line string) string {
	line = strings.TrimSuffix(line, "\r")
	if i := strings.LastIndex(line, "\r"); i >= 0 {
		return line[i+1:]
	}
	return line
}
