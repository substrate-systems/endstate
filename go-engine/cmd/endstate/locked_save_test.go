// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/lockedsave"
)

// lockedInputs has a row for each option with a value and each subcommand with one, of every command.
// true: the command reads the content of a save there, so a locked one is refused with SAVE_LOCKED.
// An option without a row fails the test. Give a new one a row, and add it to savePath when it is true.
var lockedInputs = map[string]bool{
	"plan --manifest":                  true,
	"apply --manifest":                 true,
	"verify --manifest":                true,
	"restore --manifest":               true,
	"scan --manifest":                  true,
	"capture --manifest":               true, // capture --update reads it
	"export-config --manifest":         true,
	"validate-export --manifest":       true,
	"schedule enable --manifest":       true,
	"rebuild --from":                   true,
	"saves keep --from":                true,
	"profile validate":                 true,
	"profile inspect":                  true,
	"capture --profile":                false, // a name for the output
	"backup push --profile":            false, // carries the file as it is
	"backup estimate --profile":        false, // the same
	"lock --from":                      false, // has its own look at the file
	"unlock --from":                    false,
	"import --path":                    false, // a list of another program
	"install-updates --from":           false, // the answer of updates
	"saves keep --locked":              false, // has to be a locked one, and only its place counts
	"catalog-plan --bundle":            false, // a file of the catalogue
	"apply --links":                    false, // what the person approved
	"rebuild --links":                  false, // the same
	"links look":                       false, // the address of a download, or the number of an app
	"links add":                        false,
	"links answer":                     false,
	"links remove":                     false,
	"links forget":                     false,
	"backup pull --to":                 false, // these write
	"backup signup --save-recovery-to": false,
	"backup claim --save-recovery-to":  false,
	"import --out":                     false,
	"capture --out":                    false,
	"lock --out":                       false,
	"unlock --out":                     false,
}

// inputNames are the values that name no file of a person.
var inputNames = regexp.MustCompile(`^(--(choices|expect-manifest-hash|only|install-added|remove-apps|exclude|without-kept|restore-filter|restore-target|driver|name|target|approve|ref|run-id|last|to|id|stop-file|email|token|backup-id|version-id|interval|time|root|state-root|artifact-sha|save-changes|export|events|program|sha256|signer|page)|path)$`)

// documentedInputs gives the options with a value and the subcommands with one, as the help lists
// them: "command option", with the subcommand between them where the help has one for each line.
func documentedInputs(command string) (inputs []string) {
	withValue := regexp.MustCompile(`(--[a-z][a-z-]*) <`)
	add := func(prefix, text string) {
		for _, option := range withValue.FindAllStringSubmatch(text, -1) {
			inputs = append(inputs, prefix+" "+option[1])
		}
	}
	usage := commandUsage(command)
	if usage == usageText {
		return nil
	}
	if !strings.Contains(usage, "\nSubcommands:\n") {
		add(command, usage)
		return inputs
	}
	_, lines, _ := strings.Cut(usage, "\nSubcommands:\n")
	lines, _, _ = strings.Cut(lines, "\n\n")
	for _, line := range strings.Split(lines, "\n") {
		words := strings.Fields(line)
		if !strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "   ") || len(words) == 0 {
			continue // goes on with the text of the line before
		}
		add(command+" "+words[0], line)
		if len(words) > 1 && strings.HasPrefix(words[1], "<") {
			inputs = append(inputs, command+" "+words[0])
		}
	}
	return inputs
}

func TestEveryOptionSaysWhetherItReadsASave(t *testing.T) {
	seen := map[string]bool{}
	for command := range knownCommands {
		for _, input := range append(documentedInputs(command), documentedElsewhere[command]...) {
			words := strings.Fields(input)
			reads, known := lockedInputs[input]
			if !known {
				if !inputNames.MatchString(words[len(words)-1]) {
					t.Errorf("%q has no row in lockedInputs: does it read the content of a save?", input)
				}
				continue
			}
			seen[input] = true
			if got := savePath(parseArgs(append(words, "example"))); (got == "example") != reads {
				t.Errorf("%q: savePath gives %q, and the row says %v", input, got, reads)
			}
		}
	}
	for input := range lockedInputs {
		if !seen[input] {
			t.Errorf("%q is in no help text", input)
		}
	}
	for _, command := range []string{"plan", "apply", "verify"} { // the other name of --manifest
		if got := savePath(parseArgs([]string{command, "--profile", "example"})); got != "example" {
			t.Errorf("%s --profile: savePath gives %q", command, got)
		}
	}
}

// documentedElsewhere has what only the general help says.
var documentedElsewhere = map[string][]string{"backup": {"backup estimate --profile"}}

