// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

const content = "the archive of the maker"

// network is a server of this test under names of the public internet. It notes who was asked, and
// it reaches no other server.
type network struct {
	downloader
	names map[string][]string // host -> the addresses that it has, one list for each time it is asked

	lock     sync.Mutex
	dialed   []string
	requests []*http.Request
	files    []*os.File // that the download made
}

// slowToClose is a connection on a computer that is busy.
type slowToClose struct{ net.Conn }

func (c slowToClose) Close() error {
	time.Sleep(200 * time.Millisecond)
	return c.Conn.Close()
}

func newNetwork(t *testing.T, serve http.HandlerFunc) *network {
	t.Helper()
	n := &network{names: map[string][]string{"downloads.example.com": {"1.0.0.1"}, "files.example.com": {"1.0.0.2"}}}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.lock.Lock()
		n.requests = append(n.requests, r)
		n.lock.Unlock()
		serve(w, r)
	}))
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	t.Cleanup(server.Close)
	n.downloader = downloader{
		resolve: func(_ context.Context, host string) ([]netip.Addr, error) {
			lists := n.names[host]
			if len(lists) == 0 {
				return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
			}
			if len(lists) > 1 {
				n.names[host] = lists[1:]
			}
			var numbers []netip.Addr
			for _, number := range strings.Fields(lists[0]) {
				numbers = append(numbers, netip.MustParseAddr(number))
			}
			return numbers, nil
		},
		dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			n.dialed = append(n.dialed, address)
			return new(net.Dialer).DialContext(ctx, network, server.Listener.Addr().String())
		},
		tls: server.Client().Transport.(*http.Transport).TLSClientConfig,
		create: func(folder string) (*os.File, error) {
			file, err := createTemporary(folder)
			n.files = append(n.files, file)
			return file, err
		},
		folder: t.TempDir(), free: func(string) (uint64, error) { return 100 << 30, nil }, most: 1 << 20, patience: 20 * time.Second, start: 20 * time.Second,
		proxy: func() bool { return false },
	}
	return n
}

func (n *network) get(address, text string) (*os.File, error) {
	sum := sha256.Sum256([]byte(text))
	return n.fetch(&manifest.Download{URL: address, SHA256: strings.ToUpper(hex.EncodeToString(sum[:]))})
}

// empty is what the person finds of a download afterwards.
func (n *network) empty(t *testing.T) {
	t.Helper()
	if left, err := os.ReadDir(n.folder); err != nil || len(left) != 0 {
		t.Errorf("the download left %v (%v)", left, err)
	}
}

func TestADownloadGivesTheFileAndLeavesNothing(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://proxy.example.com:3128")
	n := newNetwork(t, func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "id", Value: "1", Domain: "example.com"})
		if r.Host == "downloads.example.com" {
			http.Redirect(w, r, "https://files.example.com/a%20b.zip?key=1#top", http.StatusFound)
			return
		}
		io.WriteString(w, content)
	})
	file, err := n.get("https://downloads.example.com/tool.zip", content)
	if err != nil {
		t.Fatal(err)
	}
	if text, err := io.ReadAll(file); err != nil || string(text) != content {
		t.Errorf("read %q, %v", text, err)
	}
	if want := []string{"1.0.0.1:443", "1.0.0.2:443"}; !slices.Equal(n.dialed, want) {
		t.Errorf("connected to %v, want %v", n.dialed, want)
	}
	if last := n.requests[1]; last.URL.RequestURI() != "/a%20b.zip?key=1" {
		t.Errorf("asked for %s", last.URL.RequestURI())
	}
	for _, r := range n.requests {
		names := make([]string, 0, len(r.Header))
		for name := range r.Header {
			names = append(names, name)
		}
		slices.Sort(names)
		if !slices.Equal(names, []string{"Connection", "User-Agent"}) || r.UserAgent() != "Endstate" {
			t.Errorf("the request tells %v", r.Header)
		}
	}
	file.Close()
	n.empty(t)
}

