// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// askNoAddress is CERT_CHAIN_DISABLE_AIA. A certificate names the address of its authority, and a stranger
// can have written it. With this flag Windows does not ask it.
const askNoAddress = 0x2000

// serverCheck gives the check of a download server. Go lets Windows build the chain too, but without the
// flag, so Windows would ask an address that the server wrote into its certificate. This one goes only by
// the certificates that the server sent and by the authorities of Windows.
var serverCheck = func(host string) func(tls.ConnectionState) error {
	return func(state tls.ConnectionState) error { return checkServer(0, host, state.PeerCertificates) }
}

// checkServer says whether Windows trusts the first certificate for a server with this name. engine is the
// one of Windows with its usual authorities, or 0. Each answer but a good one is an error.
func checkServer(engine windows.Handle, host string, sent []*x509.Certificate) error {
	if host == "" || len(sent) == 0 {
		return errors.New("nothing names the server")
	}
	store, err := windows.CertOpenStore(windows.CERT_STORE_PROV_MEMORY, 0, 0, windows.CERT_STORE_DEFER_CLOSE_UNTIL_LAST_FREE_FLAG, 0)
	if err != nil {
		return fmt.Errorf("the store of the certificates: %w", err)
	}
	defer windows.CertCloseStore(store, 0)
	var leaf *windows.CertContext
	for at, one := range sent {
		context, err := windows.CertCreateCertificateContext(windows.X509_ASN_ENCODING|windows.PKCS_7_ASN_ENCODING, &one.Raw[0], uint32(len(one.Raw)))
		if err != nil {
			return fmt.Errorf("a certificate of the server: %w", err)
		}
		var kept **windows.CertContext
		if at == 0 {
			kept = &leaf
		}
		err = windows.CertAddCertificateContextToStore(store, context, windows.CERT_STORE_ADD_ALWAYS, kept)
		_ = windows.CertFreeCertificateContext(context)
		if err != nil {
			return fmt.Errorf("a certificate of the server: %w", err)
		}
	}
	defer windows.CertFreeCertificateContext(leaf)

	forServers := []byte("1.3.6.1.5.5.7.3.1\x00") // szOID_PKIX_KP_SERVER_AUTH
	uses := []*byte{&forServers[0]}
	wanted := &windows.CertChainPara{}
	wanted.Size = uint32(unsafe.Sizeof(*wanted))
	wanted.RequestedUsage.Type = windows.USAGE_MATCH_TYPE_OR
	wanted.RequestedUsage.Usage = windows.CertEnhKeyUsage{Length: uint32(len(uses)), UsageIdentifiers: &uses[0]}
	name, err := windows.UTF16PtrFromString(strings.TrimSuffix(host, "."))
	if err != nil {
		return err
	}
	server := &windows.SSLExtraCertChainPolicyPara{AuthType: windows.AUTHTYPE_SERVER, ServerName: name}
	server.Size = uint32(unsafe.Sizeof(*server))
	var held runtime.Pinner // Windows follows the addresses in these
	defer held.Unpin()
	for _, one := range []any{&forServers[0], &uses[0], name, server} {
		held.Pin(one)
	}

	var chain *windows.CertChainContext
	if err := buildChain(engine, leaf, nil, store, wanted, askNoAddress, 0, &chain); err != nil {
		return fmt.Errorf("the authorities of the certificate: %w", err)
	}
	defer windows.CertFreeCertificateChain(chain)
	switch faults := chain.TrustStatus.ErrorStatus; {
	case faults&windows.CERT_TRUST_IS_PARTIAL_CHAIN != 0:
		return errPartOfAChain
	case faults&windows.CERT_TRUST_IS_UNTRUSTED_ROOT != 0:
		return x509.UnknownAuthorityError{Cert: sent[0]}
	case faults&windows.CERT_TRUST_IS_NOT_TIME_VALID != 0:
		return x509.CertificateInvalidError{Cert: sent[0], Reason: x509.Expired}
	case faults != windows.CERT_TRUST_NO_ERROR:
		return fmt.Errorf("the certificate has the faults %#x", faults)
	}

	policy := &windows.CertChainPolicyPara{ExtraPolicyPara: windows.Pointer(unsafe.Pointer(server))}
	policy.Size = uint32(unsafe.Sizeof(*policy))
	status := &windows.CertChainPolicyStatus{}
	status.Size = uint32(unsafe.Sizeof(*status))
	if err := windows.CertVerifyCertificateChainPolicy(windows.CERT_CHAIN_POLICY_SSL, chain, policy, status); err != nil {
		return fmt.Errorf("the check of the certificate: %w", err)
	}
	switch windows.Handle(status.Error) {
	case 0:
	case windows.CERT_E_CN_NO_MATCH:
		return x509.HostnameError{Certificate: sent[0], Host: host}
	case windows.CERT_E_EXPIRED:
		return x509.CertificateInvalidError{Cert: sent[0], Reason: x509.Expired}
	case windows.CERT_E_UNTRUSTEDROOT:
		return x509.UnknownAuthorityError{Cert: sent[0]}
	default:
		return fmt.Errorf("the check of the certificate: %w", syscall.Errno(status.Error))
	}
	return checkedByGo(host, sent[0], chain)
}

// checkedByGo looks once more at the chain that Windows trusts, with its last certificate as the only
// authority. So Go looks for no authority itself, and it finds a signature that only Windows takes for a good
// one (CVE-2020-0601).
func checkedByGo(host string, leaf *x509.Certificate, chain *windows.CertChainContext) error {
	if chain.ChainCount == 0 || chain.Chains == nil {
		return errors.New("no chain of certificates")
	}
	last := unsafe.Slice(chain.Chains, chain.ChainCount)[chain.ChainCount-1]
	roots, between := x509.NewCertPool(), x509.NewCertPool()
	elements := unsafe.Slice(last.Elements, last.NumElements)
	for at, element := range elements {
		one, err := x509.ParseCertificate(unsafe.Slice(element.CertContext.EncodedCert, element.CertContext.Length))
		if err != nil {
			return err
		}
		if at == len(elements)-1 {
			roots.AddCert(one)
		} else if at > 0 {
			between.AddCert(one)
		}
	}
	_, err := leaf.Verify(x509.VerifyOptions{DNSName: host, Roots: roots, Intermediates: between})
	return err
}
