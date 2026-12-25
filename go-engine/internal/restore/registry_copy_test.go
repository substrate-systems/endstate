// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"cmp"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

const (
	registryTestHeader = "Windows Registry Editor Version 5.00\r\n\r\n"
	registryTestTarget = `HKCU\Software\Vendor\App`
	registryTestKey    = "[HKEY_CURRENT_USER\\Software\\Vendor\\App]\r\n"
)

// fakeRegistry has the keys of a user as reg.exe exports them, each under the root of the export. It
// takes the place of reg.exe and of the registry, so that these tests run on each system. It has the
// limits of Windows: a slash and a blank are characters of a name, no name has more than 255
// characters, and a rename changes the last name of a key only, to one that no other key has. It has
// those of reg.exe too, which refuses a name of 255 characters and cuts the path of an exported key off
// after 295. The paths of the keys in these tests are ASCII.
type fakeRegistry struct {
	exports  map[string]string            // the text of the export of each key, by the lower-case name
	imported []string                     // the text of each file that was imported
	paths    []string                     // where each of these files was
	refuse   func(step, key string) error // what Windows does not let the engine do now
	leaveOut func(text string) string     // what reg.exe leaves out of an export and says nothing about
}

func newFakeRegistry(t *testing.T) *fakeRegistry {
	t.Helper()
	fake := &fakeRegistry{exports: map[string]string{}}
	supported := registryImportSupported
	query, export, apply := registryImportQueryNative, registryImportExportNative, registryImportApplyNative
	remove, rename := durableRegistryDeleteNative, durableRegistryRenameNative
	t.Cleanup(func() {
		registryImportSupported = supported
		registryImportQueryNative, registryImportExportNative, registryImportApplyNative = query, export, apply
		durableRegistryDeleteNative, durableRegistryRenameNative = remove, rename
	})
	registryImportSupported = true
	registryImportQueryNative, registryImportExportNative, registryImportApplyNative = fake.exists, fake.export, fake.importFile
	durableRegistryDeleteNative, durableRegistryRenameNative = fake.remove, fake.rename
	return fake
}

// fakeKey gives the one name that Windows has for key: the hive has two, and no name has a case.
func fakeKey(key string) string {
	hive, path, _ := strings.Cut(strings.ToLower(key), `\`)
	if hive == "hkey_current_user" {
		hive = "hkcu"
	}
	return hive + `\` + path
}

func (fake *fakeRegistry) step(step, key string) error {
	for _, name := range strings.Split(fakeKey(key), `\`) {
		longest := 255
		if step == "export" || step == "delete" {
			longest = 254
		}
		if name == "" || len(utf16.Encode([]rune(name))) > longest {
			return fmt.Errorf("%s: there can be no key %s", step, key)
		}
	}
	if fake.refuse == nil {
		return nil
	}
	return fake.refuse(step, fakeKey(key))
}

func (fake *fakeRegistry) exists(place registryfile.Place) (bool, error) {
	_, ok := fake.exports[fakeKey(place.Key())]
	return ok, fake.step("query", place.Key())
}

func (fake *fakeRegistry) export(place registryfile.Place, path string) error {
	return exportWholeRegistryKey(place, path, fake.exportFile, fake.values)
}

func (fake *fakeRegistry) exportFile(place registryfile.Place, path string) error {
	text, ok := fake.exports[fakeKey(place.Key())]
	if err := fake.step("export", place.Key()); err != nil || !ok {
		return errors.Join(err, fmt.Errorf("export %s: found %v", place.Key(), ok))
	}
	if _, root, _ := strings.Cut(text, "["); strings.Contains(root, "]") {
		root, _, _ = strings.Cut(root, "]")
		text = strings.ReplaceAll(text, "["+root, "["+root[:min(len(root), 295)])
	}
	if fake.leaveOut != nil {
		text = fake.leaveOut(text)
	}
	return os.WriteFile(path, registryTestFile(text), 0o600)
}

// fakeEntry is a key, or a value of an export with its name and its data.
var fakeEntry = regexp.MustCompile(`(?ms)^\[(.*?)\]\r\n|^(?:@|"((?:[^"\\]|\\.)*)")=("(?:[^"\\]|\\.)*"|(?:\\\r\n|[^\r\n])*)`)

// values lists what the registry holds, whatever reg.exe exports.
func (fake *fakeRegistry) values(place registryfile.Place) (map[string][]registryfile.Value, error) {
	values, root, below := map[string][]registryfile.Value{}, "", ""
	plain := strings.NewReplacer(`\\`, `\`, `\"`, `"`, "\r\n", "\n")
	for _, entry := range fakeEntry.FindAllStringSubmatch(fake.exports[fakeKey(place.Key())], -1) {
		if entry[1] != "" {
			key := strings.ReplaceAll(entry[1], "\r\n", "\n")
			root = cmp.Or(root, key)
			below = strings.TrimPrefix(key, root)
			values[below] = append(values[below], []registryfile.Value{}...)
			continue
		}
		value := registryfile.Value{Name: plain.Replace(entry[2]), Kind: 1}
		if text, quoted := strings.CutPrefix(entry[3], `"`); quoted {
			value.Data = registryTestFile(plain.Replace(strings.TrimSuffix(text, `"`)) + "\x00")[2:]
		} else if number, ok := strings.CutPrefix(entry[3], "dword:"); ok {
			parsed, _ := strconv.ParseUint(number, 16, 32)
			value.Kind, value.Data = 4, binary.LittleEndian.AppendUint32(nil, uint32(parsed))
		} else {
			kind, data, _ := strings.Cut(entry[3], ":")
			value.Kind = 3
			if _, err := fmt.Sscanf(kind, "hex(%x)", &value.Kind); err != nil && kind != "hex" {
				return nil, fmt.Errorf("the test has no reading of %q", entry[3])
			}
			value.Data, _ = hex.DecodeString(strings.NewReplacer(",", "", "\\\r\n", "", " ", "").Replace(data))
		}
		values[below] = append(values[below], value)
	}
	return values, nil
}

