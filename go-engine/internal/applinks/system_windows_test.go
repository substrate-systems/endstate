// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"bufio"
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/proclist"
	"golang.org/x/sys/windows"
)

// testSystem is this Windows itself.
func testSystem() (s system, unmark func(path string)) {
	return thisSystem(), func(path string) { _ = os.Remove(path + zone) }
}

func TestTheMarkIsTheOneOfExplorer(t *testing.T) {
	b := newBox(t)
	if _, err := b.Install(tool, archiveOf(t, good...)); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(b.place(), "tool", "Tool.exe")
	want := "[ZoneTransfer]\r\nZoneId=3\r\nHostUrl=https://downloads.example.com/tool-1.2.zip\r\n"
	if data, err := os.ReadFile(program + zone); err != nil || string(data) != want {
		t.Errorf("the mark is %q, %v", data, err)
	}
	if _, err := os.ReadFile(b.entry() + zone); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the entry in the start menu has a mark too: %v", err)
	}
	if err := os.WriteFile(program+zone, []byte("[ZoneTransfer]\r\nZoneId=30\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b.marked(program) == nil {
		t.Error("another zone counts as the internet")
	}
}

// Another program that reads a file, such as a virus scanner, can keep the engine from deleting it.
func TestAFileThatAnotherProgramHoldsStaysAndIsNamed(t *testing.T) {
	b := newBox(t)
	b.signed = Signature{State: Invalid, Cause: errors.New("no")}
	var held string
	stopObserving := checkpoint.Observe(func(step, path string) {
		if step != "link file" || filepath.Base(path) != "help.dll" {
			return
		}
		held = path
		name, err := windows.UTF16PtrFromString(path)
		if err != nil {
			t.Error(err)
			return
		}
		handle, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
		if err != nil {
			t.Error(err)
			return
		}
		t.Cleanup(func() { windows.CloseHandle(handle) })
	})
	_, err := b.Install(tool, archiveOf(t, good...))
	stopObserving()
	if held == "" || reasonOf(err) != ReasonBadSignature || !strings.Contains(err.Error(), held) {
		t.Errorf("error = %v, want one that names %q", err, held)
	}
	for path := range b.files(b.computer.root) {
		if info, statErr := os.Lstat(path); statErr == nil && !info.IsDir() && path != held {
			t.Errorf("%s stays too", path)
		}
	}
}

// The checksum was compared, so nobody may change or replace the download until it is unpacked.
// Windows renames the folder of a program that runs, so only the engine itself can keep it there. A file that
// a program holds is the opposite: there Windows refuses, and the app has to stay whole.
func TestAnAppThatRunsOrHasAnOpenFileStays(t *testing.T) {
	const child = "ENDSTATE_TEST_APP_THAT_RUNS"
	if os.Getenv(child) != "" {
		fmt.Println("ready")
		_, _ = io.Copy(io.Discard, os.Stdin) // until the test closes it
		return
	}
	b := withTool(t)
	program, held := filepath.Join(b.place(), "tool", "Tool.exe"), filepath.Join(b.place(), "tool", "mine.txt")
	own, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	b.write(program, string(own))
	b.write(held, "mine")
	stays := func(want string) {
		t.Helper()
		before := b.files(b.computer.root, b.startMenu)
		app, err := b.Remove(1, Programs{List: proclist.List, File: proclist.Path}, false)
		if reasonOf(err) != want {
			t.Errorf("%+v, %v, want %s", app, err, want)
		} else if text := err.Error(); strings.Contains(text, "..") || strings.Contains(text, "rename") {
			t.Errorf("a person reads %q", text)
		}
		if other := changed(before, b.files(b.computer.root, b.startMenu)); len(other) != 0 || b.installed()[0].Step != StepInstalled {
			t.Errorf("%s: something changed: %q, and the step is %s", want, other, b.installed()[0].Step)
		}
	}

	app := exec.Command(program, "-test.run=^TestAnAppThatRunsOrHasAnOpenFileStays$")
	app.Env = append(os.Environ(), child+"=1")
	in, inErr := app.StdinPipe()
	out, outErr := app.StdoutPipe()
	if err := cmp.Or(inErr, outErr, app.Start()); err != nil {
		t.Fatal(err)
	}
	_, readErr := bufio.NewReader(out).ReadString('\n')
	stays(ReasonRuns)
	if err := cmp.Or(readErr, in.Close(), app.Wait()); err != nil {
		t.Fatal(err)
	}

	name, err := windows.UTF16PtrFromString(held)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	stays(ReasonNotMoved)
	if err := windows.CloseHandle(handle); err != nil {
		t.Fatal(err)
	}
	if gone, err := b.Remove(1, Programs{List: proclist.List, File: proclist.Path}, false); err != nil || gone.Status != StepRemoved {
		t.Errorf("after the program and the file closed: %+v, %v", gone, err)
	}
}

