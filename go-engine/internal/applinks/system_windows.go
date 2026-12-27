// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"golang.org/x/sys/windows"
)

func thisSystem() system {
	return system{free: bundle.FreeSpace, mark: writeMark, marked: readMark, signature: verifyProgram, shortcut: writeShortcut}
}

// StartMenu gives the folder with the entries of the person in the start menu, and the one with the entries
// for everybody. One that Windows does not name is empty.
func StartMenu() (own, common string) {
	own, _ = windows.KnownFolderPath(windows.FOLDERID_Programs, windows.KF_FLAG_DEFAULT)
	common, _ = windows.KnownFolderPath(windows.FOLDERID_CommonPrograms, windows.KF_FLAG_DEFAULT)
	return own, common
}

// zone is the stream of a file in which Windows keeps where it came from.
const zone = ":Zone.Identifier"

func writeMark(path, address string) error {
	file, err := os.OpenFile(path+zone, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = file.WriteString("[ZoneTransfer]\r\nZoneId=3\r\nHostUrl=" + address + "\r\n")
	if err == nil {
		err = checkpoint.Flush(file.Sync)
	}
	return errors.Join(err, file.Close())
}

func readMark(path string) error {
	data, err := safepath.ReadAtMost(path+zone, 64<<10)
	if err == nil && !slices.Contains(strings.Fields(string(data)), "ZoneId=3") {
		err = errors.New("it names another zone")
	}
	return err
}

// verifyProgram asks Windows about the signatures in an open program. The handle lets nobody write the
// file, so the answer is about the content that the engine compared.
func verifyProgram(file *os.File, signer string) Signature {
	path, err := windows.UTF16PtrFromString(file.Name())
	if err != nil {
		return Signature{State: NotChecked, Cause: err}
	}
	return checked(signer, func(number uint32, how look) (Signature, uint32) { return checkSignature(file, path, number, how) })
}

// verifyTrust is the function of Windows that checks a signature, and that ends the check.
var verifyTrust = windows.WinVerifyTrustEx

// checkSignature is one check of the signature with this number. Without the lists Windows may use only what it
// knows already, also for the certificates of the authorities. What Windows keeps of the check is there until
// it ends, so the publisher is read and the authorities are loaded before that.
func checkSignature(file *os.File, path *uint16, number uint32, how look) (result Signature, further uint32) {
	revocation, limits := uint32(windows.WTD_REVOKE_NONE), uint32(windows.WTD_REVOCATION_CHECK_NONE|windows.WTD_CACHE_ONLY_URL_RETRIEVAL)
	if how == listed {
		revocation, limits = windows.WTD_REVOKE_WHOLECHAIN, 0
	}
	about := &windows.WinTrustFileInfo{FilePath: path, File: windows.Handle(file.Fd())}
	about.Size = uint32(unsafe.Sizeof(*about))
	const onlyThisOne, countTheOthers = 1, 2 // WSS_VERIFY_SPECIFIC, WSS_GET_SECONDARY_SIG_COUNT
	which := &windows.WinTrustSignatureSettings{Index: number, Flags: onlyThisOne | countTheOthers}
	which.Size = uint32(unsafe.Sizeof(*which))
	data := &windows.WinTrustData{
		UIChoice:                        windows.WTD_UI_NONE,
		RevocationChecks:                revocation,
		UnionChoice:                     windows.WTD_CHOICE_FILE,
		StateAction:                     windows.WTD_STATEACTION_VERIFY,
		ProvFlags:                       limits,
		FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(about),
		SignatureSettings:               which,
	}
	data.Size = uint32(unsafe.Sizeof(*data))
	// Windows keeps the addresses of these until the check ends.
	var held runtime.Pinner
	for _, one := range []any{path, about, which, data} {
		held.Pin(one)
	}
	defer func() {
		data.StateAction = windows.WTD_STATEACTION_CLOSE
		_ = verifyTrust(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, data)
		held.Unpin()
		runtime.KeepAlive(file)
	}()
	answer := verifyTrust(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, data)
	result = resultOf(answer, how == listed, chainOf(data.StateData, ofTheProgram), chainOf(data.StateData, ofTheTimeStamp))
	if result.State == Signed {
		result.Name = publisherOf(signingCertificate(data.StateData))
	}
	if how == loading && result.again {
		loadAuthorities(data.StateData)
	}
	return result, which.SecondarySigs
}

// toCertificate are the functions that lead from a check to the certificate that signed. A Windows without
// one of them can still say that a signature is valid, but not whose it is.
var toCertificate = func(names ...string) (functions []*windows.LazyProc) {
	library := windows.NewLazySystemDLL("wintrust.dll")
	for _, name := range names {
		functions = append(functions, library.NewProc(name))
	}
	return functions
}("WTHelperProvDataFromStateData", "WTHelperGetProvSignerFromChain", "WTHelperGetProvCertFromChain")

// providerCertificate is CRYPT_PROVIDER_CERT. The fields without a name are not used.
type providerCertificate struct {
	size        uint32
	certificate *windows.CertContext
	_, _        int32 // fCommercial, fTrustedRoot
	selfSigned  int32
	_           int32     // fTestCert
	_, _, _     uint32    // dwRevokedReason, dwConfidence, dwError
	_           uintptr   // pTrustListContext
	_           int32     // fTrustListSignerCert
	_           uintptr   // pCtlContext
	_           [2]uint32 // dwCtlError, fIsCyclic
	element     *windows.CertChainElement
}

// signingCertificate copies the certificate that signed out of a check that has not ended, or gives nothing.
func signingCertificate(check windows.Handle) []byte {
	if chain := chainOf(check, ofTheProgram); len(chain) > 0 {
		return copyOf(chain[0])
	}
	return nil
}

const (
	ofTheProgram   = 0
	ofTheTimeStamp = 1
)

// chainOf gives the certificate of one signer in a check that has not ended, and after it the ones of its
// authorities that Windows found. They belong to the check, so nobody uses them after its end.
func chainOf(check windows.Handle, signer uintptr) (chain []*providerCertificate) {
	for _, function := range toCertificate {
		if function.Find() != nil {
			return nil
		}
	}
	if check == 0 {
		return nil
	}
	about, _, _ := toCertificate[0].Call(uintptr(check))
	if about == 0 {
		return nil
	}
	who, _, _ := toCertificate[1].Call(about, 0, signer, 0)
	if second, _, _ := toCertificate[1].Call(about, 1, ofTheProgram, 0); who == 0 || second != 0 {
		return nil
	}
	const most = 32 // Windows itself gives fewer
	for at := uintptr(0); at < most; at++ {
		found, _, _ := toCertificate[2].Call(who, at)
		one := *(**providerCertificate)(unsafe.Pointer(&found))
		if !one.usual() {
			break
		}
		chain = append(chain, one)
	}
	return chain
}

// noAnswer is the status of a certificate about which no list of revoked certificates said anything.
const noAnswer = windows.CERT_TRUST_REVOCATION_STATUS_UNKNOWN | windows.CERT_TRUST_IS_OFFLINE_REVOCATION

// has says whether Windows gave one of these faults to a certificate of the chain.
func has(chain []*providerCertificate, faults uint32) bool {
	return slices.ContainsFunc(chain, func(one *providerCertificate) bool {
		return one.element != nil && one.element.TrustStatus.ErrorStatus&faults != 0
	})
}

// whole says whether the chain leads up to a certificate without an authority above it, and Windows gave a
// status to each one.
func whole(chain []*providerCertificate) bool {
	return len(chain) > 0 && chain[len(chain)-1].selfSigned != 0 &&
		!slices.ContainsFunc(chain, func(one *providerCertificate) bool { return one.element == nil })
}

// listsAnswered says whether Windows has an answer about each certificate below the root. A root has no list,
// because the store of Windows decides about it. The usual policy of Windows trusts a program whose list did
// not answer. Its answer is then the same as for a good one, and a look that asks no list gives no fault
// either. So only the result of each certificate counts, and one without a result has no answer.
func listsAnswered(chain []*providerCertificate) bool {
	return whole(chain) && !slices.ContainsFunc(chain, func(one *providerCertificate) bool {
		info := one.element.RevocationInfo
		return one.selfSigned == 0 && (one.element.TrustStatus.ErrorStatus&noAnswer != 0 || info == nil || info.RevocationResult != 0)
	})
}

// usual says whether Windows gave a certificate of the size and the kind that the engine knows.
func (p *providerCertificate) usual() bool {
	return p != nil && uintptr(p.size) >= unsafe.Sizeof(*p) && p.certificate != nil && p.certificate.EncodedCert != nil && p.certificate.Length <= 64<<10
}

// copyOf copies a certificate of Windows, except of one that is not a usual one.
func copyOf(from *providerCertificate) []byte {
	if !from.usual() {
		return nil
	}
	return bytes.Clone(unsafe.Slice(from.certificate.EncodedCert, from.certificate.Length))
}

// buildChain is the function of Windows that looks for the authorities of a certificate.
var buildChain = windows.CertGetCertificateChain

// loadAuthorities lets Windows load the public authorities of a check that has not ended: the one behind the
// certificate that signed, and the one behind its time stamp. Windows gets them from Microsoft, and only when
// a program needs them. A stranger wrote the addresses in the certificates, so the flag keeps Windows from
// asking them, and the certificates that it found before take their place. No list of revoked certificates is
// asked, because no flag asks for one. The next look says what came of it.
func loadAuthorities(check windows.Handle) {
	store, err := windows.CertOpenStore(windows.CERT_STORE_PROV_MEMORY, 0, 0, 0, 0)
	if err != nil {
		return
	}
	defer windows.CertCloseStore(store, 0)
	for _, signer := range []uintptr{ofTheProgram, ofTheTimeStamp} {
		chain := chainOf(check, signer)
		if len(chain) == 0 {
			continue
		}
		for _, one := range chain {
			_ = windows.CertAddCertificateContextToStore(store, one.certificate, windows.CERT_STORE_ADD_ALWAYS, nil)
		}
		const askNoAddress = 0x2000 // CERT_CHAIN_DISABLE_AIA
		wanted := &windows.CertChainPara{}
		wanted.Size = uint32(unsafe.Sizeof(*wanted))
		var found *windows.CertChainContext
		if buildChain(0, chain[0].certificate, nil, store, wanted, askNoAddress, 0, &found) == nil {
			windows.CertFreeCertificateChain(found)
		}
	}
}

// resultOf is what an answer of Windows says of a program, with the chains of its certificate and of its time
// stamp. lists says that Windows was to ask the lists of revoked certificates.
func resultOf(answer error, lists bool, program, stamp []*providerCertificate) Signature {
	if answer == nil && has(program, windows.CERT_TRUST_IS_REVOKED) {
		answer = syscall.Errno(uint32(windows.CERT_E_REVOKED))
	}
	code, ok := answer.(syscall.Errno)
	switch {
	case answer == nil:
		return Signature{State: Signed, NoList: lists && !listsAnswered(program)}
	case !ok:
		return Signature{State: NotChecked, Cause: answer}
	case windows.Handle(uint32(code)) == windows.TRUST_E_NOSIGNATURE:
		return Signature{State: NotSigned, Cause: answer}
	}
	switch windows.Handle(uint32(code)) {
	case windows.CERT_E_REVOCATION_FAILURE, windows.CRYPT_E_REVOCATION_OFFLINE, windows.CRYPT_E_NO_REVOCATION_CHECK:
		return Signature{State: NotChecked, Cause: answer, NoList: true}
	case windows.CERT_E_UNTRUSTEDROOT, windows.CERT_E_CHAINING:
		return Signature{State: NotChecked, Cause: fmt.Errorf("%w: %w", errNoAuthority, answer), again: true}
	case windows.TRUST_E_TIME_STAMP:
		return Signature{State: NotChecked, Cause: fmt.Errorf("this Windows does not know the authority behind its time stamp, or the time stamp is damaged: %w", answer), again: true}
	case windows.CERT_E_EXPIRED: // without a time stamp that Windows can check, the time of today counts
		const notChecked = windows.CERT_TRUST_IS_UNTRUSTED_ROOT | windows.CERT_TRUST_IS_PARTIAL_CHAIN | noAnswer
		if len(stamp) > 0 && (!whole(stamp) || has(stamp, notChecked)) {
			return Signature{State: NotChecked, Cause: fmt.Errorf("its certificate has expired, and this Windows could not check the time stamp that says when it was signed: %w", answer), again: true}
		}
		return Signature{State: Invalid, Cause: answer, again: true}
	}
	for _, bad := range []windows.Handle{
		windows.TRUST_E_BAD_DIGEST, windows.TRUST_E_MALFORMED_SIGNATURE, windows.TRUST_E_NO_SIGNER_CERT, windows.TRUST_E_COUNTER_SIGNER,
		windows.TRUST_E_CERT_SIGNATURE, windows.TRUST_E_BASIC_CONSTRAINTS, windows.TRUST_E_SUBJECT_NOT_TRUSTED,
		windows.TRUST_E_EXPLICIT_DISTRUST, windows.TRUST_E_FAIL,
		windows.CERT_E_VALIDITYPERIODNESTING, windows.CERT_E_ROLE, windows.CERT_E_PATHLENCONST, windows.CERT_E_CRITICAL,
		windows.CERT_E_PURPOSE, windows.CERT_E_ISSUERCHAINING, windows.CERT_E_MALFORMED, windows.CERT_E_REVOKED, windows.CRYPT_E_REVOKED,
		windows.CERT_E_UNTRUSTEDTESTROOT, windows.CERT_E_WRONG_USAGE, windows.CERT_E_UNTRUSTEDCA, windows.CERT_E_INVALID_POLICY, windows.CERT_E_INVALID_NAME,
	} {
		if windows.Handle(uint32(code)) == bad {
			return Signature{State: Invalid, Cause: answer}
		}
	}
	return Signature{State: NotChecked, Cause: answer}
}

var coCreateInstance = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")

var (
	shellLinkClass = windows.GUID{Data1: 0x00021401, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	shellLinkW     = windows.GUID{Data1: 0x000214f9, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	persistFile    = windows.GUID{Data1: 0x0000010b, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
)

// The places of the methods in the tables of the two interfaces, which never change.
const (
	queryInterface      = 0
	release             = 2
	setWorkingDirectory = 9
	setPath             = 20
	save                = 6
)

// comObject is an object of Windows: its first word leads to the table of its methods.
type comObject struct{ methods *[32]uintptr }

//go:uintptrescapes
func (o *comObject) call(method int, args ...uintptr) error {
	result, _, _ := syscall.SyscallN(o.methods[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(result) < 0 {
		return syscall.Errno(uint32(result))
	}
	return nil
}

// newShellLink gives an empty shortcut, and what gives it back. The caller stays on its thread until then.
func newShellLink() (link *comObject, done func(), err error) {
	runtime.LockOSThread()
	// S_FALSE says that this thread is ready already. Both answers need the call at the end.
	started := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	done = func() {
		if started == nil || started == syscall.Errno(1) {
			windows.CoUninitialize()
		}
		runtime.UnlockOSThread()
	}
	const inProcess = 1
	result, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&shellLinkClass)), 0, inProcess,
		uintptr(unsafe.Pointer(&shellLinkW)), uintptr(unsafe.Pointer(&link)))
	if int32(result) < 0 || link == nil {
		done()
		return nil, nil, syscall.Errno(uint32(result))
	}
	end := done
	return link, func() { _ = link.call(release); end() }, nil
}

// writeShortcut lets Windows itself write the file of an entry that starts program in its folder.
func writeShortcut(path, program string) error {
	link, done, err := newShellLink()
	if err != nil {
		return err
	}
	defer done()
	folder := program[:strings.LastIndexByte(program, '\\')]
	var texts [3]*uint16
	for i, text := range []string{program, folder, path} {
		if texts[i], err = windows.UTF16PtrFromString(text); err != nil {
			return err
		}
	}
	if err := link.call(setPath, uintptr(unsafe.Pointer(texts[0]))); err != nil {
		return err
	}
	if err := link.call(setWorkingDirectory, uintptr(unsafe.Pointer(texts[1]))); err != nil {
		return err
	}
	var file *comObject
	if err := link.call(queryInterface, uintptr(unsafe.Pointer(&persistFile)), uintptr(unsafe.Pointer(&file))); err != nil {
		return err
	}
	defer file.call(release)
	const remember = 1
	return file.call(save, uintptr(unsafe.Pointer(texts[2])), remember)
}