func (fake *fakeRegistry) remove(place registryfile.Place) error {
	_, ok := fake.exports[fakeKey(place.Key())]
	if err := fake.step("delete", place.Key()); err != nil || !ok {
		return errors.Join(err, fmt.Errorf("delete %s: found %v", place.Key(), ok))
	}
	delete(fake.exports, fakeKey(place.Key()))
	return nil
}

func (fake *fakeRegistry) rename(from, to registryfile.Place) error {
	if err := errors.Join(fake.step("rename", from.Key()), fake.step("rename", to.Key())); err != nil {
		return err
	}
	if !strings.EqualFold(from.Parent, to.Parent) {
		return fmt.Errorf("%s and %s have two parents", from.Key(), to.Key())
	}
	source, destination := fakeKey(from.Key()), fakeKey(to.Key())
	text, ok := fake.exports[source]
	if _, taken := fake.exports[destination]; !ok || taken {
		return fmt.Errorf("rename %s to %s: found %v, taken %v", from.Key(), to.Key(), ok, taken)
	}
	section := func(key string) string { return "[HKEY_CURRENT_USER" + strings.TrimPrefix(key, "HKCU") }
	fake.exports[destination] = regexp.MustCompile(`(?i)`+regexp.QuoteMeta(section(from.Key()))).ReplaceAllLiteralString(text, section(to.Key()))
	delete(fake.exports, source)
	return nil
}

// importFile takes only what the engine writes: UTF-16LE with text as bytes.
func (fake *fakeRegistry) importFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := registryExportOfImport(string(data))
	first := strings.Index(text, "[")
	if first < 0 {
		return errors.New("the file has no key")
	}
	key := text[first+1 : first+strings.Index(text[first:], "]\r\n")]
	if err := fake.step("import", key); err != nil {
		return err
	}
	fake.exports[fakeKey(key)] = text
	fake.imported, fake.paths = append(fake.imported, text), append(fake.paths, path)
	return nil
}

var registryTextAsBytes = regexp.MustCompile(`=hex\(1\):((?:[0-9a-f]{2},?|\\\r\n  )*)`)

// registryExportOfImport gives the text of the export that reg.exe makes after an import of file.
func registryExportOfImport(file string) string {
	text, _ := registryExportText([]byte(file))
	return registryTextAsBytes.ReplaceAllStringFunc(text, func(match string) string {
		digits := strings.NewReplacer("=hex(1):", "", ",", "", "\\\r\n  ", "").Replace(match)
		data, _ := hex.DecodeString(digits)
		units := make([]uint16, len(data)/2)
		for index := range units {
			units[index] = binary.LittleEndian.Uint16(data[2*index:])
		}
		return `=` + registryTestText(strings.TrimSuffix(string(utf16.Decode(units)), "\x00"))
	})
}

