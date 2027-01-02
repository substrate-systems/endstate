// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// authority makes certificates of this test, which name address for everything that a certificate can name.
type authority struct {
	t       *testing.T
	cert    *x509.Certificate
	key     *ecdsa.PrivateKey
	address string
}

var serial int64

func (a *authority) issue(change func(*x509.Certificate)) *authority {
	a.t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		a.t.Fatal(err)
	}
	serial++
	wanted := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano() + serial), Subject: pkix.Name{CommonName: "Example " + big.NewInt(time.Now().UnixNano()+serial).String()},
		NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: time.Now().Add(48 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, BasicConstraintsValid: true,
	}
	if a.cert != nil {
		wanted.IssuingCertificateURL = []string{a.address + "/authority.crt"}
		wanted.OCSPServer, wanted.CRLDistributionPoints = []string{a.address + "/ocsp"}, []string{a.address + "/list.crl"}
	}
	change(wanted)
	parent, signer := wanted, key
	if a.cert != nil {
		parent, signer = a.cert, a.key
	}
	raw, err := x509.CreateCertificate(rand.Reader, wanted, parent, &key.PublicKey, signer)
	if err != nil {
		a.t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(raw)
	if err != nil {
		a.t.Fatal(err)
	}
	return &authority{t: a.t, cert: cert, key: key, address: a.address}
}

func anAuthority(c *x509.Certificate) {
	c.IsCA, c.KeyUsage = true, x509.KeyUsageCertSign|x509.KeyUsageCRLSign
}

func aServer(names ...string) func(*x509.Certificate) {
	return func(c *x509.Certificate) {
		c.DNSNames, c.ExtKeyUsage = names, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	}
}

// engineWith is a Windows that trusts only this authority.
func engineWith(t *testing.T, root *x509.Certificate) windows.Handle {
	t.Helper()
	store, err := windows.CertOpenStore(windows.CERT_STORE_PROV_MEMORY, 0, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { windows.CertCloseStore(store, 0) })
	context, err := windows.CertCreateCertificateContext(windows.X509_ASN_ENCODING, &root.Raw[0], uint32(len(root.Raw)))
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.CertAddCertificateContextToStore(store, context, windows.CERT_STORE_ADD_ALWAYS, nil); err != nil {
		t.Fatal(err)
	}
	_ = windows.CertFreeCertificateContext(context)
	// CERT_CHAIN_ENGINE_CONFIG
	config := struct {
		size                                          uint32
		restrictedRoot, restrictedTrust, restrictedBy windows.Handle
		additional                                    uint32
		additionalStores                              *windows.Handle
		flags, timeout, most, cycles                  uint32
		onlyRoots, onlyPeople                         windows.Handle
		onlyFlags                                     uint32
	}{onlyRoots: store}
	config.size = uint32(unsafe.Sizeof(config))
	library := windows.NewLazySystemDLL("crypt32.dll")
	var engine windows.Handle
	if ok, _, err := library.NewProc("CertCreateCertificateChainEngine").Call(uintptr(unsafe.Pointer(&config)), uintptr(unsafe.Pointer(&engine))); ok == 0 {
		t.Fatal(err)
	}
	t.Cleanup(func() { library.NewProc("CertFreeCertificateChainEngine").Call(uintptr(engine)) })
	return engine
}

