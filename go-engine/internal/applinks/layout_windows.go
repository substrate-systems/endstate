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
const (
	dataFits = unsafe.Sizeof(windows.WinTrustData{}) == 88 &&
		unsafe.Offsetof(windows.WinTrustData{}.Size) == 0 && unsafe.Offsetof(windows.WinTrustData{}.PolicyCallbackData) == 8 && unsafe.Offsetof(windows.WinTrustData{}.SIPClientData) == 16 &&
		unsafe.Offsetof(windows.WinTrustData{}.UIChoice) == 24 && unsafe.Offsetof(windows.WinTrustData{}.RevocationChecks) == 28 && unsafe.Offsetof(windows.WinTrustData{}.UnionChoice) == 32 &&
		unsafe.Offsetof(windows.WinTrustData{}.FileOrCatalogOrBlobOrSgnrOrCert) == 40 && unsafe.Offsetof(windows.WinTrustData{}.StateAction) == 48 &&
		unsafe.Offsetof(windows.WinTrustData{}.StateData) == 56 && unsafe.Offsetof(windows.WinTrustData{}.URLReference) == 64 && unsafe.Offsetof(windows.WinTrustData{}.ProvFlags) == 72 &&
		unsafe.Offsetof(windows.WinTrustData{}.UIContext) == 76 && unsafe.Offsetof(windows.WinTrustData{}.SignatureSettings) == 80
	aboutFits = unsafe.Sizeof(windows.WinTrustFileInfo{}) == 32 &&
		unsafe.Offsetof(windows.WinTrustFileInfo{}.Size) == 0 && unsafe.Offsetof(windows.WinTrustFileInfo{}.FilePath) == 8 && unsafe.Offsetof(windows.WinTrustFileInfo{}.File) == 16 &&
		unsafe.Offsetof(windows.WinTrustFileInfo{}.KnownSubject) == 24
	whichFits = unsafe.Sizeof(windows.WinTrustSignatureSettings{}) == 32 &&
		unsafe.Offsetof(windows.WinTrustSignatureSettings{}.Size) == 0 && unsafe.Offsetof(windows.WinTrustSignatureSettings{}.Index) == 4 && unsafe.Offsetof(windows.WinTrustSignatureSettings{}.Flags) == 8 &&
		unsafe.Offsetof(windows.WinTrustSignatureSettings{}.SecondarySigs) == 12 && unsafe.Offsetof(windows.WinTrustSignatureSettings{}.VerifiedSigIndex) == 16 && unsafe.Offsetof(windows.WinTrustSignatureSettings{}.CryptoPolicy) == 24
	certFits = unsafe.Sizeof(windows.CertContext{}) == 40 &&
		unsafe.Offsetof(windows.CertContext{}.EncodingType) == 0 && unsafe.Offsetof(windows.CertContext{}.EncodedCert) == 8 && unsafe.Offsetof(windows.CertContext{}.Length) == 16 &&
		unsafe.Offsetof(windows.CertContext{}.CertInfo) == 24 && unsafe.Offsetof(windows.CertContext{}.Store) == 32
	// CRYPT_PROVIDER_CERT
	foundFits = unsafe.Sizeof(providerCertificate{}) == 88 && unsafe.Offsetof(providerCertificate{}.size) == 0 && unsafe.Offsetof(providerCertificate{}.certificate) == 8 &&
		unsafe.Offsetof(providerCertificate{}.selfSigned) == 24 && unsafe.Offsetof(providerCertificate{}.element) == 80
	stateFits = unsafe.Sizeof(windows.CertChainElement{}) == 56 && unsafe.Offsetof(windows.CertChainElement{}.CertContext) == 8 && unsafe.Offsetof(windows.CertChainElement{}.TrustStatus) == 16 &&
		unsafe.Offsetof(windows.CertChainElement{}.TrustStatus.ErrorStatus) == 0 && unsafe.Offsetof(windows.CertChainElement{}.RevocationInfo) == 24
	listsFit = unsafe.Sizeof(windows.CertRevocationInfo{}) == 40 && unsafe.Offsetof(windows.CertRevocationInfo{}.RevocationResult) == 4
)

var _ = map[bool]struct{}{false: {}, dataFits && aboutFits && whichFits && certFits && foundFits && stateFits && listsFit: {}}