func TestACommandThatReadsASaveRefusesALockedOne(t *testing.T) {
	keepRealRunsOut(t)
	folder := t.TempDir()
	content := []byte("age-encryption.org/v1\n-> scrypt invented 18\n")
	for _, name := range []string{"save.endstate", "save.zip", "save.jsonc", "save"} {
		path := filepath.Join(folder, name)
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		for input, reads := range lockedInputs {
			if !reads {
				continue
			}
			line := parseArgs(append(strings.Fields(input), path))
			// Ask first without the command: were the refusal missing, it would run.
			if savePath(line) != path {
				t.Errorf("%q does not look at its save", input)
				continue
			}
			_, eerr := dispatch(line)
			if eerr == nil || eerr.Code != envelope.ErrSaveLocked || strings.Contains(eerr.Message, "not damaged") || !strings.Contains(eerr.Message, "Only unlock shows whether the file is whole") || !strings.Contains(eerr.Remediation, "endstate unlock") {
				t.Errorf("%q with %s: %+v, want SAVE_LOCKED", input, name, eerr)
			}
		}
		if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, content) {
			t.Errorf("%s was changed: %v", name, err)
		}
	}
	if entries, err := os.ReadDir(folder); err != nil || len(entries) != 4 {
		t.Errorf("the folder holds %v, %v", entries, err)
	}
	if entries, err := os.ReadDir(os.Getenv("ENDSTATE_STATE_ROOT")); err != nil || len(entries) != 0 {
		t.Errorf("a refused command wrote %v, %v", entries, err)
	}
}

// A person can type the password into the command by mistake. It is not used there and not repeated.
func TestLockTakesNothingThatCanBeAPassword(t *testing.T) {
	keepRealRunsOut(t)
	for _, command := range []string{"lock", "unlock"} {
		for _, line := range [][]string{
			{"--password", "hidden-word"}, {"--password=hidden-word"}, {"-phidden-word"}, {"-p", "hidden-word"}, {"hidden-word"},
			{"--hidden-word"}, {"--json=hidden-word"}, {"--manifest", "hidden-word"}, {"--events", "hidden-word"},
			{"--from", "b.endstate", "hidden-word"}, {"--from=hidden-word"}, {"--from"}, {"--out"}, {"--out="},
		} {
			line = append([]string{command, "--from", "a.endstate", "--debug-cli"}, line...)
			for _, line := range [][]string{line, append(slices.Clone(line), "--json")} {
				var stdout, stderr bytes.Buffer
				code := runCLI(line, &stdout, &stderr)
				said := stdout.String() + stderr.String()
				if code != 1 || !strings.Contains(said, string(envelope.ErrManifestValidationError)) || !strings.Contains(said, "standard input") {
					t.Errorf("%q: %d, %s", line, code, said)
				}
				if strings.Contains(said, "hidden-word") {
					t.Errorf("%q: the answer repeats the word: %s", line, said)
				}
			}
		}
	}
}

// inventedContent are the files of inventedSave: an extension, a tool, and a settings file of Linux.
var inventedContent = [][2]string{
	{"manifest.jsonc", `{"version": 1, "name": "invented", "captureOs": "linux", "apps": [],
  "additions": [{"kind": "vscode", "name": "secretive.linter", "source": "shop"}, {"kind": "uv", "name": "secretive-tool", "source": "unknown"}],
  "missingSettings": {"all": ["apps.secretive-player"]}}`},
	{"configs/secretive-editor/settings.json", `{"theme": "secretive colours"}`},
}

