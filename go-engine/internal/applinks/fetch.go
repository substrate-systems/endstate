// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/addresses"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// Failure says why an app from a link is not installed, with a stable reason.
type Failure struct {
	Reason, Message string
	Call            string // what Go wrote about the call of the system that failed, or nothing
}

func (f *Failure) Error() string { return f.Message }

// The reasons of a download.
const (
	ReasonNotPublic      = "link_address_not_public"
	ReasonOtherFile      = "link_other_file"
	ReasonTooLarge       = "link_too_large"
	ReasonNoSpace        = "link_no_space"
	ReasonDownloadFailed = "link_download_failed"
)

// The reasons of an app that was downloaded and not installed.
const (
	ReasonArchive        = "link_archive_refused"
	ReasonNoMark         = "link_no_mark"
	ReasonBadSignature   = "link_signature_invalid"
	ReasonOtherPublisher = "link_other_publisher"
	ReasonFolderExists   = "link_folder_exists"
	ReasonFailed         = "install_failed"
	// ReasonNotChecked is the one for an app that the person then installs.
	ReasonNotChecked = "manual_required"
)

const (
	maxRedirects = 5
	maxDownload  = 2 << 30
	keepFree     = 1 << 30
	checkSpace   = 32 << 20 // written between two looks at the free space
	slowest      = 64 << 10 // bytes in a second, after the head start
	maxHeaders   = 64 << 10
)

// downloader is a download with what a test replaces: the network and the limits.
type downloader struct {
	resolve  func(ctx context.Context, host string) ([]netip.Addr, error)
	dial     func(ctx context.Context, network, address string) (net.Conn, error)
	tls      *tls.Config
	check    func(host string) func(tls.ConnectionState) error // of a server, or nil for the one of Go
	folder   string
	create   func(folder string) (*os.File, error)
	free     func(folder string) (uint64, error)
	most     int64
	patience time.Duration // with a server that sends nothing
	start    time.Duration // the head start of a slow server
	proxy    func() bool   // is one set on this computer?
}

// Fetch downloads the file of an app. It gives the file at its start, and only when it is the one that
// the setup names. The file has no name that outlives it: closing it, or the end of the engine, deletes it.
func Fetch(d *manifest.Download) (*os.File, error) { return onThisComputer().fetch(d) }

// FetchNew downloads a file that no setup names yet, and gives it with its checksum. The file is as the one
// of Fetch.
func FetchNew(address string) (*os.File, string, error) {
	return onThisComputer().download(&manifest.Download{URL: address})
}

func onThisComputer() downloader {
	dialer := &net.Dialer{Timeout: 30 * time.Second}
	return downloader{
		resolve: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		},
		dial: dialer.DialContext, tls: &tls.Config{MinVersion: tls.VersionTLS12}, check: serverCheck,
		folder: os.TempDir(), create: createTemporary, free: bundle.FreeSpace, most: maxDownload, patience: time.Minute, start: 5 * time.Minute, proxy: proxyIsSet,
	}
}

func (l downloader) fetch(d *manifest.Download) (*os.File, error) {
	file, sum, err := l.download(d)
	if err != nil || strings.EqualFold(sum, d.SHA256) {
		return file, err
	}
	file.Close()
	return nil, failure(ReasonOtherFile, "The file from %q is another file than the setup names. Its checksum is %s, and the setup has %s. Nothing was unpacked.",
		hostOf(*d), sum, strings.ToLower(d.SHA256))
}

