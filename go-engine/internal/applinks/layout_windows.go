// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build amd64 || arm64

package applinks

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows reads and writes these structures at fixed places, which are the same on both processors. When a
// size or a place is another one, the map at the end has the key false twice, and nothing compiles.
func _() {
	var (
		data  windows.WinTrustData
		about windows.WinTrustFileInfo
		which windows.WinTrustSignatureSettings
		cert  windows.CertContext
		found providerCertificate // CRYPT_PROVIDER_CERT
		state windows.CertChainElement
		lists windows.CertRevocationInfo
	)
	const (
		dataFits = unsafe.Sizeof(data) == 88 &&
			unsafe.Offsetof(data.Size) == 0 && unsafe.Offsetof(data.PolicyCallbackData) == 8 && unsafe.Offsetof(data.SIPClientData) == 16 &&
			unsafe.Offsetof(data.UIChoice) == 24 && unsafe.Offsetof(data.RevocationChecks) == 28 && unsafe.Offsetof(data.UnionChoice) == 32 &&
			unsafe.Offsetof(data.FileOrCatalogOrBlobOrSgnrOrCert) == 40 && unsafe.Offsetof(data.StateAction) == 48 &&
			unsafe.Offsetof(data.StateData) == 56 && unsafe.Offsetof(data.URLReference) == 64 && unsafe.Offsetof(data.ProvFlags) == 72 &&
			unsafe.Offsetof(data.UIContext) == 76 && unsafe.Offsetof(data.SignatureSettings) == 80
		aboutFits = unsafe.Sizeof(about) == 32 &&
			unsafe.Offsetof(about.Size) == 0 && unsafe.Offsetof(about.FilePath) == 8 && unsafe.Offsetof(about.File) == 16 &&
			unsafe.Offsetof(about.KnownSubject) == 24
		whichFits = unsafe.Sizeof(which) == 32 &&
			unsafe.Offsetof(which.Size) == 0 && unsafe.Offsetof(which.Index) == 4 && unsafe.Offsetof(which.Flags) == 8 &&
			unsafe.Offsetof(which.SecondarySigs) == 12 && unsafe.Offsetof(which.VerifiedSigIndex) == 16 && unsafe.Offsetof(which.CryptoPolicy) == 24
		certFits = unsafe.Sizeof(cert) == 40 &&
			unsafe.Offsetof(cert.EncodingType) == 0 && unsafe.Offsetof(cert.EncodedCert) == 8 && unsafe.Offsetof(cert.Length) == 16 &&
			unsafe.Offsetof(cert.CertInfo) == 24 && unsafe.Offsetof(cert.Store) == 32
		foundFits = unsafe.Sizeof(found) == 88 && unsafe.Offsetof(found.size) == 0 && unsafe.Offsetof(found.certificate) == 8 &&
			unsafe.Offsetof(found.selfSigned) == 24 && unsafe.Offsetof(found.element) == 80
		stateFits = unsafe.Sizeof(state) == 56 && unsafe.Offsetof(state.CertContext) == 8 && unsafe.Offsetof(state.TrustStatus) == 16 &&
			unsafe.Offsetof(state.TrustStatus.ErrorStatus) == 0 && unsafe.Offsetof(state.RevocationInfo) == 24
		listsFit = unsafe.Sizeof(lists) == 40 && unsafe.Offsetof(lists.RevocationResult) == 4
	)
	_ = map[bool]struct{}{false: {}, dataFits && aboutFits && whichFits && certFits && foundFits && stateFits && listsFit: {}}
}