// A server can write any address into its certificate, also one in the home network. Nobody asks it.
func TestNoAddressInTheCertificateOfAServerIsAsked(t *testing.T) {
	var asked atomic.Int32
	var missing []byte
	listener := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if strings.HasSuffix(r.URL.Path, ".crt") {
			w.Write(missing)
		}
	}))
	defer listener.Close()

	root := (&authority{t: t, address: listener.URL}).issue(anAuthority)
	between := root.issue(anAuthority)
	missing = between.cert.Raw
	const host = "downloads.example.com"
	good := between.issue(aServer(host))
	engine, usual := engineWith(t, root.cert), windows.Handle(0)
	expired := between.issue(func(c *x509.Certificate) { aServer(host)(c); c.NotAfter = time.Now().Add(-time.Hour) })
	other := between.issue(func(c *x509.Certificate) {
		aServer(host)(c)
		c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	})
	number := between.issue(func(c *x509.Certificate) { aServer()(c); c.IPAddresses = []net.IP{net.ParseIP("1.0.0.1")} })
	cases := map[string]struct {
		engine windows.Handle
		host   string
		sent   []*authority
		says   string // "" for a good one
		refuse bool
	}{
		"a good one":                     {engine, host, []*authority{good, between}, "", false},
		"a good one with its root":       {engine, host, []*authority{good, between, root}, "", false},
		"a good one in any letter case":  {engine, "Downloads.Example.com", []*authority{good, between}, "", false},
		"a number":                       {engine, "1.0.0.1", []*authority{number, between}, "", false},
		"another number":                 {engine, "1.0.0.2", []*authority{number, between}, "for another name", true},
		"another name":                   {engine, "files.example.com", []*authority{good, between}, "for another name", true},
		"expired":                        {engine, host, []*authority{expired, between}, "has expired", true},
		"a part of the chain":            {engine, host, []*authority{good}, "does not send all the certificates", true},
		"an authority of its own":        {usual, host, []*authority{good, between, root}, "does not trust", true},
		"an authority that is not there": {usual, host, []*authority{good, between}, "leads to no authority", true},
		"not for a server":               {engine, host, []*authority{other, between}, "", true},
		"no name":                        {engine, "", []*authority{good, between}, "", true},
		"no certificate":                 {engine, host, nil, "", true},
	}
	for name, test := range cases {
		var sent []*x509.Certificate
		for _, one := range test.sent {
			sent = append(sent, one.cert)
		}
		err := checkServer(test.engine, test.host, sent)
		said := ""
		if err != nil {
			said = problemOfServer(err)
		}
		if (err != nil) != test.refuse || !strings.Contains(said, test.says) {
			t.Errorf("%s: %v, in words %q", name, err, said)
		}
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("an address of a certificate was asked %d times", n)
	}

	// A whole download from a server that sends a part of its chain.
	n := newNetwork(t, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, content) })
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, content) }))
	chain := [][]byte{good.cert.Raw}
	server.TLS = &tls.Config{GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		return &tls.Certificate{Certificate: chain, PrivateKey: good.key}, nil
	}}
	server.StartTLS()
	defer server.Close()
	n.dial = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, network, server.Listener.Addr().String())
	}
	n.tls = &tls.Config{MinVersion: tls.VersionTLS12}
	n.check = func(host string) func(tls.ConnectionState) error {
		return func(state tls.ConnectionState) error { return checkServer(engine, host, state.PeerCertificates) }
	}
	_, err := n.get("https://downloads.example.com/tool.zip", content)
	var failed *Failure
	if !errors.As(err, &failed) || failed.Reason != ReasonDownloadFailed || !strings.Contains(failed.Message, "does not send all the certificates") {
		t.Errorf("a download from it: %v", err)
	}
	chain = append(chain, between.cert.Raw)
	file, err := n.get("https://downloads.example.com/tool.zip", content)
	if err != nil {
		t.Errorf("a download with the whole chain: %v", err)
	} else {
		file.Close()
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("a download asked an address of a certificate %d times", n)
	}

	// Without the flag Windows does ask, so the listener would have noticed.
	build := buildChain
	t.Cleanup(func() { buildChain = build })
	buildChain = func(engine windows.Handle, leaf *windows.CertContext, at *windows.Filetime, store windows.Handle, wanted *windows.CertChainPara, flags uint32, reserved uintptr, found **windows.CertChainContext) error {
		return build(engine, leaf, at, store, wanted, flags&^askNoAddress, reserved, found)
	}
	err = checkServer(engine, host, []*x509.Certificate{between.issue(aServer(host)).cert})
	if asked.Load() == 0 {
		t.Errorf("without the flag Windows asked nobody (%v), so this test shows nothing", err)
	}
}