// registryTestText gives a text of the registry as reg.exe exports it: a line feed becomes a return and a
// line feed, and a return stays as it is.
func registryTestText(value string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", "\r\n").Replace(value) + `"`
}

type entryRecorderFunc func(JournalEntry) error

func (entryRecorderFunc) ID() string { return "run" }

func (f entryRecorderFunc) Begin(entry JournalEntry) (int, func(), error) {
	return 1, func() {}, f(entry)
}

func registryTestFile(text string) []byte {
	data := []byte{0xff, 0xfe}
	for _, unit := range utf16.Encode([]rune(text)) {
		data = binary.LittleEndian.AppendUint16(data, unit)
	}
	return data
}

// importTestSource restores a file with one new value to the test target.
func importTestSource(t *testing.T, content string, opts RestoreOptions) *RestoreResult {
	t.Helper()
	source := filepath.Join(t.TempDir(), "settings.reg")
	if err := os.WriteFile(source, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := RestoreRegistryImport(RestoreAction{Type: "registry-import", Source: source, Target: registryTestTarget}, source, opts)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// What reg.exe gets is a file of the engine with what the source said when it was read, not the
// source.
func TestARegistryImportImportsWhatWasRead(t *testing.T) {
	fake := newFakeRegistry(t)
	source := filepath.Join(t.TempDir(), "settings.reg")
	content := registryTestHeader + "; one\r\n" + registryTestKey + "\"List\"=\"[a]\r\nb=c\"\r\n"
	if err := os.WriteFile(source, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	registryImportQueryNative = func(registryfile.Place) (bool, error) {
		return false, os.WriteFile(source, []byte(registryTestHeader+registryTestKey+"\"Later\"=\"d\"\r\n"), 0o600)
	}
	backups := filepath.Join(t.TempDir(), "backups", "run")
	registryImportApplyNative = func(path string) error {
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if filepath.Dir(path) != backups || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Errorf("the imported file is %s with the mode %v", path, info.Mode())
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		want, err := registryfile.ImportFile([]byte(content), registryTestTarget, registryTestTarget)
		if err != nil || string(data) != string(want) {
			t.Errorf("the imported file has %q, want %q, %v", data, want, err)
		}
		return fake.importFile(path)
	}
	result, err := RestoreRegistryImport(RestoreAction{Type: "registry-import", Source: source, Target: registryTestTarget}, source, RestoreOptions{BackupDir: backups})
	if err != nil || result.Status != "restored" || len(fake.imported) != 1 {
		t.Fatalf("result = %+v, %v, imported %q", result, err, fake.imported)
	}
	if _, err := os.Stat(backups); !os.IsNotExist(err) {
		t.Errorf("the restore left the folder of the imported file: %v", err)
	}
}

// The run that stops in an import leaves the file that Windows imports. Its record is on the disk before
// the file, and the name of the file carries the run, so that the next command removes it.
func TestTheFileToImportHasARecordAndTheNameOfItsRun(t *testing.T) {
	fake, folder := newFakeRegistry(t), t.TempDir()
	files := func() []string {
		found, _ := filepath.Glob(filepath.Join(folder, "*.reg"))
		return found
	}
	fake.refuse = func(step, _ string) error {
		if step != "import" {
			return nil
		}
		if found := files(); len(found) != 1 || !strings.HasPrefix(filepath.Base(found[0]), safepath.OwnedTemporaryPrefix("run")) {
			t.Errorf("files during the import = %q", found)
		}
		return errors.New("denied")
	}
	recorded := false
	result := importTestSource(t, registryTestHeader+registryTestKey+"\"Mode\"=\"after\"\r\n", RestoreOptions{
		BackupDir: folder, Recorder: entryRecorderFunc(func(JournalEntry) error {
			recorded = true
			if found := files(); len(found) != 0 {
				t.Errorf("files before the record = %q", found)
			}
			return nil
		}),
	})
	if _, err := os.Stat(folder); !recorded || result.Status != "failed" || !os.IsNotExist(err) {
		t.Errorf("recorded %v, result = %+v, folder: %v, want nothing left", recorded, result, err)
	}
}

func TestARegistryPreviewReadsTheFileLikeARestore(t *testing.T) {
	fake := newFakeRegistry(t)
	for name, content := range map[string]string{
		"a value below another key": registryTestHeader + "[HKEY_CURRENT_USER\\Software\\Other]\r\n",
		"no header":                 registryTestKey,
		"UTF-16 without its mark":   string(registryTestFile(registryTestHeader + registryTestKey)[2:]),
	} {
		for _, preview := range []bool{true, false} {
			result := importTestSource(t, content, RestoreOptions{BackupDir: filepath.Join(t.TempDir(), "backups"), DryRun: preview})
			if result.Status != "failed" || result.Error == "" || len(fake.imported) != 0 {
				t.Errorf("%s, preview %v: result = %+v, imported %q", name, preview, result, fake.imported)
			}
		}
	}
}

// A restore keeps a copy that revert puts back, or it does not write.
func TestACopyOfAKeyIsPutBackOrNothingIsWritten(t *testing.T) {
	sub := "\r\n[HKEY_CURRENT_USER\\Software\\Vendor\\App\\"
	for name, test := range map[string]struct {
		present string
		usable  bool
	}{
		"no values":                     {"", true},
		"values of each kind":           {"@=\"a\"\r\n\"Mode\"=dword:00000001\r\n\"Blob\"=hex:01,02\r\n\"Path\"=hex(2):61,00,00,00\r\n", true},
		"text with a section":           {"\"List\"=\"[one]\r\nMode=1\r\n[two]\r\nMode=2\"\r\n", true},
		"text with a section, returns":  {"\"List\"=\"one\r[two]\rthree\"\r\n", true},
		"text with a section, both":     {"\"List\"=\"one\r\r\n[two]\r\r\nthree\"\r\n", true},
		"text with the name of a key":   {"\"List\"=\"one\r\n[HKEY_CURRENT_USER\\\\Software\\\\Other]\r\ntwo\"\r\n", true},
		"text with unusual characters":  {"\"List\"=\"\x01\v\f\u0085\u2028\ufeff\"\r\n", true},
		"bytes that begin a line later": {"\"" + strings.Repeat("n", 80) + "\"=hex:\\\r\n  01,02\r\n", true},
		"a bracket in a value name":     {"\"[two]\"=\"b\"\r\n", true},
		"brackets in a key name":        {sub + "With [brackets]]\r\n\"Mode\"=dword:00000001\r\n", true},
		"a value name with a line end":  {"\"one\r\ntwo\"=\"b\"\r\n", false},
		"a value name with a return":    {"\"one\rtwo\"=\"b\"\r\n", false},
		"a value name with a separator": {"\"one\u2028two\"=\"b\"\r\n", false},
		"a key name with a line end":    {sub + "one\r\ntwo]\r\n", false},
		"a key name with a return":      {sub + "one\rtwo]\r\n", false},
		"a line of no value":            {"one\r\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			if usable := restoreAndRevertKey(t, registryTestHeader+registryTestKey+test.present+"\r\n"); usable != test.usable {
				t.Errorf("the restore wrote = %v, want %v", usable, test.usable)
			}
		})
	}
}

// A setup has the export of the computer where it was made. The registry gets each text as that computer
// had it, also from a file whose line ends were changed to line feeds.
func TestAnImportWritesEveryCharacterOfAText(t *testing.T) {
	for _, text := range []string{"a\nb", "a\r\nb", "a\rb", "a\r\r\nb", "\n[a]\n\n  b  \n", "\r\na\r\n", "\ra\r"} {
		export := registryTestExport(`Software\Vendor\App`, text)
		for name, content := range map[string]string{"as exported": export, "with line feeds": strings.ReplaceAll(export, "\r\n", "\n")} {
			t.Run(fmt.Sprintf("%q, %s", text, name), func(t *testing.T) {
				fake := newFakeRegistry(t)
				if result := importTestSource(t, string(registryTestFile(content)), RestoreOptions{BackupDir: t.TempDir()}); result.Status != "restored" {
					t.Fatalf("result = %+v", result)
				}
				if got := fake.exports[fakeKey(registryTestTarget)]; strings.Count(got, `"Mode"=`+registryTestText(text)+"\r\n") != 2 {
					t.Errorf("the registry has %q", got)
				}
			})
		}
	}
}

// The same with generated keys, whose names and texts have what a line or a key begins or ends with.
func TestEachCopyOfAKeyIsPutBackOrNothingIsWritten(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	parts := []string{"a", "one", " ", "[", "]", "[two]", "[HKEY_CURRENT_USER\\\\Software]", "=", ";", ",", "-", "\\\\", "\\\"", "hex:01", "\t", "\u00e9", "\U0001f600", "\ufeff", "\r", "\r\r\n", "\r\n", "\r\n\r\n", "\u2028", "\v"}
	text := func(most, usual int) string {
		var out strings.Builder
		for range random.IntN(most) {
			choices := parts
			if random.IntN(20) > 0 {
				choices = parts[:usual]
			}
			out.WriteString(choices[random.IntN(len(choices))])
		}
		return out.String()
	}
	written, refused := 0, 0
	for range 600 {
		present := registryTestHeader + registryTestKey
		for number := range 1 + random.IntN(4) {
			if random.IntN(4) == 0 {
				present += fmt.Sprintf("\r\n[HKEY_CURRENT_USER\\Software\\Vendor\\App\\%d%s]\r\n", number, strings.ReplaceAll(text(3, 18), `\`, ""))
			}
			present += fmt.Sprintf("\"%d%s\"=", number, text(4, 18))
			if random.IntN(4) == 0 {
				present += "hex:01,02\r\n"
			} else {
				present += `"` + text(8, len(parts)) + "\"\r\n"
			}
		}
		if restoreAndRevertKey(t, present+"\r\n") {
			written++
		} else {
			refused++
		}
		if t.Failed() {
			t.Fatalf("the present key was %q", present)
		}
	}
	if written < 100 || refused < 20 {
		t.Errorf("%d keys were replaced and %d were not, so the test shows too little", written, refused)
	}
}