// inventedSave writes a small save. Its files are not compressed, so a search of its bytes finds them.
func inventedSave(t *testing.T) string {
	t.Helper()
	var save bytes.Buffer
	archive := zip.NewWriter(&save)
	for _, file := range inventedContent {
		entry, err := archive.CreateHeader(&zip.FileHeader{Name: file[0], Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(file[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "save.endstate")
	if err := os.WriteFile(path, save.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// onStandardInput gives the next command one line, as the app does.
func onStandardInput(t *testing.T, line string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "input")
	if err := os.WriteFile(path, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	before := os.Stdin
	os.Stdin = in
	t.Cleanup(func() { os.Stdin = before; _ = in.Close() })
}

// The two commands look into the content, and say that it is not a save.
func TestLockAndUnlockTakeOnlyASave(t *testing.T) {
	keepRealRunsOut(t)
	const password = "four invented words here"
	folder := t.TempDir()
	path := func(name string) string { return filepath.Join(folder, name) }
	if err := os.WriteFile(path("photo.endstate"), []byte("a holiday photo"), 0o600); err != nil {
		t.Fatal(err)
	}
	anything := func(io.ReaderAt, int64) error { return nil }
	if err := lockedsave.Lock(path("photo.endstate"), path("locked.endstate"), password, anything); err != nil {
		t.Fatal(err)
	}
	for command, from := range map[string]string{"lock": "photo.endstate", "unlock": "locked.endstate"} {
		onStandardInput(t, password)
		_, eerr := dispatch(parseArgs([]string{command, "--from", path(from), "--out", path("new.endstate")}))
		if eerr == nil || eerr.Code != envelope.ErrManifestParseError {
			t.Errorf("%s: %+v, want MANIFEST_PARSE_ERROR", command, eerr)
		}
	}
	if entries, err := os.ReadDir(folder); err != nil || len(entries) != 2 {
		t.Errorf("the folder holds %v, %v", entries, err)
	}
}

// The whole way through the program, with a real save. Everything that a run says and writes is
// searched for the password, and what it says and the locked file also for the content of the save.
func TestThePasswordStaysOutOfEverything(t *testing.T) {
	const password = "Zwölf blue ladders 88"
	place := t.TempDir()
	for _, name := range []string{"ENDSTATE_STATE_ROOT", "ENDSTATE_ROOT", "TMPDIR", "TMP", "TEMP"} {
		folder := filepath.Join(place, strings.ToLower(name))
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv(name, folder)
	}
	path := func(name string) string { return filepath.Join(place, name) }
	save, err := os.ReadFile(inventedSave(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path("save.endstate"), save, 0o600); err != nil {
		t.Fatal(err)
	}

	var said bytes.Buffer
	run := func(typed string, args ...string) (int, string) {
		t.Helper()
		onStandardInput(t, typed)
		var stdout, stderr bytes.Buffer
		code := runCLI(append(args, "--debug-cli"), &stdout, &stderr)
		said.WriteString(stdout.String() + stderr.String())
		return code, stdout.String() + stderr.String()
	}

	code, answer := run(password, "lock", "--from", path("save.endstate"), "--out", path("locked.endstate"), "--json")
	var result struct {
		Success bool
		Data    struct{ LockedSave, ReadableCopy, Note string }
	}
	if err := json.Unmarshal([]byte(answer[strings.Index(answer, "{"):strings.LastIndex(answer, "}")+1]), &result); err != nil {
		t.Fatalf("%v: %s", err, answer)
	}
	if code != 0 || !result.Success || result.Data.LockedSave != path("locked.endstate") || result.Data.ReadableCopy != path("save.endstate") ||
		!strings.Contains(result.Data.Note, "cannot reset it") || !strings.Contains(result.Data.Note, "photos and documents") {
		t.Fatalf("lock: %d, %+v", code, result)
	}
	if code, answer := run("another long password", "unlock", "--from", path("locked.endstate"), "--out", path("plain.endstate")); code != 1 || !strings.Contains(answer, "SAVE_PASSWORD_WRONG") {
		t.Errorf("wrong password: %d, %s", code, answer)
	}
	if code, answer := run(password, "unlock", "--from", path("locked.endstate"), "--out", path("plain.endstate")); code != 0 || !strings.Contains(answer, "Readable copy: "+path("plain.endstate")) || strings.Contains(answer, `"note"`) {
		t.Errorf("unlock: %d, %s", code, answer)
	}
	if got, err := os.ReadFile(path("plain.endstate")); err != nil || !bytes.Equal(got, save) {
		t.Errorf("the unlocked save is another one: %v", err)
	}
	if code, answer := run(password, "plan", "--manifest", path("locked.endstate"), "--json"); code != 1 || !strings.Contains(answer, "SAVE_LOCKED") {
		t.Errorf("plan: %d, %s", code, answer)
	}

	if strings.Contains(said.String(), "ladders") {
		t.Errorf("a run says the password: %s", said.String())
	}
	locked, err := os.ReadFile(path("locked.endstate"))
	if err != nil {
		t.Fatal(err)
	}
	if word := []byte("secretive"); !bytes.Contains(save, word) || bytes.Contains(locked, word) || bytes.Contains(said.Bytes(), word) {
		t.Errorf("the locked file or a run says what is in the save: %s", said.String())
	}
	if slices.ContainsFunc(os.Environ(), func(row string) bool { return strings.Contains(row, "ladders") }) {
		t.Error("the environment holds the password")
	}
	files := 0
	err = filepath.WalkDir(place, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		files++
		data, err := os.ReadFile(file)
		if bytes.Contains(data, []byte("ladders")) || strings.Contains(file, "ladders") {
			t.Errorf("%s holds the password", file)
		}
		return err
	})
	if err != nil || files < 3 {
		t.Errorf("%d files searched, %v", files, err)
	}
}