func TestNoOtherProgramCanOpenTheDownload(t *testing.T) {
	folder := t.TempDir()
	file, err := createTemporary(folder)
	if err != nil {
		t.Fatal(err)
	}
	if other, err := os.Open(file.Name()); err == nil {
		other.Close()
		t.Error("another program opened it")
	}
	if os.Rename(file.Name(), file.Name()+"-moved") == nil {
		t.Error("another program renamed it")
	}
	file.Close()
	if left, err := os.ReadDir(folder); err != nil || len(left) != 0 {
		t.Errorf("it left %v (%v)", left, err)
	}
}

// Nobody can put another folder at the working name between two files.
func TestTheFolderIsHeldWhileFilesAreWritten(t *testing.T) {
	b := newBox(t)
	var working string
	tried := 0
	defer checkpoint.Observe(func(step, path string) {
		switch step {
		case "link filling":
			working = path
		case "link file", "link ready":
			if tried++; os.Rename(working, working+"-moved") == nil {
				t.Errorf("%s: another program renamed the folder", step)
			}
		}
	})()
	if _, err := b.Install(tool, archiveOf(t, good...)); err != nil || tried == 0 {
		t.Errorf("%d tries, %v", tried, err)
	}
}

// Windows itself reads the entry back: it starts the program in the folder of the program.
func TestTheEntryLeadsToTheProgram(t *testing.T) {
	b := newBox(t)
	if _, err := b.Install(tool, archiveOf(t, good...)); err != nil {
		t.Fatal(err)
	}
	link, done, err := newShellLink()
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	var file *comObject
	if err := link.call(queryInterface, uintptr(unsafe.Pointer(&persistFile)), uintptr(unsafe.Pointer(&file))); err != nil {
		t.Fatal(err)
	}
	defer file.call(release)
	name, err := windows.UTF16PtrFromString(b.entry())
	if err != nil {
		t.Fatal(err)
	}
	const load, getPath, getWorkingDirectory = 5, 3, 8
	if err := file.call(load, uintptr(unsafe.Pointer(name)), 0); err != nil {
		t.Fatal(err)
	}
	var program, folder [windows.MAX_LONG_PATH]uint16
	const asWritten = 4 // SLGP_RAWPATH
	if err := link.call(getPath, uintptr(unsafe.Pointer(&program[0])), uintptr(len(program)), 0, asWritten); err != nil {
		t.Fatal(err)
	}
	if err := link.call(getWorkingDirectory, uintptr(unsafe.Pointer(&folder[0])), uintptr(len(folder))); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(b.place(), "tool", "Tool.exe")
	if got := windows.UTF16ToString(program[:]); !samePath(t, got, want) {
		t.Errorf("it starts %q, want %q", got, want)
	}
	if got := windows.UTF16ToString(folder[:]); !samePath(t, got, filepath.Dir(want)) {
		t.Errorf("it starts in %q", got)
	}
}

// samePath compares what two paths lead to, because Windows can give a long name for a short one.
func samePath(t *testing.T, a, b string) bool {
	t.Helper()
	return identityOf(t, a) == identityOf(t, b)
}

func TestWindowsNamesItsStartMenu(t *testing.T) {
	own, common := StartMenu()
	for _, folder := range []string{own, common} {
		if info, err := os.Stat(folder); err != nil || !info.IsDir() {
			t.Errorf("%q: %v", folder, err)
		}
	}
	if strings.EqualFold(own, common) {
		t.Errorf("both are %q", own)
	}
}

// signedProgram is a program that golang.org/x/sys publishes for its own tests, and signedBy its publisher.
func signedProgram(t *testing.T) []byte {
	t.Helper()
	module, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "golang.org/x/sys").Output()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(module)), "windows", "testdata", "ev-signed-file.exe"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