// The person decides by the name of the server, so the row, the approval and the connection have one name.
func TestTheServerOnTheScreenIsTheOneThatIsAsked(t *testing.T) {
	const host = "xn--wgv71a119e.example.com"
	n := newNetwork(t, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, content) })
	asked := ""
	n.resolve = func(_ context.Context, name string) ([]netip.Addr, error) {
		asked = name
		return []netip.Addr{netip.MustParseAddr("1.0.0.1")}, nil
	}
	a := app("tool", "Tool", "https://"+host+"/tool.zip", sumA, "Tool.exe")
	row := newComputer(t).row(a)
	file, err := n.get(row.URL, content)
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
	if row.Host != host || !strings.Contains(row.Message, host) || asked != host || n.requests[0].Host != host {
		t.Errorf("the row has %q and says %q, the engine asked for %q as %q", row.Host, row.Message, asked, n.requests[0].Host)
	}
}

// Each of these servers is one that a person can meet, or that somebody can set up on purpose.
func TestADownloadThatFailsSaysWhyAndLeavesNothing(t *testing.T) {
	send := func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, content) }
	to := func(address string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Host == "downloads.example.com" {
				w.Header().Set("Location", address)
				w.WriteHeader(http.StatusTemporaryRedirect)
				return
			}
			send(w, r)
		}
	}
	answers := func(text string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
				io.WriteString(conn, text)
				conn.Close()
			}
		}
	}
	for name, test := range map[string]struct {
		serve  http.HandlerFunc
		change func(*network)
		text   string // of the file that the setup names
		reason string
		dialed []string // default: the first server alone
		says   string
		hides  string
		call   string
	}{
		"another file": {serve: send, text: "the file of last month", reason: "link_other_file", says: "another file than the setup names"},
		"a redirect into the home network": {serve: to("https://files.example.com/tool.zip?key=secret"), reason: "link_address_not_public",
			change: func(n *network) { n.names["files.example.com"] = []string{"192.168.1.5"} }, says: "files.example.com", hides: "secret"},
		"a redirect to a number of the home network": {serve: to("https://10.0.0.1/tool.zip"), reason: "link_address_not_public", says: "10.0.0.1"},
		"a redirect to this computer":                {serve: to("https://localhost:8443/tool.zip"), reason: "link_address_not_public"},
		"a redirect to http":                         {serve: to("http://files.example.com/tool.zip"), reason: "link_address_not_public"},
		"a redirect with a login":                    {serve: to("https://me:secret@files.example.com/tool.zip"), reason: "link_address_not_public", hides: "secret"},
		"a name that moves into the home network": {reason: "link_address_not_public",
			serve:  func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/again.zip", http.StatusFound) },
			change: func(n *network) { n.names["downloads.example.com"] = []string{"1.0.0.1", "127.0.0.1"} }},
		"a redirect to letters that look alike": {serve: to("https://files.ex%D0%B0mple.com/tool.zip"), reason: "link_address_not_public", says: `files.ex\u0430mple.com`},
		"no end of redirects": {reason: "link_download_failed", says: "more than 5 times",
			serve:  func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/again.zip", http.StatusFound) },
			dialed: slices.Repeat([]string{"1.0.0.1:443"}, 6)},
		"no such file": {serve: http.NotFound, reason: "link_download_failed", says: "404"},
		"a name that nobody knows": {serve: send, reason: "link_download_failed", dialed: []string{}, says: "failed: no server has this name.",
			change: func(n *network) { delete(n.names, "downloads.example.com") }},
		"a certificate of somebody else": {serve: send, reason: "link_download_failed", says: "from an authority that this computer does not trust",
			change: func(n *network) { n.tls, n.check = &tls.Config{RootCAs: x509.NewCertPool()}, serverCheck }},
		"a certificate for another name": {serve: to("https://files.example.org/tool.zip"), reason: "link_download_failed", says: `"files.example.org" is for another name`,
			change: func(n *network) { n.names["files.example.org"] = []string{"1.0.0.3"} }, dialed: []string{"1.0.0.1:443", "1.0.0.3:443"}},
		"a file that says it is too large": {reason: "link_too_large", serve: func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "1048577")
			w.(http.Flusher).Flush()
		}},
		"a file that grows": {reason: "link_too_large", serve: func(w http.ResponseWriter, _ *http.Request) {
			for range 20 {
				w.Write(make([]byte, 100<<10))
				w.(http.Flusher).Flush()
			}
		}},
		"a full disk": {serve: send, reason: "link_no_space", change: func(n *network) {
			n.free = func(string) (uint64, error) { return 1<<30 + uint64(len(content)) - 1, nil }
		}},
		"a disk that fills up": {reason: "link_no_space", change: func(n *network) {
			n.most = 1 << 30
			looks := 0
			n.free = func(string) (uint64, error) { looks++; return uint64(3-looks) << 30, nil }
		}, serve: func(w http.ResponseWriter, _ *http.Request) {
			for range 80 {
				if _, err := w.Write(make([]byte, 1<<20)); err != nil {
					return
				}
			}
		}},
		// What a server writes in its answer is in no message, because it would be a sentence of Endstate there.
		"an answer with a line that is no header": {reason: "link_download_failed", says: "failed: the server sent an answer that is not valid.", hides: "secret",
			serve: answers("HTTP/1.1 200 OK\r\nsecret words\r\n\r\n")},
		"an answer that is no HTTP":       {reason: "link_download_failed", says: "failed: the server sent an answer that is not valid.", hides: "secret", serve: answers("secret words\r\n\r\n")},
		"a part with a length of letters": {reason: "link_download_failed", says: "before its end: the server sent an answer that is not valid.", serve: answers("HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\nsecret\r\n"), hides: "secret"},
		"headers without an end": {reason: "link_download_failed", says: "failed: the server sent an answer that is not valid.",
			serve: answers("HTTP/1.1 200 OK\r\nX-Long: " + strings.Repeat("x", 100<<10) + "\r\nContent-Length: 0\r\n\r\n")},
		"no connection": {serve: send, reason: "link_download_failed", says: "failed: there is no connection to the server.", change: func(n *network) {
			n.dial = func(_ context.Context, network, address string) (net.Conn, error) {
				n.dialed = append(n.dialed, address)
				return nil, &net.OpError{Op: "dial", Net: network, Err: os.NewSyscallError("connect", os.ErrPermission)}
			}
		}, call: "connect: permission denied"},
		"a connection that breaks": {reason: "link_download_failed", says: "before its end: the connection ended.", serve: func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "1000")
			io.WriteString(w, content)
		}},
		"a server that stops to send": {reason: "link_download_failed", says: "sent nothing", change: func(n *network) { n.patience = 100 * time.Millisecond },
			serve: func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, content)
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			}},
		// The end of the connection reaches the server first, and its answer then looks complete.
		"a server that ends its answer when the engine gives up": {reason: "link_download_failed", says: "sent nothing", change: func(n *network) {
			n.patience = 100 * time.Millisecond
			dial := n.dial
			n.dial = func(ctx context.Context, network, address string) (net.Conn, error) {
				conn, err := dial(ctx, network, address)
				return slowToClose{conn}, err
			}
		}, serve: func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, content[:5])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}},
		"a server that sends a little for ever": {reason: "link_download_failed", says: "too slow", change: func(n *network) { n.start = 300 * time.Millisecond },
			serve: func(w http.ResponseWriter, r *http.Request) {
				for r.Context().Err() == nil {
					io.WriteString(w, ".")
					w.(http.Flusher).Flush()
					time.Sleep(10 * time.Millisecond)
				}
			}},
		"no connection behind a proxy": {serve: send, reason: "link_download_failed", says: "A proxy is set on this computer", dialed: []string{},
			change: func(n *network) {
				delete(n.names, "downloads.example.com")
				n.proxy = func() bool { return true }
			}},
	} {
		t.Run(name, func(t *testing.T) {
			n := newNetwork(t, test.serve)
			if test.change != nil {
				test.change(n)
			}
			if test.text == "" {
				test.text = content
			}
			file, err := n.get("https://downloads.example.com/tool.zip", test.text)
			var failure *Failure
			if file != nil || !errors.As(err, &failure) || failure.Reason != test.reason || !strings.Contains(failure.Message, test.says) {
				t.Fatalf("file %v, error %#v; want the reason %q with %q", file, err, test.reason, test.says)
			}
			if failure.Call != test.call {
				t.Errorf("the call of the system is %q, want %q", failure.Call, test.call)
			}
			if test.hides != "" && strings.Contains(failure.Message, test.hides) {
				t.Errorf("the message has a part of the address after the redirect: %s", failure.Message)
			}
			if test.dialed == nil {
				test.dialed = []string{"1.0.0.1:443"}
			}
			if !slices.Equal(n.dialed, test.dialed) {
				t.Errorf("connected to %v, want %v", n.dialed, test.dialed)
			}
			// On Windows a file that stays open stays on the disk too.
			for _, file := range n.files {
				if err := file.Close(); !errors.Is(err, os.ErrClosed) {
					t.Errorf("the refused file was open: %v", err)
				}
			}
			n.empty(t)
		})
	}
}

