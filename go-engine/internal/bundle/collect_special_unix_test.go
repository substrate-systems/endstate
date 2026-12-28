// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package bundle

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// legacyResult captures one module and fails when that waits for something.
func legacyResult(t *testing.T, mod *modules.Module) (LegacyModuleCaptureResult, string) {
	t.Helper()
	type outcome struct {
		legacy *legacyCaptureCollection
		err    error
	}
	staging, done := t.TempDir(), make(chan outcome, 1)
	go func() {
		legacy, err := collectLegacyCaptureLanes([]*modules.Module{mod}, staging, false, nil, nil)
		done <- outcome{legacy, err}
	}()
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatal(got.err)
		}
		return got.legacy.modules[0], staging
	case <-time.After(5 * time.Second):
		t.Fatal("the capture waits for something that is no file")
		return LegacyModuleCaptureResult{}, ""
	}
}

func makePipe(t *testing.T, path string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
}

// makeSocket gives a socket on which nothing may knock. Its path has to be short.
func makeSocket(t *testing.T, path string) (touched func() bool) {
	t.Helper()
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return func() bool {
		_ = listener.SetDeadline(time.Now().Add(20 * time.Millisecond))
		conn, err := listener.Accept()
		if err == nil {
			_ = conn.Close()
		}
		return err == nil
	}
}

func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "s")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// An app keeps connections and pipes beside its settings while it runs. They hold no
// settings, so a save takes the rest and names them.
func TestCaptureKeepsTheRestBesideAConnection(t *testing.T) {
	base := shortTempDir(t)
	app := filepath.Join(base, "app")
	writeSettings(t, app, "settings.json", "sub/more.json", "private/one", "Cache/data")
	touched := makeSocket(t, filepath.Join(app, "agent"))
	makePipe(t, filepath.Join(app, "sub", "pipe"))
	linkSettings(t, "sub/pipe", filepath.Join(app, "to-pipe"))
	linkSettings(t, os.DevNull, filepath.Join(app, "to-device"))
	// The module leaves these out anyway, so nobody has to know.
	makePipe(t, filepath.Join(app, "a.log"))
	makePipe(t, filepath.Join(app, "private", "pipe"))
	makePipe(t, filepath.Join(app, "Cache", "pipe"))
	linkSettings(t, "a.log", filepath.Join(app, "to-log"))

	mod := &modules.Module{ID: "apps.demo", DisplayName: "Demo",
		Capture: &modules.CaptureDef{
			Files: []modules.CaptureFile{
				{Source: app, Dest: "app"},
				{Source: filepath.Join(app, "sub", "pipe"), Dest: "pipe", Optional: true},
			},
			ExcludeGlobs: []string{`**\*.log`},
		},
		Restore: []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/demo/app", Target: app}},
		Secrets: &modules.SecretsDef{Files: []string{filepath.Join(app, "private")}},
	}
	got, staging := legacyResult(t, mod)
	if got.Status != LegacyCaptureStatusCaptured || got.Reason != CaptureReasonUnsafeLocation {
		t.Errorf("result = %+v, want captured with %s", got, CaptureReasonUnsafeLocation)
	}
	want := []string{"app/agent", "app/sub/pipe", "app/to-device", "app/to-pipe", "pipe"}
	if len(got.Warnings) != len(want) {
		t.Fatalf("warnings = %q, want one for each of %q", got.Warnings, want)
	}
	for i, name := range want {
		if !strings.Contains(got.Warnings[i], " "+name+" of Demo") {
			t.Errorf("warning %q, want it to name %s of Demo", got.Warnings[i], name)
		}
	}
	var saved []string
	_ = filepath.Walk(staging, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			saved = append(saved, filepath.Base(path))
		}
		return nil
	})
	if strings.Join(saved, " ") != "settings.json more.json" {
		t.Errorf("the save has %q, want the two files with settings", saved)
	}
	if touched() {
		t.Error("the capture knocked on the socket")
	}
}

// A folder of which the module names the files that travel says nothing about the others.
func TestCaptureDoesNotNameAConnectionThatNoPatternNames(t *testing.T) {
	app := filepath.Join(shortTempDir(t), "app")
	writeSettings(t, app, "settings.json")
	makePipe(t, filepath.Join(app, "pipe"))
	got, _ := legacyResult(t, &modules.Module{ID: "apps.demo",
		Capture: &modules.CaptureDef{Files: []modules.CaptureFile{{Source: app, Dest: "app", IncludeGlobs: []string{"*.json"}}}},
		Restore: []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/demo/app", Target: app}},
	})
	if got.Status != LegacyCaptureStatusCaptured || got.Reason != "" || len(got.Warnings) != 0 {
		t.Errorf("result = %+v, want captured without a word", got)
	}
}

// A connection in the place of settings that a module needs is a failure, as a missing file.
func TestCaptureOfAConnectionAlone(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "pipe")
	makePipe(t, pipe)
	for optional, want := range map[bool]string{true: LegacyCaptureStatusSkipped, false: LegacyCaptureStatusFailed} {
		got, _ := legacyResult(t, &modules.Module{ID: "apps.demo",
			Capture: &modules.CaptureDef{Files: []modules.CaptureFile{{Source: pipe, Dest: "pipe", Optional: optional}}},
			Restore: []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/demo/pipe", Target: pipe}},
		})
		if got.Status != want || got.Reason != CaptureReasonUnsafeLocation || len(got.Paths) != 0 || optional != (len(got.Warnings) == 1) {
			t.Errorf("optional %v: %+v, want %s with %s", optional, got, want, CaptureReasonUnsafeLocation)
		}
	}
}
