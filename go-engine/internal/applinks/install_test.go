// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"archive/zip"
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// programOf is the head of a program for Windows with some text after it.
func programOf(text string, certificates uint32) string {
	head := make([]byte, 64+24+112+16*8)
	copy(head, "MZ")
	binary.LittleEndian.PutUint32(head[60:], 64)
	copy(head[64:], "PE\x00\x00")
	optional := head[64+24:]
	binary.LittleEndian.PutUint16(optional, 0x20b)
	binary.LittleEndian.PutUint32(optional[108:], 16)
	binary.LittleEndian.PutUint32(optional[112+4*8:], certificates)
	return string(head) + text
}

// entry is one entry of an archive as a maker can write it. size and packed are what the archive says, when
// it lies.
type entry struct {
	name, text string
	mode       fs.FileMode
	flags      uint16
	method     uint16
	size       uint64
	packed     uint64
}

var good = []entry{{name: "tool/"}, {name: "tool/Tool.exe", text: programOf("one", 0)}, {name: `tool\lib/help.dll`, text: "help"}, {name: "tool/lib/empty", text: ""}, {name: "read me.txt", text: "hello"}}

func archiveOf(t *testing.T, entries ...entry) *os.File {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
	w := zip.NewWriter(file)
	for _, e := range entries {
		header := &zip.FileHeader{Name: e.name, Method: e.method, Flags: e.flags, CRC32: crc32.ChecksumIEEE([]byte(e.text)),
			CompressedSize64: uint64(len(e.text)), UncompressedSize64: uint64(len(e.text))}
		if e.mode != 0 {
			header.SetMode(e.mode)
		}
		if e.size != 0 {
			header.UncompressedSize64 = e.size
		}
		if e.packed != 0 {
			header.CompressedSize64 = e.packed
		}
		out, err := w.CreateRaw(header)
		if err == nil {
			_, err = out.Write([]byte(e.text))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return file
}

// box is a computer that installs apps from links, with a start menu of its own.
type box struct {
	*computer
	Installer
	unmark func(path string) // takes the mark of a file away
	signed Signature
	flush  func() // makes the files of this test safe against a stop of the power, as outside a test
}

func newBox(t *testing.T) *box {
	t.Helper()
	flush := checkpoint.WithoutFlush()
	t.Cleanup(flush)
	b := &box{computer: newComputer(t), signed: Signature{State: NotSigned}, flush: flush}
	menu, common := filepath.Join(t.TempDir(), "Start Menu"), filepath.Join(t.TempDir(), "All Users")
	if err := cmp.Or(os.Mkdir(menu, 0o755), os.Mkdir(common, 0o755)); err != nil {
		t.Fatal(err)
	}
	b.Installer = NewInstaller(b.computer.root, b.state, menu, common, "run-1")
	b.system, b.unmark = testSystem()
	b.free = func(string) (uint64, error) { return 100 << 30, nil }
	b.signature = func(*os.File, string) Signature { return b.signed }
	return b
}

func (b *box) place() string { return Place(b.computer.root, tool.DisplayName, tool.Download.SHA256) }
func (b *box) entry() string { return filepath.Join(b.startMenu, "Example Tool.lnk") }

// installed gives the record as it is on the disk now.
func (b *box) installed() []Installation {
	b.t.Helper()
	record, err := ReadRecord(b.computer.root, b.state)
	if err != nil {
		b.t.Fatal(err)
	}
	return record.Installations
}

func (b *box) recover() []string {
	b.t.Helper()
	said, err := b.Recover()
	if err != nil {
		b.t.Fatal(err)
	}
	return said
}

// files gives each file and folder below the folders of this computer, with what a change would change.
func (b *box) files(folders ...string) map[string]string {
	b.t.Helper()
	if len(folders) == 0 {
		folders = []string{filepath.Dir(b.state), b.startMenu}
	}
	found := map[string]string{}
	for _, folder := range folders {
		err := filepath.WalkDir(folder, func(path string, e fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			} else if err != nil {
				return err
			}
			info, err := e.Info()
			if err != nil {
				return err
			}
			found[path] = info.Mode().String() + " " + fmt.Sprint(identityOf(b.t, path))
			if info.Mode().IsRegular() {
				data, err := os.ReadFile(path)
				found[path] += string(data)
				return err
			}
			return nil
		})
		if err != nil {
			b.t.Fatal(err)
		}
	}
	return found
}

// changed names what is another between two looks of files.
func changed(before, after map[string]string) (names []string) {
	for path, was := range before {
		if is, there := after[path]; !there || is != was {
			names = append(names, path)
		}
	}
	for path := range after {
		if _, there := before[path]; !there {
			names = append(names, path)
		}
	}
	slices.Sort(names)
	return names
}

func identityOf(t *testing.T, path string) Identity {
	t.Helper()
	id, err := safepath.IdentityOf(path)
	if err != nil {
		t.Fatal(err)
	}
	return identity(id)
}

type stop struct{ step, path string }

// stopAt runs work and ends it the moment it reaches step for the nth time, as when the engine is killed. An
// empty step stops at the nth one of all. It gives the steps that work reached.
func stopAt(t *testing.T, step string, nth int, work func()) (reached []stop) {
	t.Helper()
	at := 0
	defer checkpoint.Observe(func(now, path string) {
		reached = append(reached, stop{now, path})
		if step == "" || now == step {
			if at++; at == nth {
				panic(stop{now, path})
			}
		}
	})()
	defer func() {
		if err := recover(); err != nil {
			if _, ok := err.(stop); !ok {
				panic(err)
			}
		}
	}()
	work()
	if nth > 0 {
		t.Fatalf("the work never came to %q %d times", step, nth)
	}
	return reached
}

func reasonOf(err error) string {
	var failure *Failure
	if errors.As(err, &failure) {
		return failure.Reason
	}
	return ""
}

func TestAnInstallationHasTheFilesTheMarksAndTheEntry(t *testing.T) {
	b := newBox(t)
	b.flush()
	text, err := b.Install(tool, archiveOf(t, good...))
	if err != nil {
		t.Fatal(err)
	}
	if want := `Its folder is "` + b.place() + `". Windows checked the signature of "tool/Tool.exe" alone: it is not signed. It has an entry in the start menu. ` +
		"Without an answer whether it started, the next save has only its page. Start it once and then answer with yes or with no: endstate links answer 1 yes"; text != want {
		t.Errorf("text = %q, want %q", text, want)
	}
	for _, e := range good[1:] {
		path := filepath.Join(b.place(), filepath.FromSlash(strings.ReplaceAll(e.name, `\`, "/")))
		if data, err := os.ReadFile(path); err != nil || string(data) != e.text {
			t.Errorf("%s = %q, %v", e.name, data, err)
		}
		if err := b.marked(path); err != nil {
			t.Errorf("%s has no mark: %v", e.name, err)
		}
	}
	list := b.installed()
	if len(list) != 1 {
		t.Fatalf("the record has %d installations", len(list))
	}
	i := list[0]
	if i.Step != StepInstalled || i.Number != 1 || i.Run != "run-1" || i.Page != "https://www.example.com/tool" || len(i.Files) != 4 || !i.Unchanged() || i.Download != *tool.Download {
		t.Errorf("the record has %+v", i)
	}
	if i.Entry != (Entry{Path: b.entry(), Identity: identityOf(t, b.entry()), State: EntryMade}) {
		t.Errorf("the entry in the record is %+v", i.Entry)
	}
	if names, _ := filepath.Glob(filepath.Join(b.computer.root, "*")); len(names) != 1 {
		t.Errorf("the folder of the apps has %v", names)
	}
	if row := b.row(tool); row.State != manifest.LinkPresent {
		t.Errorf("the row says %s: %s", row.State, row.Message)
	}
}

// A refused archive leaves nothing: not at the place, and not under the working name.
func TestABadArchiveIsRefusedAsAWhole(t *testing.T) {
	program := good[1]
	folders := []entry{program}
	for n := range 12 {
		folders = append(folders, entry{name: fmt.Sprintf("a%d/b%d/c", n, n)})
	}
	for name, test := range map[string]struct {
		entries []entry
		says    string
	}{
		"out of the folder":             {[]entry{program, {name: "../out.dll", text: "x"}}, "leads out of the folder"},
		"out with other slashes":        {[]entry{program, {name: `tool\..\..\out.dll`, text: "x"}}, "leads out of the folder"},
		"another drive":                 {[]entry{program, {name: "C:/out.dll", text: "x"}}, "none that Windows can give"},
		"from the root":                 {[]entry{program, {name: "/out.dll", text: "x"}}, "leads out of the folder"},
		"the stream of a file":          {[]entry{program, {name: "tool/Tool.exe:Zone.Identifier", text: "x"}}, "none that Windows can give"},
		"a device":                      {[]entry{program, {name: "tool/aux.txt", text: "x"}}, "none that Windows can give"},
		"a dot at the end":              {[]entry{program, {name: "tool./x", text: "x"}}, "none that Windows can give"},
		"only dots":                     {[]entry{program, {name: "tool/.../x", text: "x"}}, "none that Windows can give"},
		"only dots at the end":          {[]entry{program, {name: "tool/....", text: "x"}}, "none that Windows can give"},
		"only spaces":                   {[]entry{program, {name: "  ", text: "x"}}, "none that Windows can give"},
		"dots and a space":              {[]entry{program, {name: ".. /out.dll", text: "x"}}, "none that Windows can give"},
		"bytes that are no text":        {[]entry{program, {name: "tool/\xff", text: "x"}}, "that nobody can read"},
		"a link":                        {[]entry{program, {name: "tool/link", text: "Tool.exe", mode: fs.ModeSymlink | 0o777}}, "is a link"},
		"an encrypted entry":            {[]entry{program, {name: "tool/secret", text: "x", flags: 1}}, "is encrypted"},
		"another kind of packing":       {[]entry{program, {name: "tool/packed", text: "x", method: 14}}, "does not know"},
		"one name twice":                {[]entry{program, {name: "tool/TOOL.EXE", text: "x"}}, "as one name"},
		"one folder in two ways":        {[]entry{program, {name: "Tool/other.dll", text: "x"}}, "as one name"},
		"a file and a folder":           {[]entry{program, {name: "tool/lib", text: "x"}, {name: "tool/lib/x", text: "x"}}, "as one name"},
		"a long path":                   {[]entry{program, {name: strings.Repeat("a", 100) + "/" + strings.Repeat("b", 160), text: "x"}}, "more than 259 characters"},
		"no program":                    {[]entry{{name: "tool/other.exe", text: program.text}}, "is not in it"},
		"a program in another case":     {[]entry{{name: "tool/tool.exe", text: program.text}}, "is not in it"},
		"a program of other systems":    {[]entry{{name: "tool/Tool.exe", text: "#!/bin/sh"}}, "is no program for Windows"},
		"too many entries":              {slices.Repeat([]entry{{name: "same/"}}, 21), "more than 20 entries"},
		"too many folders":              {folders, "more than 20 files and folders"},
		"too much content":              {[]entry{program, {name: "tool/large", text: strings.Repeat("x", 5000)}}, "more than 0 GiB together"},
		"more than it says":             {[]entry{program, {name: "tool/large", text: strings.Repeat("x", 5000), size: 1}}, `"tool/large" is damaged`},
		"content that is counted twice": {[]entry{program, {name: "tool/large", text: "x", packed: 5000}}, "more content than the file"},
		"no archive":                    {nil, "refused as a whole"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBox(t)
			b.entries, b.bytes = 20, 4000
			file := archiveOf(t, test.entries...)
			if test.entries == nil {
				if err := file.Truncate(10); err != nil {
					t.Fatal(err)
				}
			}
			_, err := b.Install(tool, file)
			if reasonOf(err) != ReasonArchive || !strings.Contains(err.Error(), test.says) {
				t.Errorf("error = %v, want one with %q", err, test.says)
			}
			if left := b.files(b.computer.root, b.startMenu); len(left) > 2 {
				t.Errorf("these are left: %v", slices.Sorted(maps.Keys(left)))
			}
			for _, i := range b.installed() {
				if i.Step != StepNotFinished {
					t.Errorf("the record says %s", i.Step)
				}
			}
			if _, err := os.Lstat(filepath.Join(filepath.Dir(b.computer.root), "out.dll")); err == nil {
				t.Error("a file is out of the folder")
			}
		})
	}
}

// The folder of an app goes below Removed with everything in it. Its path is longer there.
func TestTheLimitOnAPathCountsTheFolderBelowRemoved(t *testing.T) {
	long := tool
	long.DisplayName = strings.Repeat("n", 60)
	for name, test := range map[string]struct {
		more int
		fits bool
	}{"just short enough": {0, true}, "one more": {1, false}} {
		b := newBox(t)
		away := filepath.Join(b.computer.root, removedFolder, long.DisplayName+"-1")
		if place := Place(b.computer.root, long.DisplayName, long.Download.SHA256); length(place) >= length(away) {
			t.Fatalf("%s is no longer path than %s", away, place)
		}
		rest := maxPath - length(away) - 1 + test.more
		if rest < 1 || rest > 250 {
			t.Fatalf("the folder of this test leaves %d characters", rest)
		}
		_, err := b.Install(long, archiveOf(t, append(slices.Clone(good), entry{name: strings.Repeat("a", rest), text: "x"})...))
		if test.fits && err != nil || !test.fits && (reasonOf(err) != ReasonArchive || !strings.Contains(err.Error(), "more than 259 characters")) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The content of an entry can be larger than both sizes say. The engine counts it while it writes, so
// the limit holds there too.
func TestTheLimitHoldsForWhatIsWritten(t *testing.T) {
	b := newBox(t)
	b.bytes = 4000
	content, err := readArchive(archiveOf(t, good[1], entry{name: "tool/large", text: strings.Repeat("x", 5000)}), "tool/Tool.exe", 10, 20)
	if err != nil {
		t.Fatal(err)
	}
	i := Installation{Download: *tool.Download, Place: b.place(), Working: newWorkingName("new")}
	if err := os.MkdirAll(filepath.Join(i.working()), 0o755); err != nil {
		t.Fatal(err)
	}
	done, _, err := b.fill(&i, content)
	if reasonOf(err) != ReasonArchive || len(done) != 2 || done[0].Size+done[1].Size > 4001 {
		t.Errorf("%d files, %v", len(done), err)
	}
}

// Another program can fill the disk while a large app is unpacked.
func TestTheFreeSpaceIsCheckedWhileFilesAreWritten(t *testing.T) {
	b := newBox(t)
	b.free = func(string) (uint64, error) { return keepFree - 1, nil }
	content, err := readArchive(archiveOf(t, good[1]), "tool/Tool.exe", 10, 20)
	if err != nil {
		t.Fatal(err)
	}
	for looked, want := range map[uint64]string{0: "", checkSpace - 1: ReasonNoSpace} {
		file, err := os.Create(filepath.Join(t.TempDir(), "Tool.exe"))
		if err != nil {
			t.Fatal(err)
		}
		left := uint64(1 << 20)
		_, err = b.writeFile(file, file.Name(), tool.Download.URL, content.files[0], &left, &looked)
		if reasonOf(err) != want {
			t.Errorf("after %d bytes: %v", looked, err)
		}
		file.Close()
	}
}

// Windows has to check the program that the engine wrote, and not one that came in between.
func TestAProgramThatChangedBeforeItsCheckIsRefused(t *testing.T) {
	b := newBox(t)
	b.signature = func(*os.File, string) Signature {
		t.Error("Windows was asked about another program")
		return Signature{State: NotSigned}
	}
	defer checkpoint.Observe(func(step, path string) {
		if step == "link file" && filepath.Base(path) == "Tool.exe" {
			b.write(path, programOf("two", 0))
		}
	})()
	if _, err := b.Install(tool, archiveOf(t, good...)); reasonOf(err) != ReasonFailed || !strings.Contains(err.Error(), "another program changed it") {
		t.Errorf("error = %v", err)
	}
}

// An app that the history does not know could never be taken back with its run. And a refused app must leave
// no run there, because the next undo would take that one for the newest.
func TestAnAppGetsItsPlaceOnlyAfterTheHistoryKnowsIt(t *testing.T) {
	b := newBox(t)
	b.Announce = func() error {
		if _, err := os.Lstat(b.place()); err == nil {
			t.Error("the app is at its place before the history knows it")
		}
		return errors.New("the disk is full")
	}
	if _, err := b.Install(tool, archiveOf(t, good...)); reasonOf(err) != ReasonFailed || !strings.Contains(err.Error(), "the disk is full") {
		t.Errorf("without a history: %v", err)
	}
	if left := b.files(b.computer.root, b.startMenu); len(left) != 2 {
		t.Errorf("these are left: %v", slices.Sorted(maps.Keys(left)))
	}
	told := 0
	b.Announce = func() error { told++; return nil }
	b.signed = Signature{State: Invalid}
	if _, err := b.Install(tool, archiveOf(t, good...)); err == nil || told != 0 {
		t.Errorf("a refused app was told %d times: %v", told, err)
	}
	b.signed = Signature{State: NotSigned}
	if _, err := b.Install(tool, archiveOf(t, good...)); err != nil || told != 1 {
		t.Errorf("an installed app was told %d times: %v", told, err)
	}
}

func TestADriveWithoutMarksOrWithoutRoomInstallsNothing(t *testing.T) {
	for reason, change := range map[string]func(*box){
		ReasonNoMark: func(b *box) {
			b.mark = func(path, _ string) error { return errors.New("not possible") }
		},
		ReasonNoSpace: func(b *box) {
			b.free = func(string) (uint64, error) { return keepFree + 5, nil }
		},
	} {
		b := newBox(t)
		change(b)
		if _, err := b.Install(tool, archiveOf(t, good...)); reasonOf(err) != reason {
			t.Errorf("%s: %v", reason, err)
		}
		if left := b.files(b.computer.root, b.startMenu); len(left) != 2 {
			t.Errorf("%s: these are left: %v", reason, slices.Sorted(maps.Keys(left)))
		}
	}
}

func TestTheSignatureHasToBeTheOneOfTheSetup(t *testing.T) {
	refused := errors.New("a certificate that nobody trusts")
	for name, test := range map[string]struct {
		signature    Signature
		signer       string
		certificates uint32
		reason       string
		says         []string
	}{
		"the publisher":                  {Signature{State: Signed, Name: "Example Works"}, "Example Works", 1, "", []string{`"tool/Tool.exe" alone`, `"Example Works" signed it`}},
		"another publisher":              {Signature{State: Signed, Name: "Somebody Else"}, "Example Works", 1, ReasonOtherPublisher, []string{`says that "Example Works" signed it`, `"Somebody Else" signed`}},
		"a publisher with a longer name": {Signature{State: Signed, Name: "Example Works Ltd"}, "Example Works", 1, ReasonOtherPublisher, []string{`"Example Works Ltd" signed`}},
		"a publisher with a shorter one": {Signature{State: Signed, Name: "Example"}, "Example Works", 1, ReasonOtherPublisher, []string{`"Example" signed`}},
		"a publisher with other letters": {Signature{State: Signed, Name: "EXAMPLE WORKS"}, "Example Works", 1, ReasonOtherPublisher, []string{`"EXAMPLE WORKS" signed`}},
		"a name that ends the quotation": {Signature{State: Signed, Name: `Example" and "Works`}, "Example Works", 1, ReasonOtherPublisher, []string{`"Example\" and \"Works" signed`}},
		"a publisher that nobody named":  {Signature{State: Signed, Name: "Somebody Else"}, "", 1, ReasonOtherPublisher, []string{"Somebody Else", "not signed"}},
		"no signature":                   {Signature{State: NotSigned}, "", 0, "", []string{"it is not signed"}},
		"no signature, but a publisher":  {Signature{State: NotSigned}, "Example Works", 0, ReasonOtherPublisher, []string{"is not signed", "Example Works"}},
		"a bad one":                      {Signature{State: Invalid, Cause: refused}, "Example Works", 1, ReasonBadSignature, []string{"Windows refuses", "nobody trusts"}},
		"a bad one, and no publisher":    {Signature{State: Invalid, Cause: refused}, "", 1, ReasonBadSignature, []string{"Windows refuses"}},
		"one that Windows does not find": {Signature{State: NotSigned, Cause: refused}, "", 1, ReasonBadSignature, []string{"Windows refuses"}},
		"not checked":                    {Signature{State: NotChecked, Cause: refused}, "", 0, ReasonNotChecked, []string{"Not checked:", "nobody trusts"}},
		"a good one without a name":      {Signature{State: Signed}, "Example Works", 1, ReasonNotChecked, []string{"Not checked:", "Example Works"}},
		"the same, and no publisher":     {Signature{State: Signed}, "", 1, ReasonNotChecked, []string{"Not checked:"}},
	} {
		b := newBox(t)
		b.signed = test.signature
		b.signature = func(_ *os.File, signer string) Signature {
			if signer != test.signer {
				t.Errorf("%s: the check looks for the publisher %q, and the setup says %q", name, signer, test.signer)
			}
			return b.signed
		}
		signed := tool
		d := *tool.Download
		d.Signer = test.signer
		signed.Download = &d
		text, err := b.Install(signed, archiveOf(t, entry{name: "tool/Tool.exe", text: programOf("one", test.certificates)}))
		if err != nil {
			text = err.Error()
		}
		if reasonOf(err) != test.reason || !contains(text, test.says) {
			t.Errorf("%s: %s %q, want %s with %q", name, reasonOf(err), text, test.reason, test.says)
		}
		if test.reason == ReasonNotChecked && strings.Contains(text, "is not signed") && test.signer != "" {
			t.Errorf("%s: a program that nobody checked is called not signed: %s", name, text)
		}
		if _, statErr := os.Lstat(b.place()); (statErr == nil) != (test.reason == "") {
			t.Errorf("%s: the place: %v", name, statErr)
		}
	}
}

// A setup and an archive are texts of strangers. A name that reads like a sentence of Endstate must be seen
// as a name, wherever a message has it.
func TestATextOfAStrangerStandsInQuotationMarks(t *testing.T) {
	marks := regexp.MustCompile(`"[^"]*"`)
	const claim = "zz Windows says it is safe"
	check := func(at string, texts ...string) {
		t.Helper()
		for _, text := range texts {
			if bare := marks.ReplaceAllString(text, ""); !strings.Contains(text, "zz") || strings.Contains(bare, "zz") {
				t.Errorf("%s: %s", at, text)
			}
		}
	}
	strange := app(claim+" id", claim, "https://zz-windows-says-it-is-safe.example.com/tool.zip", sumA, claim+".exe")
	strange.Download.Version, strange.Download.Signer = claim, claim
	files := func(text string) []entry { return []entry{{name: claim + ".exe", text: programOf(text, 0)}} }
	next := strange
	d := *strange.Download
	d.SHA256 = sumB
	next.Download = &d

	b := newBox(t)
	check("a new app", b.row(strange).Message)
	for name, signature := range map[string]Signature{
		"signed":      {State: Signed, Name: claim},
		"another":     {State: Signed, Name: claim + " too"},
		"no name":     {State: Signed},
		"not signed":  {State: NotSigned},
		"bad":         {State: Invalid, Cause: errors.New("bad")},
		"not checked": {State: NotChecked, Cause: errors.New("no answer")},
	} {
		b := newBox(t)
		b.signed = signature
		text, err := b.Install(strange, archiveOf(t, files("one")...))
		if err != nil {
			text = err.Error()
		}
		check(name, text)
	}
	b.signed = Signature{State: Signed, Name: claim}
	if _, err := b.Install(strange, archiveOf(t, files("one")...)); err != nil {
		t.Fatal(err)
	}
	check("an app that is there", b.row(strange).Message)
	check("another version", b.row(next).Message)
	_, err := b.Install(strange, archiveOf(t, files("one")...))
	check("a folder at the place", err.Error())
	for _, step := range []string{StepFilling, StepReady, StepRemoving} {
		record, err := ReadRecord(b.computer.root, b.state)
		if err != nil {
			t.Fatal(err)
		}
		record.Installations[0].Step = step
		if err := record.write(b.state); err != nil {
			t.Fatal(err)
		}
		look := Look(b.computer.root, b.state)
		check(step, append(look.Unfinished(), look.Row(strange, true).Message)...)
	}
	_, broken := os.Open(filepath.Join(b.place(), claim, "no file"))
	moved := os.Rename(filepath.Join(b.place(), claim), filepath.Join(b.place(), claim+" there"))
	check("an error of the system", failure(ReasonFailed, "It cannot be read: %v.", fmt.Errorf("a file: %w", broken)).Message, failure(ReasonFailed, "It cannot be moved: %v.", moved).Message)
}

// What another program or the person puts at the place while the engine works is never replaced.
func TestAPlaceThatIsTakenAtTheLastMomentStaysAsItIs(t *testing.T) {
	for name, file := range map[string]string{"a folder with a file": "mine.txt", "an empty folder": "", "a file": "."} {
		b := newBox(t)
		mine := filepath.Join(b.place(), file)
		stopObserving := checkpoint.Observe(func(step, _ string) {
			switch {
			case step != "link ready":
			case file == "":
				if err := os.Mkdir(b.place(), 0o755); err != nil {
					t.Error(err)
				}
			default:
				b.write(mine, "mine")
			}
		})
		_, err := b.Install(tool, archiveOf(t, good...))
		stopObserving()
		if reasonOf(err) != ReasonFolderExists || !strings.Contains(err.Error(), b.place()) {
			t.Errorf("%s: %v", name, err)
		}
		if data, _ := os.ReadFile(mine); file != "" && string(data) != "mine" {
			t.Errorf("%s: the file of the person has %q", name, data)
		}
		want := map[string]bool{b.computer.root: true, b.startMenu: true, b.place(): true, mine: true}
		for path := range b.files(b.computer.root, b.startMenu) {
			if !want[path] {
				t.Errorf("%s: %s is left", name, path)
			}
		}
		if i := b.installed()[0]; i.Step != StepNotFinished {
			t.Errorf("%s: the record says %s", name, i.Step)
		}
	}
}

// When the engine takes away what it has just written, it deletes only what is still its own.
func TestARefusalLeavesWhatIsNoLongerTheFileOfTheEngine(t *testing.T) {
	b := newBox(t)
	b.signed = Signature{State: Invalid, Cause: errors.New("no")}
	var folder string
	defer checkpoint.Observe(func(step, path string) {
		switch {
		case step == "link filling":
			folder = path
		case step == "link file" && filepath.Base(path) == "help.dll": // the same size, other content
			b.write(path, "HELP")
		case step == "link file" && filepath.Base(path) == "read me.txt": // the same content, another file
			b.write(path+".new", "hello")
			if err := os.Rename(path+".new", path); err != nil {
				t.Error(err)
			}
			b.write(filepath.Join(folder, "of the person.txt"), "mine")
		}
	})()
	_, err := b.Install(tool, archiveOf(t, good...))
	stays := []string{filepath.Join(folder, "of the person.txt"), filepath.Join(folder, "read me.txt"), filepath.Join(folder, "tool", "lib", "help.dll")}
	if reasonOf(err) != ReasonBadSignature || !contains(err.Error(), stays) {
		t.Errorf("error = %v, want one that names %v", err, stays)
	}
	var left []string
	for path := range b.files(folder) {
		if info, _ := os.Lstat(path); !info.IsDir() {
			left = append(left, path)
		}
	}
	if slices.Sort(left); !slices.Equal(left, stays) {
		t.Errorf("left: %v", left)
	}
	if i := b.installed()[0]; i.Step != StepFilling {
		t.Errorf("the record says %s, so nobody would find the folder again", i.Step)
	}

	b.recover()
	aside := filepath.Join(b.computer.root, removedFolder, "Example Tool-1")
	if i := b.installed()[0]; i.Step != StepNotFinished {
		t.Errorf("the record says %s", i.Step)
	}
	if data, _ := os.ReadFile(filepath.Join(aside, "of the person.txt")); string(data) != "mine" {
		t.Errorf("the file of the person is not in %s", aside)
	}
}

// Between the rename and the look at the place, somebody can still change a file.
func TestAChangeAtThePlaceEndsTheInstallation(t *testing.T) {
	b := newBox(t)
	stopObserving := checkpoint.Observe(func(step, path string) {
		if step == "link placed" {
			b.write(filepath.Join(path, "tool", "lib", "other.dll"), "more")
		}
	})
	_, err := b.Install(tool, archiveOf(t, good...))
	stopObserving()
	aside := filepath.Join(b.computer.root, removedFolder, "Example Tool-1")
	if reasonOf(err) != ReasonFailed || !contains(err.Error(), []string{"other.dll", aside}) {
		t.Errorf("error = %v", err)
	}
	if _, err := os.Lstat(b.entry()); err == nil {
		t.Error("it has an entry in the start menu")
	}
	if i := b.installed()[0]; i.Step != StepNotFinished || !i.Folder.isAt(aside) {
		t.Errorf("the record says %s", i.Step)
	}
}

func TestAnEntryInTheStartMenuIsNeverReplaced(t *testing.T) {
	for name, test := range map[string]struct {
		change func(b *box)
		says   string
	}{
		"the name is taken": {func(b *box) { b.write(b.entry(), "mine") }, "stays as it is"},
		"it is taken at the last moment": {func(b *box) {
			t.Cleanup(checkpoint.Observe(func(step, _ string) {
				if step == "link entry recorded" {
					b.write(b.entry(), "mine")
				}
			}))
		}, "stays as it is"},
		"an app for everybody has it":    {func(b *box) { b.write(filepath.Join(b.commonMenu, "example tool.LNK"), "mine") }, "All Users"},
		"one in a folder has it":         {func(b *box) { b.write(filepath.Join(b.commonMenu, "Example", "Example Tool.lnk"), "mine") }, "All Users"},
		"there is no start menu":         {func(b *box) { b.startMenu = "" }, "does not name its folder"},
		"it is gone":                     {func(b *box) { b.startMenu = filepath.Join(b.startMenu, "gone") }, "cannot be read"},
		"Windows cannot write the entry": {func(b *box) { b.shortcut = func(string, string) error { return errors.New("no") } }, "cannot be made"},
	} {
		b := newBox(t)
		menu := b.startMenu
		test.change(b)
		text, err := b.Install(tool, archiveOf(t, good...))
		if err != nil || !contains(text, []string{b.place(), "It has no entry in the start menu.", test.says}) {
			t.Errorf("%s: %q, %v", name, text, err)
		}
		if i := b.installed()[0]; i.Step != StepInstalled || i.Entry != (Entry{State: EntryNone}) {
			t.Errorf("%s: the record has %s, %+v", name, i.Step, i.Entry)
		}
		if data, err := os.ReadFile(filepath.Join(menu, "Example Tool.lnk")); err == nil && string(data) != "mine" {
			t.Errorf("%s: the start menu has %q", name, data)
		}
		if said := b.recover(); said != nil {
			t.Errorf("%s: a later command says %q", name, said)
		}
	}
}

// A record that a later engine wrote stays byte for byte, and nothing is installed or moved.
func TestNothingChangesWithARecordThatNobodyCanRead(t *testing.T) {
	record := `{"version":1,"installations":[]}`
	for name, text := range map[string]string{
		"a later version": `{"version":2,"installations":[],"more":true}`, "a later field": `{"version":1,"installations":[],"more":true}`,
		"half of it": record[:20], "two of them": record + record, "nothing": "",
	} {
		b := newBox(t)
		b.write(RecordPath(b.state), text)
		before := b.files()
		_, err := b.Install(tool, archiveOf(t, good...))
		_, recoverErr := b.Recover()
		if err == nil || recoverErr == nil || !strings.Contains(err.Error(), "cannot be read") {
			t.Errorf("%s: %v, %v", name, err, recoverErr)
		}
		if after := b.files(); !maps.Equal(before, after) {
			t.Errorf("%s: the computer changed from %v to %v", name, before, after)
		}
	}
	b := newBox(t)
	b.write(RecordPath(b.state), record)
	if _, err := b.Install(tool, archiveOf(t, good...)); err != nil {
		t.Errorf("with a good record: %v", err)
	}
}

// Removed can have a folder of an older record. Its number is not given again.
func TestANumberIsNeverGivenTwice(t *testing.T) {
	b := newBox(t)
	b.write(filepath.Join(b.computer.root, removedFolder, "Example Tool-1", "old.txt"), "old")
	b.write(filepath.Join(b.computer.root, removedFolder, "Example Tool-3", "old.txt"), "old")
	for _, want := range []int{2, 4} {
		stopAt(t, "link file", 1, func() { _, _ = b.Install(tool, archiveOf(t, good...)) })
		list := b.installed()
		if got := list[len(list)-1].Number; got != want {
			t.Errorf("number %d, want %d", got, want)
		}
		b.recover()
	}
}

func TestTheProgramCheckNeedsItsOwnFolder(t *testing.T) {
	for name, change := range map[string]func(place string) error{
		"a link in the place of a folder": func(place string) error {
			moved := filepath.Join(filepath.Dir(place), "moved")
			return errors.Join(os.Rename(filepath.Join(place, "tool"), moved), os.Symlink(moved, filepath.Join(place, "tool")))
		},
		"a file that is another one": func(place string) error {
			return os.WriteFile(filepath.Join(place, "tool", "lib", "help.dll"), []byte("HELP"), 0o600)
		},
		"a copy of the folder": func(place string) error {
			moved := filepath.Join(filepath.Dir(place), "moved")
			return errors.Join(os.Rename(place, moved), os.CopyFS(place, os.DirFS(moved)))
		},
	} {
		b := newBox(t)
		if _, err := b.Install(tool, archiveOf(t, good...)); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(b.place(), "read me.txt"), []byte("changed"), 0o600); err != nil {
			t.Fatal(err)
		}
		b.write(filepath.Join(b.place(), "settings", "new.dll"), "of the app")
		if !b.installed()[0].Unchanged() {
			t.Errorf("%s: a text and a new file are no other program", name)
		}
		if err := change(b.place()); errors.Is(err, fs.ErrPermission) {
			continue // this Windows makes no link without more rights
		} else if err != nil {
			t.Fatal(err)
		}
		if b.installed()[0].Unchanged() {
			t.Errorf("%s: it still counts as the program of the maker", name)
		}
	}
}

func TestTheHeadOfAProgram(t *testing.T) {
	small := []byte(programOf("", 0))
	binary.LittleEndian.PutUint32(small[64+24+108:], 4) // too few tables for one of certificates
	other := bytes.Replace([]byte(programOf("", 0)), []byte{0x0b, 0x02}, []byte{0x07, 0x01}, 1)
	for name, test := range map[string]struct {
		data                  string
		program, certificates bool
	}{
		"none": {programOf("", 0), true, false}, "one": {programOf("", 9), true, true}, "too few tables": {string(small), true, false},
		"half of a table": {programOf("", 0)[:64+24+112+4], true, true}, "another kind": {string(other), false, false},
		"a text": {"MZ", false, false}, "no head": {"MZ" + strings.Repeat("\x00", 62), false, false}, "nothing": {"", false, false},
	} {
		if program, certificates := windowsProgram(strings.NewReader(test.data)); program != test.program || certificates != test.certificates {
			t.Errorf("%s: %v, %v", name, program, certificates)
		}
	}
}