// A large file from a slow server needs longer than the head start, and what arrived gives it that time.
func TestADownloadGetsMoreTimeForWhatArrived(t *testing.T) {
	text := strings.Repeat("x", 10*slowest)
	n := newNetwork(t, func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, text[:9*slowest])
		w.(http.Flusher).Flush()
		time.Sleep(1600 * time.Millisecond)
		io.WriteString(w, text[9*slowest:])
	})
	n.start = 1500 * time.Millisecond
	file, err := n.get("https://downloads.example.com/tool.zip", text)
	if err != nil {
		t.Fatal(err)
	}
	file.Close() // Windows deletes no folder with an open file
}

func TestAProxyOfTheEnvironmentIsFound(t *testing.T) {
	for _, name := range []string{"HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy"} {
		t.Setenv(name, "")
	}
	before := proxyIsSet() // Windows has settings of its own
	t.Setenv("https_proxy", "http://proxy.example.com:3128")
	if !proxyIsSet() || before && runtime.GOOS != "windows" {
		t.Errorf("a proxy: %v, none: %v", proxyIsSet(), before)
	}
}

// A name can have several addresses, and the engine takes only one that it checked.
func TestADownloadTakesOnlyThePublicAddressesOfAName(t *testing.T) {
	n := newNetwork(t, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, content) })
	n.names["downloads.example.com"] = []string{"10.0.0.1 ::1 1.0.0.9"}
	file, err := n.get("https://downloads.example.com:8443/tool.zip", content)
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
	if !slices.Equal(n.dialed, []string{"1.0.0.9:8443"}) {
		t.Errorf("connected to %v", n.dialed)
	}
}

// Windows deletes the file with the last handle to it, and the other systems never give it a name.
func TestAnEngineThatIsKilledLeavesNoDownload(t *testing.T) {
	const child = "ENDSTATE_TEST_DOWNLOAD_FOLDER"
	if folder := os.Getenv(child); folder != "" {
		file, err := createTemporary(folder)
		if err == nil {
			_, err = file.WriteString(content)
		}
		fmt.Println("ready", err)
		time.Sleep(time.Minute)
		t.Fatal("nobody killed this engine: ", file.Name())
	}
	folder := t.TempDir()
	engine := exec.Command(os.Args[0], "-test.run=^TestAnEngineThatIsKilledLeavesNoDownload$")
	engine.Env = append(os.Environ(), child+"="+folder)
	out, err := engine.StdoutPipe()
	if err == nil {
		err = engine.Start()
	}
	if err != nil {
		t.Fatal(err)
	}
	line, readErr := bufio.NewReader(out).ReadString('\n')
	if err := engine.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = engine.Wait()
	if line != "ready <nil>\n" {
		t.Fatalf("the engine said %q, %v", line, readErr)
	}
	if left, err := os.ReadDir(folder); err != nil || len(left) != 0 {
		t.Errorf("the download left %v (%v)", left, err)
	}
}