// download gives the file with its checksum, and compares nothing.
func (l downloader) download(d *manifest.Download) (_ *os.File, checksum string, err error) {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	idle := time.AfterFunc(l.patience, func() { cancel(errors.New("the server sent nothing for too long")) })
	defer idle.Stop()
	// The setup has no size, so what arrived says how long the whole download may take.
	began := time.Now()
	slow := time.AfterFunc(l.start, func() { cancel(errors.New("the server is too slow")) })
	defer slow.Stop()

	address, err := d.Address()
	if err != nil {
		return nil, "", failure(ReasonNotPublic, "The address of the download %v.", err)
	}
	response, host, err := l.open(ctx, idle, address)
	if err != nil {
		return nil, "", err
	}
	defer response.Body.Close()
	if response.ContentLength > l.most {
		return nil, "", l.tooLarge(host)
	}
	if err := l.room(uint64(max(response.ContentLength, 0))); err != nil {
		return nil, "", err
	}

	file, err := l.create(l.folder)
	if err != nil {
		return nil, "", failure(ReasonDownloadFailed, "The download cannot be written: %v.", err)
	}
	defer func() {
		if err != nil {
			file.Close()
		}
	}()
	sum, written, looked := sha256.New(), int64(0), int64(0)
	for buffer := make([]byte, 256<<10); ; {
		n, readErr := response.Body.Read(buffer)
		idle.Reset(l.patience)
		if written += int64(n); written > l.most {
			return nil, "", l.tooLarge(host)
		}
		slow.Reset(time.Until(began.Add(l.start + time.Duration(written/slowest)*time.Second)))
		if written-looked >= checkSpace {
			looked = written
			if err := l.room(0); err != nil {
				return nil, "", err
			}
		}
		sum.Write(buffer[:n])
		if _, err := file.Write(buffer[:n]); err != nil {
			return nil, "", failure(ReasonDownloadFailed, "The download cannot be written: %v.", err)
		}
		// When the engine gives up, the server can still end its answer, which then looks complete.
		if readErr == io.EOF && ctx.Err() == nil {
			break
		}
		if readErr != nil {
			return nil, "", failure(ReasonDownloadFailed, "The download from %q stopped before its end: %v.", host, problemOfNetwork(ctx, readErr))
		}
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, "", failure(ReasonDownloadFailed, "The download cannot be read: %v.", err)
	}
	return file, hex.EncodeToString(sum.Sum(nil)), nil
}

