// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package sessionbus

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"testing"
	"time"
)

// The session proofs rest on /proc: the user must come from the effective
// field of the Uid line, and the parent from PPid.
func TestReadProcessReportsEffectiveUserParentAndEnvironment(t *testing.T) {
	process, err := ReadProcess(uint32(os.Getpid()))
	if err != nil {
		t.Skipf("no readable /proc: %v", err)
	}
	if process.UID != uint32(os.Geteuid()) || process.Parent != uint32(os.Getppid()) || process.Truncated || process.EnvironDenied || !bytes.Contains(process.Environ, []byte("PATH=")) {
		t.Fatalf("own process: %+v", process)
	}
	status, err := parseStatus([]byte("Name:\tx\nUid:\t1000\t2000\t3000\t4000\nPPid:\t77\n"))
	if err != nil || status.UID != 2000 || status.Parent != 77 {
		t.Fatalf("status: %+v %v", status, err)
	}
	if _, err := parseStatus([]byte("Name:\tx\nUid:\t1\t1\t1\t1\n")); err == nil {
		t.Fatal("a status without a PPid line was accepted")
	}
}

// A stopped bus daemon still accepts connections and never answers. Capture
// detection has no deadline of its own, so the handshake must end by itself.
func TestDialEndsAHandshakeThatNeverAnswers(t *testing.T) {
	// An abstract socket avoids the filesystem path limit of a long scratch directory.
	name := fmt.Sprintf("@endstate-sessionbus-test-%d-%d", os.Getpid(), time.Now().UnixNano())
	listener, err := net.Listen("unix", name)
	if err != nil {
		t.Skipf("no abstract unix sockets: %v", err)
	}
	defer listener.Close()
	held := make(chan net.Conn, 1)
	go func() {
		if conn, err := listener.Accept(); err == nil {
			held <- conn
		}
	}()
	defer func() {
		select {
		case conn := <-held:
			conn.Close()
		default:
		}
	}()
	done := make(chan error, 1)
	go func() {
		conn, err := Dial(100*time.Millisecond)(context.Background(), "unix:abstract="+name[1:])
		if err == nil {
			conn.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a bus that never answered was accepted")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the handshake with a silent bus was not bounded")
	}
}
