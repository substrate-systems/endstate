// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windowsproof

package applinks

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"golang.org/x/sys/windows"
)

const publisher = "Example Works" // of the programs of the script

// Only a Windows that trusts certificates of the test can say what it finds in a program with two
// signatures. scripts/smoke/links-on-windows.ps1 makes the certificates and signs the programs.
func TestProgramsWithSeveralSignatures(t *testing.T) {
	folder := os.Getenv("ENDSTATE_SIGNED_PROGRAMS")
	if folder == "" {
		t.Fatal("scripts/smoke/links-on-windows.ps1 has to start this test")
	}
	for program, want := range map[string]struct{ state, name, reason string }{
		"one-signature":       {Signed, publisher, ""},
		"one-publisher-twice": {Signed, publisher, ""},
		"two-publishers":      {NotChecked, "", ReasonNotChecked},
		"second-not-trusted":  {NotChecked, "", ReasonNotChecked},
		"first-not-trusted":   {NotChecked, "", ReasonNotChecked},
		"only-organisation":   {Signed, "", ReasonNotChecked},
		"two-names":           {Signed, "", ReasonNotChecked},
	} {
		got := signatureAt(t, filepath.Join(folder, program+".exe"), publisher)
		text, err := got.fits("Tool.exe", publisher)
		t.Logf("%s: %+v, %s%v", program, got, text, err)
		if got.State != want.state || got.Name != want.name || reasonOf(err) != want.reason {
			t.Errorf("%s: %+v, %v, want %+v", program, got, err, want)
		}
	}
}

// certificateServer serves the lists and the authorities that the certificates of the script name. now gives the
// addresses that Windows asked since the last forget.
func certificateServer(t *testing.T) (folder string, now func() []string, forget func()) {
	folder, address := os.Getenv("ENDSTATE_SIGNED_PROGRAMS"), os.Getenv("ENDSTATE_CERTIFICATE_SERVER")
	if folder == "" || address == "" {
		t.Fatal("scripts/smoke/links-on-windows.ps1 has to start this test")
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	var lock sync.Mutex
	var asked []string
	files := http.FileServer(http.Dir(filepath.Join(folder, "served")))
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lock.Lock()
		asked = append(asked, r.URL.Path)
		lock.Unlock()
		files.ServeHTTP(w, r)
	})}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })
	now = func() []string {
		lock.Lock()
		defer lock.Unlock()
		return slices.Clone(asked)
	}
	return folder, now, func() {
		lock.Lock()
		defer lock.Unlock()
		asked = nil
	}
}