// open follows the redirects itself, so that each hop gets the same checks and none gets a cookie, a
// login or the address of the hop before. It gives the host that answered. No message has more of an
// address after a redirect, because its query can hold a key.
func (l downloader) open(ctx context.Context, idle *time.Timer, address *url.URL) (*http.Response, string, error) {
	for hop := 0; ; hop++ {
		idle.Reset(l.patience)
		host := address.Hostname()
		transport := &http.Transport{
			// No proxy: it would resolve the name itself, and could ask for a login.
			DialContext: l.dialPublic, TLSClientConfig: l.tlsFor(host), TLSHandshakeTimeout: 30 * time.Second,
			DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: maxHeaders,
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
		if err != nil {
			return nil, "", failure(ReasonDownloadFailed, "The address at %q cannot be asked.", host)
		}
		request.Header.Set("User-Agent", "Endstate")
		response, err := transport.RoundTrip(request)
		if err != nil {
			var known *Failure
			if errors.As(err, &known) {
				return nil, "", known
			}
			if problem := problemOfServer(err); problem != "" {
				return nil, "", failure(ReasonDownloadFailed, "The certificate of the server %q "+problem, host)
			}
			proxy := ""
			if l.proxy() {
				proxy = " A proxy is set on this computer, and Endstate does not use it for this download."
			}
			return nil, "", failure(ReasonDownloadFailed, "The download from %q failed: %v.%s", host, problemOfNetwork(ctx, err), proxy)
		}
		if response.StatusCode == http.StatusOK {
			return response, host, nil
		}
		response.Body.Close()
		location := response.Header.Get("Location")
		switch response.StatusCode {
		case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		default:
			location = ""
		}
		if location == "" {
			return nil, "", failure(ReasonDownloadFailed, "The server %q has no file at this address. It answered with status %d.", host, response.StatusCode)
		}
		if hop == maxRedirects {
			return nil, "", failure(ReasonDownloadFailed, "The address leads on more than %d times.", maxRedirects)
		}
		next, err := address.Parse(location)
		if err != nil {
			return nil, "", failure(ReasonDownloadFailed, "The server %q leads on to an address that cannot be read.", host)
		}
		if address, err = manifest.PublicAddress(next.String(), true); err != nil {
			return nil, "", failure(ReasonNotPublic, "The server %q leads on to an address at %+q, which %v.", host, next.Hostname(), err)
		}
	}
}

// tlsFor is the connection to one server. Where the engine checks the server itself, Go does not.
func (l downloader) tlsFor(host string) *tls.Config {
	config := l.tls.Clone()
	config.ServerName = host
	if l.check != nil {
		check := l.check(host)
		config.InsecureSkipVerify, config.VerifyConnection = true, func(state tls.ConnectionState) error {
			if err := check(state); err != nil {
				return fmt.Errorf("%w: %w", errCertificate, err) // it ends the connection
			}
			return nil
		}
	}
	return config
}

// errCertificate says that the engine refused the certificate of a server.
var errCertificate = errors.New("the certificate is refused")

// errPartOfAChain says that the certificates of a server lead to no authority.
var errPartOfAChain = errors.New("the certificates lead to no authority")

// problemOfServer says why a certificate was refused, or "" when err is about something else.
func problemOfServer(err error) string {
	var name x509.HostnameError
	var invalid x509.CertificateInvalidError
	var unknown x509.UnknownAuthorityError
	var refused *tls.CertificateVerificationError
	switch {
	case errors.Is(err, errPartOfAChain):
		return "leads to no authority that this computer knows. The server does not send all the certificates that belong to it, or its authority is not a public one. Only the owner of the server can correct that."
	case errors.As(err, &name):
		return "is for another name."
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return "has expired, or is not valid yet. The clock of this computer can be wrong too."
	case errors.As(err, &unknown):
		return "is from an authority that this computer does not trust."
	case errors.As(err, &refused), errors.Is(err, errCertificate):
		return "is not a valid one for a server."
	}
	return ""
}

// problemOfNetwork says in words of Endstate why a server gave no file. What Go writes can quote a line of the
// answer, and the server chooses that. A call of the system that failed stays in the error.
func problemOfNetwork(ctx context.Context, err error) error {
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	var name *net.DNSError
	var network net.Error
	var call *net.OpError
	words := "the server sent an answer that is not valid"
	switch {
	case errors.As(err, &name) && name.IsNotFound:
		words = "no server has this name"
	case errors.As(err, &name):
		words = "the name of the server could not be looked up"
	case errors.As(err, &network) && network.Timeout():
		words = "the server did not answer in time"
	case errors.As(err, &call) && call.Op == "dial":
		words = "there is no connection to the server"
	case strings.Contains(err.Error(), "tls: "):
		words = "no secure connection to the server came about"
	case errors.As(err, &call), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		words = "the connection ended"
	}
	problem := &networkProblem{words: words}
	errors.As(err, &problem.call)
	return problem
}

type networkProblem struct {
	words string
	call  *os.SyscallError // or nil
}

func (p *networkProblem) Error() string { return p.words }

// dialPublic connects only to an address that it looked at itself, so that no second answer for the
// name can lead anywhere else. The name still decides which certificate the server needs.
func (l downloader) dialPublic(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	numbers := []netip.Addr{}
	if number, parseErr := netip.ParseAddr(host); parseErr == nil {
		numbers = append(numbers, number)
	} else if numbers, err = l.resolve(ctx, host); err != nil {
		return nil, err
	}
	err = failure(ReasonNotPublic, "The server %q is not on the public internet.", host)
	for _, number := range numbers {
		if !addresses.IsPublic(number) {
			continue
		}
		var connection net.Conn
		if connection, err = l.dial(ctx, network, net.JoinHostPort(number.Unmap().String(), port)); err == nil {
			return connection, nil
		}
	}
	return nil, err
}

func (l downloader) room(rest uint64) error { return room(l.free, l.folder, rest, "for the download") }

// room fails when the rest would leave less of the disk free than Endstate keeps.
func room(free func(string) (uint64, error), folder string, rest uint64, what string) error {
	left, err := free(folder)
	if err != nil {
		return failure(ReasonNoSpace, "Nobody can say how much of the disk is free: %v.", err)
	}
	if left < keepFree || left-keepFree < rest {
		return failure(ReasonNoSpace, "The disk has too little free space %s. At least 1 GiB has to stay free.", what)
	}
	return nil
}

func (l downloader) tooLarge(host string) error {
	return failure(ReasonTooLarge, "The file from %q is larger than %d MiB.", host, l.most>>20)
}

func failure(reason, format string, parts ...any) *Failure {
	f := &Failure{Reason: reason}
	for _, part := range parts {
		if err, ok := part.(error); ok && f.Call == "" {
			var inner *Failure
			var network *networkProblem
			if f.Call, _, _ = systemCall(err); f.Call == "" && errors.As(err, &inner) {
				f.Call = inner.Call
			} else if errors.As(err, &network) && network.call != nil {
				f.Call = network.call.Error()
			}
		}
	}
	f.Message = say(format, parts...)
	return f
}

// AsFailure is the failure in err, or one with this reason.
func AsFailure(reason string, err error) *Failure {
	var known *Failure
	if errors.As(err, &known) {
		return known
	}
	return failure(reason, "%v.", err)
}

// Detail is the failure for a program, and call for whoever looks for its cause.
func (f *Failure) Detail() map[string]any {
	detail := map[string]any{"reason": f.Reason}
	if f.Call != "" {
		detail["call"] = f.Call
	}
	return detail
}