const signedBy = "WireGuard LLC"

// signatureAt is what this Windows says of the program at path, when the setup says that signer signed it.
func signatureAt(t *testing.T, path, signer string) Signature {
	t.Helper()
	file, err := holdToRead(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	return (Installer{system: thisSystem()}).signatureOf(file, signer)
}

func TestWindowsChecksTheSignatureOfAProgram(t *testing.T) {
	own, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data := signedProgram(t)
	head := int(binary.LittleEndian.Uint32(data[60:])) + 24
	table := head + 96 + 4*8 // of certificates, in a program for 32 bit
	if binary.LittleEndian.Uint16(data[head:]) == 0x20b {
		table += 16
	}
	place := int(binary.LittleEndian.Uint32(data[table:]))
	changed := func(at int, with byte) string {
		other := append([]byte(nil), data...)
		for n := at; n < len(other) && (with != 0 || n == at); n++ {
			other[n] += with | 1
		}
		path := filepath.Join(t.TempDir(), "changed.exe")
		if err := os.WriteFile(path, other, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	unchanged := filepath.Join(t.TempDir(), "signed.exe")
	if err := os.WriteFile(unchanged, data, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		path   string
		states []string
		name   string
	}{
		"a program without one":   {own, []string{NotSigned}, ""},
		"a signed program":        {unchanged, []string{Signed}, signedBy},
		"one with a changed byte": {changed(place/2, 0), []string{Invalid}, ""},
		// The contract refuses the app with both answers. Only "not signed" would be wrong.
		"one that nobody can read": {changed(place+8, 0x54), []string{Invalid, NotChecked}, ""},
	} {
		if got := signatureAt(t, test.path, signedBy); !slices.Contains(test.states, got.State) || got.Name != test.name {
			t.Errorf("%s: %+v, want one of %v and %q", name, got, test.states, test.name)
		}
	}
}

// A check that stays open keeps memory of Windows. A Windows without one of the functions must not end the
// engine, and must not install a program whose publisher nobody read.
func TestEachCheckEndsAndAMissingFunctionNamesNobody(t *testing.T) {
	path := filepath.Join(t.TempDir(), "signed.exe")
	if err := os.WriteFile(path, signedProgram(t), 0o600); err != nil {
		t.Fatal(err)
	}
	own, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	verify, functions := verifyTrust, toCertificate
	defer func() { verifyTrust, toCertificate = verify, functions }()
	open, checks := map[windows.Handle]bool{}, 0
	verifyTrust = func(window windows.HWND, action *windows.GUID, data *windows.WinTrustData) error {
		check := data.StateData
		answer := verify(window, action, data)
		switch data.StateAction {
		case windows.WTD_STATEACTION_VERIFY:
			checks++
			open[data.StateData] = true
		case windows.WTD_STATEACTION_CLOSE:
			if !open[check] {
				t.Error("a check ended that was not open")
			}
			delete(open, check)
		}
		return answer
	}
	for missing := -1; missing < len(functions); missing++ {
		toCertificate = slices.Clone(functions)
		want := signedBy
		if missing >= 0 {
			want = ""
			toCertificate[missing] = windows.NewLazySystemDLL("wintrust.dll").NewProc("NoSuchFunction")
		}
		got := signatureAt(t, path, signedBy)
		if got.State != Signed || got.Name != want {
			t.Errorf("without function %d: %+v, want %q", missing, got, want)
		}
		if _, err := got.fits("Tool.exe", signedBy); (err == nil) != (missing < 0) || err != nil && (reasonOf(err) != ReasonNotChecked || !strings.HasPrefix(err.Error(), "Not checked")) {
			t.Errorf("without function %d: %v", missing, err)
		}
	}
	signatureAt(t, own, "")
	if len(open) != 0 || checks < 5 {
		t.Errorf("%d of %d checks stay open", len(open), checks)
	}
}

// Without a network no list answers, and a program with a good signature installs all the same.
func TestAListThatDoesNotAnswerRefusesNoProgram(t *testing.T) {
	path := filepath.Join(t.TempDir(), "signed.exe")
	if err := os.WriteFile(path, signedProgram(t), 0o600); err != nil {
		t.Fatal(err)
	}
	signatureAt(t, path, signedBy) // so that this Windows has loaded the authorities, and no look comes twice for that
	verify := verifyTrust
	defer func() { verifyTrust = verify }()
	for answer, test := range map[windows.Handle]struct {
		want  Signature
		lists []bool // of each look
	}{
		windows.CRYPT_E_REVOCATION_OFFLINE: {Signature{State: Signed, Name: signedBy, NoList: true}, []bool{false, true, false}},
		windows.CERT_E_REVOKED:             {Signature{State: Invalid}, []bool{false, true}},
	} {
		var lists []bool
		verifyTrust = func(window windows.HWND, action *windows.GUID, data *windows.WinTrustData) error {
			err := verify(window, action, data)
			if data.StateAction == windows.WTD_STATEACTION_VERIFY {
				asks := data.RevocationChecks == windows.WTD_REVOKE_WHOLECHAIN
				if lists = append(lists, asks); asks == (data.ProvFlags&windows.WTD_CACHE_ONLY_URL_RETRIEVAL != 0) {
					t.Errorf("%x: a look with lists %v has the flags %x", uint32(answer), asks, data.ProvFlags)
				}
				if asks {
					return syscall.Errno(uint32(answer))
				}
			}
			return err
		}
		got := signatureAt(t, path, signedBy)
		if got.State != test.want.State || got.Name != test.want.Name || got.NoList != test.want.NoList || !slices.Equal(lists, test.lists) {
			t.Errorf("%x: %+v after %v, want %+v", uint32(answer), got, lists, test)
		}
	}
}

// A new Windows has not loaded the authorities of most programs. The first look then says that nobody vouches
// for a good program, or that it expired, because nobody can check its time stamp. The engine lets Windows load
// both authorities once, and asks no address that the program names.
func TestAnAuthorityThatIsNotLoadedYetRefusesNoGoodProgram(t *testing.T) {
	path := filepath.Join(t.TempDir(), "signed.exe")
	if err := os.WriteFile(path, signedProgram(t), 0o600); err != nil {
		t.Fatal(err)
	}
	signatureAt(t, path, signedBy) // so that this Windows knows the authorities from the second look on
	verify, build := verifyTrust, buildChain
	defer func() { verifyTrust, buildChain = verify, build }()
	for name, test := range map[string]struct {
		answer windows.Handle
		times  int // how many looks have this answer
		want   string
		loads  bool
	}{
		"the authority":           {windows.CERT_E_UNTRUSTEDROOT, 1, Signed, true},
		"no way to it":            {windows.CERT_E_CHAINING, 1, Signed, true},
		"the one of the stamp":    {windows.TRUST_E_TIME_STAMP, 1, Signed, true},
		"no time to compare with": {windows.CERT_E_EXPIRED, 1, Signed, true},
		"nobody knows it":         {windows.CERT_E_UNTRUSTEDROOT, 9, NotChecked, true},
		"too old, with its stamp": {windows.CERT_E_EXPIRED, 9, Invalid, true}, // Windows can check the stamp of this program
		"another fault":           {windows.TRUST_E_BAD_DIGEST, 1, Invalid, false},
	} {
		looks, loaded := 0, []string{}
		verifyTrust = func(window windows.HWND, action *windows.GUID, data *windows.WinTrustData) error {
			err := verify(window, action, data)
			if data.StateAction == windows.WTD_STATEACTION_VERIFY {
				if looks++; looks <= test.times {
					return syscall.Errno(uint32(test.answer))
				}
			}
			return err
		}
		buildChain = func(engine windows.Handle, leaf *windows.CertContext, at *windows.Filetime, store windows.Handle, wanted *windows.CertChainPara, flags uint32, reserved uintptr, found **windows.CertChainContext) error {
			if flags != 0x2000 {
				t.Errorf("%s: the flags are %x, and only the one against the addresses is right", name, flags)
			}
			const cached = 4 // CERT_CHAIN_CACHE_ONLY_URL_RETRIEVAL, so that the test asks nobody
			err := build(engine, leaf, at, store, wanted, flags|cached, reserved, found)
			if err != nil {
				t.Errorf("%s: %v", name, err)
				return err
			}
			if chains := unsafe.Slice((*found).Chains, (*found).ChainCount); len(chains) == 0 || chains[0].NumElements < 2 {
				t.Errorf("%s: Windows finds no authority with the certificates of the program", name)
			}
			loaded = append(loaded, publisherOf(copyOf(&providerCertificate{size: uint32(unsafe.Sizeof(providerCertificate{})), certificate: leaf})))
			return nil
		}
		got := signatureAt(t, path, signedBy)
		if got.State != test.want || (got.Name == signedBy) != (test.want == Signed) {
			t.Errorf("%s: %+v, want %s", name, got, test.want)
		}
		if test.loads != (len(loaded) == 2 && loaded[0] == signedBy && loaded[1] != signedBy) || !test.loads && len(loaded) != 0 {
			t.Errorf("%s: loaded for %q", name, loaded)
		}
	}
}

// Windows can give nothing, or something of another size than the engine knows.
func TestACertificateThatWindowsDoesNotGiveIsNoName(t *testing.T) {
	data := []byte("certificate")
	good := windows.CertContext{EncodedCert: &data[0], Length: uint32(len(data))}
	usual := uint32(unsafe.Sizeof(providerCertificate{}))
	for name, from := range map[string]*providerCertificate{
		"nothing": nil, "no size": {certificate: &good}, "a smaller one": {size: usual - 1, certificate: &good}, "no certificate": {size: usual},
		"no text": {size: usual, certificate: &windows.CertContext{Length: 11}}, "a huge one": {size: usual, certificate: &windows.CertContext{EncodedCert: &data[0], Length: 64<<10 + 1}},
	} {
		if got := copyOf(from); got != nil {
			t.Errorf("%s: %q", name, got)
		}
	}
	got := copyOf(&providerCertificate{size: usual, certificate: &good})
	data[0] = 'C'
	if string(got) != "certificate" {
		t.Errorf("the copy is %q", got)
	}
	if signingCertificate(0) != nil {
		t.Error("no check has a certificate")
	}
}

// certificateWith is a certificate of a chain with this status, and with what the lists said of it.
func certificateWith(status uint32, lists *windows.CertRevocationInfo) *providerCertificate {
	return &providerCertificate{element: &windows.CertChainElement{TrustStatus: windows.CertTrustStatus{ErrorStatus: status}, RevocationInfo: lists}}
}

// rootWith is the end of a chain, with this status.
func rootWith(status uint32) *providerCertificate {
	root := certificateWith(status, nil)
	root.selfSigned = 1
	return root
}

// Windows trusts a program whose list did not answer, and one whose lists nobody asked. Only the status and the
// result of each certificate say it.
func TestOnlyAnAnswerAboutEachCertificateCountsAsOne(t *testing.T) {
	const unknown, offline = windows.CERT_TRUST_REVOCATION_STATUS_UNKNOWN, windows.CERT_TRUST_IS_OFFLINE_REVOCATION
	answer := &windows.CertRevocationInfo{}
	other := &windows.CertRevocationInfo{RevocationResult: uint32(windows.CRYPT_E_NO_REVOCATION_CHECK)}
	good, root := certificateWith(0, answer), rootWith(0)
	type chain = []*providerCertificate
	for name, test := range map[string]struct {
		chain  chain
		state  string
		noList bool
	}{
		"each list answered":             {chain{good, good, root}, Signed, false},
		"a root without a list":          {chain{good, rootWith(unknown)}, Signed, false},
		"no list for the first":          {chain{certificateWith(unknown, answer), good, root}, Signed, true},
		"no list for the next":           {chain{good, certificateWith(offline, answer), root}, Signed, true},
		"an old list":                    {chain{certificateWith(unknown|offline, other), root}, Signed, true},
		"nobody asked":                   {chain{certificateWith(0, nil), root}, Signed, true},
		"nobody asked for the next":      {chain{good, certificateWith(0, nil), root}, Signed, true},
		"another result":                 {chain{certificateWith(0, other), root}, Signed, true},
		"no status":                      {chain{{}, root}, Signed, true},
		"no chain":                       {nil, Signed, true},
		"a chain without its end":        {chain{good, good}, Signed, true},
		"a list has it, and Windows not": {chain{certificateWith(windows.CERT_TRUST_IS_REVOKED, answer), root}, Invalid, false},
		"a list has the authority":       {chain{good, certificateWith(windows.CERT_TRUST_IS_REVOKED, answer), root}, Invalid, false},
	} {
		if got := resultOf(nil, true, test.chain, nil); got.State != test.state || got.NoList != test.noList || (got.Cause == nil) != (test.state == Signed) {
			t.Errorf("%s: %+v", name, got)
		}
		if got := resultOf(nil, false, test.chain, nil); got.State != test.state || got.NoList {
			t.Errorf("%s, and no list was to be asked: %+v", name, got)
		}
	}
	// One list has the certificate, and another one did not answer: Windows then speaks of the silent one.
	silent := syscall.Errno(uint32(windows.CRYPT_E_REVOCATION_OFFLINE))
	if got := resultOf(silent, true, chain{certificateWith(windows.CERT_TRUST_IS_REVOKED, answer), certificateWith(offline, answer), root}, nil); got.State != Invalid || got.NoList || got.Cause == nil {
		t.Errorf("a revoked certificate and a silent list: %+v", got)
	}
}

// A certificate that expired refuses the program, except when Windows could not check the time stamp. Then the
// program can be a good one, and nobody knows it.
func TestAnExpiredCertificateIsRefusedWhenItsTimeStampWasChecked(t *testing.T) {
	good := certificateWith(0, nil)
	type chain = []*providerCertificate
	for name, test := range map[string]struct {
		stamp chain
		want  string
	}{
		"no time stamp":               {nil, Invalid},
		"one that is good":            {chain{good, good, rootWith(0)}, Invalid},
		"one that is bad":             {chain{certificateWith(windows.CERT_TRUST_IS_NOT_SIGNATURE_VALID, nil), rootWith(0)}, Invalid},
		"an authority not known":      {chain{good, rootWith(windows.CERT_TRUST_IS_UNTRUSTED_ROOT)}, NotChecked},
		"no way to an authority":      {chain{certificateWith(windows.CERT_TRUST_IS_PARTIAL_CHAIN, nil)}, NotChecked},
		"a chain without its end":     {chain{good, good}, NotChecked},
		"a certificate with no state": {chain{{}, rootWith(0)}, NotChecked},
	} {
		got := resultOf(syscall.Errno(uint32(windows.CERT_E_EXPIRED)), false, chain{good, rootWith(0)}, test.stamp)
		if got.State != test.want || !got.again || got.Cause == nil {
			t.Errorf("%s: %+v, want %s", name, got, test.want)
		}
	}
}

// Only an answer that says the signature is bad refuses a program as one with a bad signature.
func TestEachAnswerOfWindowsHasAResult(t *testing.T) {
	for answer, want := range map[windows.Handle]string{
		windows.TRUST_E_NOSIGNATURE: NotSigned, windows.TRUST_E_BAD_DIGEST: Invalid, windows.CERT_E_UNTRUSTEDROOT: NotChecked, windows.CERT_E_EXPIRED: Invalid,
		windows.TRUST_E_TIME_STAMP: NotChecked, windows.TRUST_E_COUNTER_SIGNER: Invalid,
		windows.CERT_E_REVOKED: Invalid, windows.TRUST_E_EXPLICIT_DISTRUST: Invalid, windows.CERT_E_CHAINING: NotChecked,
		windows.TRUST_E_SUBJECT_FORM_UNKNOWN: NotChecked, windows.TRUST_E_PROVIDER_UNKNOWN: NotChecked, windows.CRYPT_E_REVOKED: Invalid,
		windows.CERT_E_REVOCATION_FAILURE: "no list", windows.CRYPT_E_REVOCATION_OFFLINE: "no list", windows.CRYPT_E_NO_REVOCATION_CHECK: "no list",
	} {
		noList := want == "no list"
		if noList {
			want = NotChecked
		}
		if got := resultOf(syscall.Errno(uint32(answer)), false, nil, nil); got.State != want || got.Cause == nil || got.NoList != noList {
			t.Errorf("%x: %+v, want %s", uint32(answer), got, want)
		}
	}
	if got := resultOf(nil, false, nil, nil); got.State != Signed || got.Name != "" || got.NoList {
		t.Errorf("no error: %+v", got)
	}
}
