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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
)

// SnapshotApp represents one installed application from winget list.
type SnapshotApp struct {
	Name                       string
	ID                         string
	Version                    string
	Source                     string
	InventoryLocalIdentifiers  []string
	InventoryRelationshipKnown bool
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
	if errors.Is(exitError(err), ErrNoSource) {
		return nil, err
	}
	if err != nil && len(out) > 0 {
		// winget may exit non-zero but still produce valid stdout.
		return out, nil
	}
	return out, err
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
var ErrNoSource = errors.New("Winget does not have this source")

// exitError is err, or ErrNoSource for a program that ended with one of its exit codes.
func exitError(err error) error {
	var ended interface{ ExitCode() int }
	if errors.As(err, &ended) {
		switch uint32(ended.ExitCode()) {
		case 0x8A150012, 0x8A15003A: // no source has the name, or a policy blocks it
			return ErrNoSource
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

// list runs one form of winget list.
func (r Reader) list(args ...string) ([]byte, error) {
	args = append([]string{"list"}, args...)
	if !r.looks {
		out, err := ExecCommand(r.context(), "winget", append(args, "--accept-source-agreements", "--disable-interactivity")...)
		return out, exitError(err)
	}
	out, err := r.lookFor(args)
	if errors.Is(err, ErrNoSource) {
		return nil, err
	}
	if err != nil && out != "" {
		return []byte(out), nil // as in defaultExecCommand
	}
	return []byte(out), err
}

// TakeSnapshotSource lists installed packages from one explicit built-in
// WinGet source. It never enumerates third-party or font sources.
func TakeSnapshotSource(source string) ([]SnapshotApp, error) { return Reader{}.List(source) }

// List is TakeSnapshotSource with this reader.
func (r Reader) List(source string) ([]SnapshotApp, error) {
	source = strings.ToLower(strings.TrimSpace(source))
	output, err := r.list("--source", source)
	if err != nil {
		var execErr *exec.Error
		if errors.As(err, &execErr) && errors.Is(execErr.Err, exec.ErrNotFound) {
			return nil, err
		}
		// winget may return non-zero exit code but still produce output.
		// If we got output, try to parse it.
		if len(output) == 0 {
			return nil, err
		}
	}

	return parseWingetList(output)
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

// notSearched is the sentence in which winget export says that it could not search a source for each
// app. It then writes the other apps and ends with 0. The sentence is translated, but ends with the
// name of the source in each language. Of the other sentences of this command, only notUpdated does.
var notSearched = regexp.MustCompile(`(?m)[:：.][ \x{A0}]+'?(winget|msstore)'?[ \r]*$`)

// notUpdated is the sentence before the name of a source that Winget could not bring up to date, in its
// languages. Without a network, Winget searches the index that it has, and then the list is complete.
var notUpdated = regexp.MustCompile(`(?m)^.*(?:Failed in attempting to update the source|Fehler beim Versuch, die Quelle zu aktualisieren|Error al intentar actualizar el origen|Échec de la tentative de mise à jour de la source|Non è stato possibile aggiornare l'origine|ソースを更新できませんでした|원본을 업데이트하지 못했습니다|Falha ao tentar atualizar a origem|Не удалось обновить источник|尝试更新源失败|嘗試更新來源失敗).*$`)

// Export runs `winget export` for one source and returns the packages with their IDs and versions. The
// source keeps the Microsoft Store apps out of the list of winget. When Winget wrote only a part of the
// list, Export returns that part and driver.ErrUpdatesUnreachable.
func (r Reader) Export(source string) ([]SnapshotApp, error) {
	source = strings.ToLower(strings.TrimSpace(source))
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
		out, err = ExecCommandWithFile(r.context(), tmpFile, "winget", "export",
			"--source", source,
			"--accept-source-agreements",
			"--disable-interactivity",
			"--include-versions",
			"-o", tmpFile)
	} else {
		out, err = r.lookFor([]string{"export", "--source", source, "--include-versions", "-o", tmpFile})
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
	if err == nil && slices.ContainsFunc(notSearched.FindAllStringSubmatch(notUpdated.ReplaceAllString(out, ""), -1), func(found []string) bool { return found[1] == source }) {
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
	if err != nil {
		return nil, err
	}
	return parseWingetDetails(out), nil
}

var arpLocalIdentifier = regexp.MustCompile(`ARP\\(?:Machine|User)\\(?i:X64|X86|ARM64)\\[^\r\n]+`)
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

// parseWingetList parses the tabular output of `winget list`.
//
// The expected format is:
//
//	Name                             Id                                Version        Source
//	---------------------------------------------------------------------------------------------------------
//	Visual Studio Code               Microsoft.VisualStudioCode        1.85.0         winget
//	Git                              Git.Git                           2.43.0         winget
//
// The parser:
//  1. Scans for the header row containing "Name", "Id", "Version"
//  2. Records column start positions from the header
//  3. Skips the separator line (dashes)
//  4. Extracts fields by column positions for each data row
//
// cleanCR strips carriage-return based progress spinners from a line.
// Winget writes progress animations using \r to overwrite the same line on a
// terminal.  When captured programmatically the \r characters are preserved,
// leaving spinner garbage before the real content.  Taking everything after
// the last \r simulates what a terminal would display.
func cleanCR(line string) string {
	if i := strings.LastIndex(line, "\r"); i >= 0 {
		return line[i+1:]
	}
	return line
}

func parseWingetList(output []byte) ([]SnapshotApp, error) {
	scanner := bufio.NewScanner(bytes.NewReader(output))

	// Phase 1: Find the header row and record column positions.
	var nameCol, idCol, versionCol, sourceCol int
	versionEnd := -1 // right boundary of the Version column; -1 means end of line
	headerFound := false
	var headerLine string

	for scanner.Scan() {
		line := cleanCR(scanner.Text())

		// Look for a line containing all required column headers.
		nameIdx := strings.Index(line, "Name")
		idIdx := strings.Index(line, "Id")
		versionIdx := strings.Index(line, "Version")

		if nameIdx >= 0 && idIdx > nameIdx && versionIdx > idIdx {
			headerLine = line
			nameCol = nameIdx
			idCol = idIdx
			versionCol = versionIdx

			// Columns after Version vary by winget invocation: `--source winget`
			// drops the Source column, and an "Available" (pending-upgrade) column
			// appears whenever any listed app has an upgrade. The Version value must
			// be bounded at whichever column comes next (Available or Source),
			// otherwise it swallows that trailing column's value (e.g. capturing
			// "1.7.1   1.8.1" instead of "1.7.1"). Source, when present, is last.
			sourceIdx := strings.Index(line, "Source")
			if sourceIdx > versionIdx {
				sourceCol = sourceIdx
				versionEnd = sourceIdx
			}
			availableIdx := strings.Index(line, "Available")
			if availableIdx > versionIdx && (versionEnd < 0 || availableIdx < versionEnd) {
				versionEnd = availableIdx
			}

			headerFound = true
			break
		}
	}

	if !headerFound {
		// No header found; return empty slice (not an error — winget may have no results).
		return nil, nil
	}

	_ = headerLine

	// Phase 2: Skip the separator line (all dashes/hyphens).
	if scanner.Scan() {
		sep := strings.TrimSpace(scanner.Text())
		// Verify it looks like a separator (all dashes). If not, we still continue.
		_ = sep
	}

	// Phase 3: Parse data rows.
	var apps []SnapshotApp
	for scanner.Scan() {
		line := cleanCR(scanner.Text())

		// Skip empty lines.
		if strings.TrimSpace(line) == "" {
			continue
		}

		// Skip lines shorter than the Id column start — they're malformed.
		if len(line) < idCol+1 {
			continue
		}

		name := extractColumn(line, nameCol, idCol)
		id := extractColumn(line, idCol, versionCol)

		var version, source string
		if versionEnd >= 0 {
			version = extractColumn(line, versionCol, versionEnd)
		} else {
			version = extractColumnToEnd(line, versionCol)
		}
		if sourceCol > 0 {
			source = extractColumnToEnd(line, sourceCol)
		}

		// Skip entries with empty ID — they're not useful.
		if id == "" {
			continue
		}

		apps = append(apps, SnapshotApp{
			Name:    name,
			ID:      id,
			Version: version,
			Source:  source,
		})
	}

	return apps, nil
}

// extractColumn extracts text between column start and the next column start,
// trimming whitespace.
func extractColumn(line string, start, end int) string {
	if start >= len(line) {
		return ""
	}
	if end > len(line) {
		end = len(line)
	}
	return strings.TrimSpace(line[start:end])
}

// extractColumnToEnd extracts text from column start to end of line,
// trimming whitespace.
func extractColumnToEnd(line string, start int) string {
	if start >= len(line) {
		return ""
	}
	return strings.TrimSpace(line[start:])
}