func registryTestContent(t *testing.T, export string) string {
	t.Helper()
	content, err := registryfile.Content(registryTestFile(export), registryTestTarget)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

// restoreAndRevertKey restores a file over the present key, whose export is given. It reports whether
// the restore wrote, and checks that the preview and the revert then put the key back, or that nothing
// changed.
func restoreAndRevertKey(t *testing.T, present string) bool {
	t.Helper()
	fake := newFakeRegistry(t)
	fake.exports[fakeKey(registryTestTarget)] = present
	return restoreAndRevertKeyIn(t, fake, present)
}

func restoreAndRevertKeyIn(t *testing.T, fake *fakeRegistry, present string) bool {
	t.Helper()
	backups := t.TempDir()
	result := importTestSource(t, registryTestHeader+registryTestKey+"\"New\"=\"value\"\r\n", RestoreOptions{BackupDir: backups})
	if result.Status == "failed" {
		if !strings.Contains(result.Error, "revert could not put the key back") || result.BackupCreated || len(fake.imported) != 0 {
			t.Errorf("result = %+v, imported %q", result, fake.imported)
		}
		if left, _ := filepath.Glob(filepath.Join(backups, "*", "*")); len(left) != 0 {
			t.Errorf("the restore left %q", left)
		}
		return false
	}
	if result.Status != "restored" || len(fake.imported) != 1 {
		t.Errorf("result = %+v, imported %q", result, fake.imported)
		return true
	}
	journal := &Journal{Entries: []JournalEntry{{
		TargetPath: registryTestTarget, TargetExistedBefore: result.TargetExistedBefore, BackupCreated: result.BackupCreated,
		BackupPath: result.BackupPath, Action: "restored", RestoreType: "registry-import",
	}}}
	if planned, err := PlanRevertWithValidation(journal, "", nil); err != nil || len(planned) != 1 || planned[0].Action != "reverted" {
		t.Errorf("preview = %+v, %v", planned, err)
	}
	reverted, err := RunRevertDurable(journal, "", t.TempDir())
	if err != nil || len(reverted) != 1 || reverted[0].Action != "reverted" {
		t.Errorf("revert = %+v, %v", reverted, err)
		return true
	}
	if got := fake.exports[fakeKey(registryTestTarget)]; registryTestContent(t, got) != registryTestContent(t, present) {
		t.Errorf("the key has %q, want %q", got, present)
	}
	if len(fake.exports) != 1 {
		t.Errorf("the revert left %d keys", len(fake.exports)-1)
	}
	return true
}

// A restore, the preview of a revert and the revert ask one function whether a copy can be put back.
func TestARestoreAndARevertReadACopyWithOneFunction(t *testing.T) {
	fake := newFakeRegistry(t)
	present := registryTestHeader + registryTestKey + "\"Mode\"=\"before\"\r\n\r\n"
	fake.exports[fakeKey(registryTestTarget)] = present
	opts := RestoreOptions{BackupDir: t.TempDir()}
	result := importTestSource(t, registryTestHeader+registryTestKey+"\"Mode\"=\"after\"\r\n", opts)
	if result.Status != "restored" || !result.BackupCreated {
		t.Fatalf("result = %+v", result)
	}
	journal := &Journal{Entries: []JournalEntry{{
		TargetPath: registryTestTarget, TargetExistedBefore: true, BackupCreated: true,
		BackupPath: result.BackupPath, Action: "restored", RestoreType: "registry-import",
	}}}

	original := putBackRegistryCopy
	t.Cleanup(func() { putBackRegistryCopy = original })
	var copies []string
	putBackRegistryCopy = func(export []byte, target, _ string) ([]byte, error) {
		text, _ := registryExportText(export)
		copies = append(copies, target+" "+text)
		return nil, errors.New("one reason")
	}
	planned, planErr := PlanRevertWithValidation(journal, "", nil)
	reverted, revertErr := RunRevertDurable(journal, "", t.TempDir())
	if err := errors.Join(planErr, revertErr); err != nil {
		t.Fatal(err)
	}
	for name, results := range map[string][]RevertResult{"preview": planned, "revert": reverted} {
		if len(results) != 1 || results[0].Action != "kept" || !strings.Contains(results[0].Reason, "one reason") {
			t.Errorf("%s = %+v", name, results)
		}
	}
	fake.exports[fakeKey(registryTestTarget)] = present
	result = importTestSource(t, registryTestHeader+registryTestKey+"\"Mode\"=\"after\"\r\n", opts)
	if result.Status != "failed" || !strings.Contains(result.Error, "one reason") || len(fake.imported) != 1 {
		t.Errorf("result = %+v, imported %q", result, fake.imported)
	}
	if len(copies) < 3 {
		t.Fatalf("the function saw %d copies", len(copies))
	}
	for _, copied := range copies {
		if copied != registryTestTarget+" "+present {
			t.Errorf("the function saw %q", copied)
		}
	}
}

// A key can get a name since the restore that no file can hold. A revert copies such a key as it is
// and goes on, also when it moved the key aside before it stopped.
func TestARevertGoesOnWithAKeyThatCannotBeRead(t *testing.T) {
	fake := newFakeRegistry(t)
	present := registryTestHeader + registryTestKey + "\"Mode\"=\"before\"\r\n\r\n"
	fake.exports[fakeKey(registryTestTarget)] = present
	result := importTestSource(t, registryTestHeader+registryTestKey+"\"Mode\"=\"after\"\r\n", RestoreOptions{BackupDir: t.TempDir()})
	if result.Status != "restored" {
		t.Fatalf("result = %+v", result)
	}
	journal := &Journal{Entries: []JournalEntry{{
		TargetPath: registryTestTarget, TargetExistedBefore: true, BackupCreated: true,
		BackupPath: result.BackupPath, Action: "restored", RestoreType: "registry-import",
	}}}
	fake.exports[fakeKey(registryTestTarget)] += "[HKEY_CURRENT_USER\\Software\\Vendor\\App\\one\r\ntwo]\r\n\"Since\"=\"c\"\r\n"

	checkpoint := durableRevertCheckpoint
	t.Cleanup(func() { durableRevertCheckpoint = checkpoint })
	durableRevertCheckpoint = func(phase string, _ int) error {
		if phase == "after_registry_target_held" {
			return errors.New("simulated stop")
		}
		return nil
	}
	workRoot, replaced := t.TempDir(), testRevertBackup(t, nil)
	if _, err := RunRevertDurableWithValidation(journal, "", workRoot, nil, replaced); err == nil {
		t.Fatal("the first revert did not stop")
	}
	durableRevertCheckpoint = checkpoint
	results, err := RunRevertDurableWithValidation(journal, "", workRoot, nil, replaced)
	if err != nil || len(results) != 1 || results[0].Action != "reverted" {
		t.Fatalf("revert = %+v, %v", results, err)
	}
	if got := fake.exports[fakeKey(registryTestTarget)]; !strings.Contains(got, `"Mode"="before"`) || strings.Contains(got, "Since") || len(fake.exports) != 1 {
		t.Errorf("the registry has %q", fake.exports)
	}
	copies := ""
	for _, content := range revertBackupContents(t, replaced) {
		text, _ := registryExportText([]byte(content))
		copies += text
	}
	if !strings.Contains(copies, "one\r\ntwo]\r\n\"Since\"=\"c\"") {
		t.Errorf("the revert backup has %q", copies)
	}
}

// The record of a stopped revert has a digest from the release that began it. These digests are the
// ones of 2.37.0.
func TestTheDigestOfAnExportStaysTheSame(t *testing.T) {
	export := registryTestFile(registryTestHeader + "[HKEY_CURRENT_USER\\Software\\Vendor\\.App-held]\r\n\"List\"=\"a\r\nb\"\r\n\"Mode\"=dword:00000001\r\n" +
		"\r\n[HKEY_CURRENT_USER\\Software\\Vendor\\.App-held\\Sub]\r\n\r\n")
	moved, err := registryfile.MoveExport(export, `HKCU\Software\Vendor\.App-held`, registryTestTarget)
	if err != nil {
		t.Fatal(err)
	}
	direct := registryTestFile(registryTestHeader + registryTestKey + "\"List\"=\"a\r\nb\"\r\n\"Mode\"=dword:00000001\r\n" +
		"\r\n[HKEY_CURRENT_USER\\Software\\Vendor\\App\\Sub]\r\n\r\n")
	const want = "fb588bc6bfbfb3b8ddfc099c9bc98fbd74c2e619fff0a6bdf263682f72201027"
	for name, data := range map[string][]byte{"moved": moved, "direct": direct} {
		if state := digestDurableRegistryExport(data); state.Kind != "registry-key" || state.Digest != want {
			t.Errorf("%s = %+v, want %s", name, state, want)
		}
	}
}

// An export that is not in the form of reg.exe has no values to compare, so each of its bytes counts.
func TestAnExportWithoutTheFormCountsByItsBytes(t *testing.T) {
	place := registryfile.RecordedPlace(registryTestTarget)
	export := registryTestHeader + registryTestKey + "a line of no value\r\n"
	if _, err := registryfile.Content(registryTestFile(export), registryTestTarget); err == nil {
		t.Fatal("this export has values")
	}
	first := registryKeyState(registryTestFile(export), place)
	if !first.same(registryKeyState(registryTestFile(export), place)) {
		t.Error("the same bytes are not the same content")
	}
	if first.same(registryKeyState(registryTestFile(export+"\r\n"), place)) {
		t.Error("another byte is the same content")
	}
}

// A key can change while a restore copies it. The restore then does not write, also when only one line
// of a text differs.
func TestARestoreComparesEveryCharacterWithItsCopy(t *testing.T) {
	fake := newFakeRegistry(t)
	export := func(line string) string { return registryTestExport(`Software\Vendor\App`, "a\n; "+line+"\nb") }
	fake.exports[fakeKey(registryTestTarget)] = export("note")
	exports := 0
	fake.refuse = func(step, _ string) error {
		if step == "export" {
			if exports++; exports == 2 {
				fake.exports[fakeKey(registryTestTarget)] = export("text")
			}
		}
		return nil
	}
	result := importTestSource(t, registryTestHeader+registryTestKey+"\"New\"=\"value\"\r\n", RestoreOptions{BackupDir: t.TempDir()})
	if result.Status != "failed" || !strings.Contains(result.Error, "its copy differs from it") || len(fake.imported) != 0 {
		t.Errorf("result = %+v, imported %q", result, fake.imported)
	}
}

// reg.exe takes no path of more than 259 characters. So each export of a restore goes to the path of a
// copy or to a shorter one, and in a validation run, whose copies lie deeper, into its TEMP folder.
func TestNoExportOfARestoreHasALongerPathThanACopy(t *testing.T) {
	record := func(export func(registryfile.Place, string) error) *[]string {
		var paths []string
		registryImportExportNative = func(place registryfile.Place, path string) error {
			paths = append(paths, path)
			return export(place, path)
		}
		return &paths
	}
	content := registryTestHeader + registryTestKey + "\"Mode\"=\"after\"\r\n"

	t.Run("restore", func(t *testing.T) {
		fake := newFakeRegistry(t)
		fake.exports[fakeKey(registryTestTarget)] = registryTestHeader + registryTestKey + "\"Mode\"=\"before\"\r\n"
		paths := record(fake.export)
		result := importTestSource(t, content, RestoreOptions{BackupDir: filepath.Join(t.TempDir(), "backups")})
		if result.Status != "restored" || len(*paths) < 2 {
			t.Fatalf("result = %+v, exports %q", result, *paths)
		}
		for _, path := range *paths {
			if len(path) > len(result.BackupPath) {
				t.Errorf("the export %s is longer than the copy %s", path, result.BackupPath)
			}
		}
	})

	t.Run("validation run", func(t *testing.T) {
		newFakeRegistry(t)
		context, _ := activeLegacyRestoreValidationContext(t, "legacy-regimport-paths")
		mapped, err := context.MapHKCU(registryTestTarget)
		if err != nil {
			t.Fatal(err)
		}
		place, err := registryfile.ImportPlace(mapped)
		if err != nil {
			t.Fatal(err)
		}
		before, err := registryfile.RewriteSubtree(registryTestFile(registryTestHeader+registryTestKey+"\"Mode\"=\"before\"\r\n"), registryTestTarget, place.Key())
		if err != nil {
			t.Fatal(err)
		}
		registryImportQueryNative = func(registryfile.Place) (bool, error) { return true, nil }
		registryImportApplyNative = func(string) error { return nil }
		paths := record(func(_ registryfile.Place, path string) error { return os.WriteFile(path, before, 0o600) })
		manifests := filepath.Join(context.Root(), "manifests")
		source := filepath.Join(manifests, "settings.reg")
		if err := os.MkdirAll(manifests, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(source, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		result, err := RestoreRegistryImport(RestoreAction{Type: "registry-import", Source: "settings.reg", Target: registryTestTarget}, source,
			RestoreOptions{ManifestDir: manifests, BackupDir: filepath.Join(context.Root(), "state", "backups", "run"), ValidationContext: context})
		if err != nil || result.Status != "restored" || !result.BackupCreated || len(*paths) < 2 {
			t.Fatalf("result = %+v, %v, exports %q", result, err, *paths)
		}
		temporary, _ := context.VirtualRoot("TEMP")
		for _, path := range *paths {
			if filepath.Dir(path) != temporary {
				t.Errorf("the export %s is not in %s", path, temporary)
			}
		}
	})
}

// An import leaves the keys of LeaveOut alone and says so, also in a dry run, but only when the save has
// one.
func TestARegistryImportLeavesAKeyAlone(t *testing.T) {
	const known = "\r\n[HKEY_CURRENT_USER\\Software\\Vendor\\App\\Known]\r\n\"Host\"=\"x\"\r\n"
	const kept = registryTestHeader + registryTestKey + "\"Kept\"=\"y\"\r\n"
	for name, test := range map[string]struct {
		text   string
		dryRun bool
		warns  int
	}{
		"with the key": {kept + known, false, 1}, "dry run": {kept + known, true, 1}, "without the key": {kept, false, 0},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newFakeRegistry(t)
			source := filepath.Join(t.TempDir(), "settings.reg")
			if err := os.WriteFile(source, []byte(test.text), 0o600); err != nil {
				t.Fatal(err)
			}
			result, err := RestoreRegistryImport(RestoreAction{Type: "registry-import", Source: source, Target: registryTestTarget,
				LeaveOut: []manifest.RegistryKeyLeftOut{{Key: registryTestTarget + `\Known`, Reason: "It is a list."}}},
				source, RestoreOptions{DryRun: test.dryRun, BackupDir: filepath.Join(t.TempDir(), "backups", "run")})
			if err != nil || result.Status == "failed" {
				t.Fatalf("result = %+v, error = %v", result, err)
			}
			if len(result.Warnings) != test.warns || test.warns > 0 && result.Warnings[0] != `This run does not restore HKCU\Software\Vendor\App\Known. It is a list.` {
				t.Errorf("warnings = %q", result.Warnings)
			}
			if imported := strings.Join(fake.imported, "\n"); strings.Contains(imported, "Known") || !test.dryRun && !strings.Contains(imported, "Kept") {
				t.Errorf("imported %q", imported)
			}
		})
	}
}

// An import that would remove a key of LeaveOut with the key above it fails before it writes.
func TestARegistryImportThatRemovesAKeyLeftAloneFails(t *testing.T) {
	text := registryTestHeader + strings.Replace(registryTestKey, "[", "[-", 1) + "\r\n" + registryTestKey + "\"Kept\"=\"y\"\r\n"
	for _, dryRun := range []bool{false, true} {
		fake := newFakeRegistry(t)
		source := filepath.Join(t.TempDir(), "settings.reg")
		if err := os.WriteFile(source, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		result, err := RestoreRegistryImport(RestoreAction{Type: "registry-import", Source: source, Target: registryTestTarget,
			LeaveOut: []manifest.RegistryKeyLeftOut{{Key: registryTestTarget + `\Known`, Reason: "It is a list."}}},
			source, RestoreOptions{DryRun: dryRun, BackupDir: filepath.Join(t.TempDir(), "backups", "run")})
		if err != nil || result.Status != "failed" || !strings.Contains(result.Error, "removes the key") {
			t.Errorf("dry run %v: result = %+v, error = %v", dryRun, result, err)
		}
		if len(fake.imported) > 0 {
			t.Errorf("dry run %v: imported %q", dryRun, fake.imported)
		}
	}
}