// Only a Windows that asks the addresses of a certificate itself can say which ones it asks, and when. A
// program that Windows does not trust, or of another publisher than the one of the setup, names them too. For
// such a program Windows asks none, also not when it looks for the authority, and it still knows the publisher.
func TestTheListsOfRevokedCertificates(t *testing.T) {
	folder, askedNow, forget := certificateServer(t)
	check, looks := verifyTrust, 0
	t.Cleanup(func() { verifyTrust = check })
	verifyTrust = func(hwnd windows.HWND, action *windows.GUID, data *windows.WinTrustData) error {
		before, onlyKnown := len(askedNow()), data.ProvFlags&windows.WTD_CACHE_ONLY_URL_RETRIEVAL != 0
		answer := check(hwnd, action, data)
		if data.StateAction == windows.WTD_STATEACTION_VERIFY {
			if looks++; looks == 1 && !onlyKnown {
				t.Error("the first look may ask an address")
			}
			if now := askedNow()[before:]; onlyKnown && len(now) != 0 {
				t.Errorf("a look at what Windows knows asked %q", now)
			}
			for at, one := range chainOf(data.StateData, ofTheProgram) {
				if one.element == nil {
					continue
				}
				lists := "is empty"
				if info := one.element.RevocationInfo; info != nil {
					lists = fmt.Sprintf("has the result %x, an age %v, a list %v", info.RevocationResult, info.HasFreshnessTime != 0, info.CrlInfo != nil)
				}
				t.Logf("  look %d, only what Windows knows %v, answer %v: certificate %d, self-signed %v, has the status %x, and its RevocationInfo %s",
					looks, onlyKnown, answer, at, one.selfSigned != 0, one.element.TrustStatus.ErrorStatus, lists)
			}
		}
		return answer
	}
	build, loads := buildChain, 0
	t.Cleanup(func() { buildChain = build })
	buildChain = func(engine windows.Handle, leaf *windows.CertContext, at *windows.Filetime, store windows.Handle, wanted *windows.CertChainPara, flags uint32, reserved uintptr, found **windows.CertChainContext) error {
		loads++
		return build(engine, leaf, at, store, wanted, flags, reserved, found)
	}
	notTrusted := Signature{State: NotChecked}
	for _, test := range []struct {
		program, signer string
		want            Signature
		asks            string // empty means no address at all
	}{
		{"list-empty", publisher, Signature{State: Signed, Name: publisher}, "/empty.crl"},
		{"list-has-it", publisher, Signature{State: Invalid}, "/revoked.crl"},
		{"list-silent", publisher, Signature{State: Signed, Name: publisher, NoList: true}, "/nothing.crl"},
		{"another-publisher", "Somebody Else", Signature{State: Signed, Name: publisher}, ""},
		{"another-publisher", "", Signature{State: Signed, Name: publisher}, ""},
		{"not-trusted", publisher, notTrusted, ""},
		{"authority-not-known", publisher, notTrusted, ""},
	} {
		forget()
		looks, loads = 0, 0
		got, all := signatureAt(t, filepath.Join(folder, test.program+".exe"), test.signer), askedNow()
		t.Logf("%s, and the setup says %q: %+v, asked %q, looked for %d authorities", test.program, test.signer, got, all, loads)
		if (loads > 0) != (test.want == notTrusted) {
			t.Errorf("%s: Windows looked for %d authorities", test.program, loads)
		}
		fits := got.State == test.want.State && got.Name == test.want.Name && got.NoList == test.want.NoList
		if !fits || test.asks == "" && len(all) != 0 || test.asks != "" && !slices.Contains(all, test.asks) {
			t.Errorf("%s is NOT as expected.\n\tgot  %+v, asked %q\n\twant %+v, asked %q", test.program, got, all, test.want, test.asks)
		}
	}

	// The same programs, and now Windows may ask: when it looks for the authority, and then for the lists. Without
	// an address in these lines the ones above prove nothing.
	buildChain = func(engine windows.Handle, leaf *windows.CertContext, at *windows.Filetime, store windows.Handle, wanted *windows.CertChainPara, _ uint32, reserved uintptr, found **windows.CertChainContext) error {
		return build(engine, leaf, at, store, wanted, 0, reserved, found)
	}
	authority := false
	for program, asks := range map[string]string{"another-publisher": "", "not-trusted": "/stranger.cer", "authority-not-known": "/between.cer"} {
		forget()
		looks = 1
		oneLook(t, filepath.Join(folder, program+".exe"), loading)
		all := askedNow()
		authority = authority || asks != "" && slices.Contains(all, asks)
		got := oneLook(t, filepath.Join(folder, program+".exe"), listed)
		later := askedNow()[len(all):]
		t.Logf("%s when Windows may ask: %q for the authority, then %q for the lists, %+v", program, all, later, got)
		if program == "another-publisher" && !slices.Contains(later, "/later.crl") {
			t.Errorf("%s: a look that may ask asked %q", program, later)
		}
	}
	if !authority {
		t.Error("no program shows an address that the step for the authorities spares")
	}
}

// oneLook is what a single look says of the first signature of the program at path.
func oneLook(t *testing.T, path string, how look) Signature {
	t.Helper()
	file, err := holdToRead(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := checkSignature(file, name, 0, how)
	return got
}

// Only a Windows that misses an authority can say whether the engine accepts a good program after its step for
// the authorities. The list of Microsoft has no authority of this test. So the address in the certificate takes
// its place: the step may ask it here, and all else is as the engine does it. That Windows gets a real public
// authority from Microsoft in this step is not shown, see docs/testing/links-on-windows.md.
func TestAnAuthorityThatComesWithTheStepOfTheEngine(t *testing.T) {
	folder, askedNow, forget := certificateServer(t)
	path := filepath.Join(folder, "authority-in-the-step.exe")
	first := oneLook(t, path, known)
	t.Logf("at first %+v, asked %q", first, askedNow())
	if !first.again || first.State != NotChecked {
		t.Skip("not proven: this Windows knows the authority before the step, so the step has nothing to do")
	}
	build, loads := buildChain, 0
	t.Cleanup(func() { buildChain = build })
	buildChain = func(engine windows.Handle, leaf *windows.CertContext, at *windows.Filetime, store windows.Handle, wanted *windows.CertChainPara, _ uint32, reserved uintptr, found **windows.CertChainContext) error {
		loads++
		err := build(engine, leaf, at, store, wanted, 0, reserved, found)
		t.Logf("the step: %v, asked %q", err, askedNow())
		return err
	}
	forget()
	got, all := signatureAt(t, path, publisher), askedNow()
	if got.State != Signed || got.Name != publisher || got.NoList || loads != 1 || len(all) == 0 || all[0] != "/step.cer" || !slices.Contains(all, "/step.crl") {
		t.Errorf("NOT as expected.\n\tgot  %+v, asked %q, looked for %d authorities\n\twant signed by %q, asked \"/step.cer\" first and later \"/step.crl\", looked for 1", got, all, loads, publisher)
	}
	t.Logf("with the step %+v, asked %q, looked for %d authorities", got, all, loads)
}
