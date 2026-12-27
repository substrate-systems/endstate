// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windowsproof

package applinks

import (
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

// Only a Windows that asks the addresses of a certificate itself can say which ones it asks, and when. A
// program that Windows does not trust, or of another publisher than the one of the setup, names them too. For
// such a program Windows asks none, also not when it looks for the authority, and it still knows the publisher.
func TestTheListsOfRevokedCertificates(t *testing.T) {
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
	askedNow := func() []string {
		lock.Lock()
		defer lock.Unlock()
		return slices.Clone(asked)
	}
	files := http.FileServer(http.Dir(filepath.Join(folder, "served")))
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lock.Lock()
		asked = append(asked, r.URL.Path)
		lock.Unlock()
		files.ServeHTTP(w, r)
	})}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })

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
		path := filepath.Join(folder, test.program+".exe")
		if _, err := os.Stat(path); err != nil && test.program == "authority-not-known" {
			t.Logf("%s: signtool did not sign it, so this run says nothing of it", test.program)
			continue
		}
		lock.Lock()
		asked, looks, loads = nil, 0, 0
		lock.Unlock()
		got, all := signatureAt(t, path, test.signer), askedNow()
		t.Logf("%s, and the setup says %q: %+v, asked %q, looked for %d authorities", test.program, test.signer, got, all, loads)
		if (loads > 0) != (test.want == notTrusted) {
			t.Errorf("%s: Windows looked for %d authorities", test.program, loads)
		}
		fits := got.State == test.want.State && got.Name == test.want.Name && got.NoList == test.want.NoList
		if !fits || test.asks == "" && len(all) != 0 || test.asks != "" && !slices.Contains(all, test.asks) {
			t.Errorf("%s: %+v, asked %q, want %+v and %q", test.program, got, all, test.want, test.asks)
		}
	}

	// The same programs, and now Windows may ask: when it looks for the authority, and then for the lists. Without
	// an address in these lines the ones above prove nothing.
	buildChain = func(engine windows.Handle, leaf *windows.CertContext, at *windows.Filetime, store windows.Handle, wanted *windows.CertChainPara, _ uint32, reserved uintptr, found **windows.CertChainContext) error {
		return build(engine, leaf, at, store, wanted, 0, reserved, found)
	}
	authority := false
	for program, asks := range map[string]string{"another-publisher": "", "not-trusted": "/stranger.cer", "authority-not-known": "/between.cer"} {
		file, err := holdToRead(filepath.Join(folder, program+".exe"))
		if err != nil && program == "authority-not-known" {
			continue
		} else if err != nil {
			t.Fatal(err)
		}
		path, err := windows.UTF16PtrFromString(file.Name())
		if err != nil {
			t.Fatal(err)
		}
		lock.Lock()
		asked, looks = nil, 1
		lock.Unlock()
		checkSignature(file, path, 0, loading)
		all := askedNow()
		authority = authority || asks != "" && slices.Contains(all, asks)
		got, _ := checkSignature(file, path, 0, listed)
		file.Close()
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

// Only a Windows without the authorities of a good program can say whether the engine lets it load them. The
// script copies signed programs into the folder and takes their authorities away. Windows has some of them in
// itself too, and such a program shows nothing.
func TestAnAuthorityThatThisWindowsHasNotLoaded(t *testing.T) {
	programs, err := filepath.Glob(filepath.Join(os.Getenv("ENDSTATE_PROGRAMS_WITHOUT_AUTHORITY"), "*.exe"))
	if err != nil || os.Getenv("ENDSTATE_PROGRAMS_WITHOUT_AUTHORITY") == "" {
		t.Fatalf("scripts/smoke/links-on-windows.ps1 has to start this test: %v", err)
	}
	// All first looks come before the engine loads one: two programs can have the same authority.
	first := make([]Signature, len(programs))
	for at, program := range programs {
		file, err := holdToRead(program)
		if err != nil {
			t.Fatal(err)
		}
		path, err := windows.UTF16PtrFromString(program)
		if err != nil {
			t.Fatal(err)
		}
		first[at], _ = checkSignature(file, path, 0, known)
		file.Close()
	}
	needed, shown := 0, 0
	for at, program := range programs {
		got := signatureAt(t, program, "")
		t.Logf("%s: at first %+v, and with the step of the engine %+v", filepath.Base(program), first[at], got)
		if !first[at].again {
			continue // Windows has its authorities in itself
		}
		needed++
		switch {
		case got.State == Signed:
			shown++
		case got.again || got.State == Invalid:
			t.Errorf("%s: a good program is refused. The step loaded nothing, or the file does not bring each certificate up to the public authority", filepath.Base(program))
		}
	}
	if shown == 0 {
		t.Errorf("of %d programs, %d needed an authority that this Windows does not know, and Windows loaded none", len(programs), needed)
	}
}
