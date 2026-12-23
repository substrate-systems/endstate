// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/realizer/nix"
)

// A machine with no nix executable and no Endstate state must still get the
// honest ordinary-discovery result: a refusal when nothing can be written, and
// the distribution's package list when there is one. The package backend is the
// real Nix backend whose process runner reports the spawn failure a missing
// executable produces.
func TestLinuxCapture_NoNixNoState(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux home, XDG state and PATH lookup of the nix executable")
	}
	for _, test := range []struct {
		name   string
		native []discovery.Adapter
		// wantWritten names the package that must reach sourceInventory.apt; the
		// empty string means the capture must refuse with wantMessage.
		wantWritten string
		wantMessage string
	}{
		{
			name: "installed applications have no reviewed mapping",
			native: []discovery.Adapter{reportingAdapter{id: "debian-explicit", inventory: discovery.AdapterInventory{
				Items: []discovery.InventoryItem{{Source: "debian", Kind: discovery.EvidencePackage, Ref: "unmapped", Explicit: true, UserFacing: true}},
			}}},
			wantWritten: "unmapped",
		},
		{
			name:        "no native source can be read",
			wantMessage: "trustworthy application source",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
			t.Setenv("PATH", t.TempDir()) // no nix on PATH
			// The machine that runs the test can have Nix in its fixed place.
			t.Setenv("ENDSTATE_NIX_BIN", filepath.Join(home, "no-nix"))
			oldGOOS, oldRealizer, oldDiscovery := captureGOOSFn, newRealizerFn, discoverLinuxFn
			t.Cleanup(func() { captureGOOSFn, newRealizerFn, discoverLinuxFn = oldGOOS, oldRealizer, oldDiscovery })
			captureGOOSFn = func() string { return "linux" }
			newRealizerFn = func() (realizer.Realizer, error) {
				return &nix.Backend{
					Profile: filepath.Join(home, ".local", "state", "endstate", "nix-profile"),
					Run: func(...string) ([]byte, []byte, int, error) {
						return nil, nil, -1, &exec.Error{Name: "nix", Err: exec.ErrNotFound}
					},
				}, nil
			}
			discoverLinuxFn = func(ctx context.Context, request discovery.Request, r realizer.Realizer) (discovery.Result, error) {
				adapters := append([]discovery.Adapter{
					discovery.NixUserProfileAdapter{},
					discovery.RealizerInventoryAdapter{Realizer: r},
				}, test.native...)
				return (discovery.Orchestrator{Adapters: adapters}).Discover(ctx, request)
			}

			var stream bytes.Buffer
			restore := events.ActivateDefaultWriter(&stream)
			defer restore()
			out := filepath.Join(t.TempDir(), "capture.endstate")
			withFakeGenerations(nil, errors.New("no Endstate history"), func() {
				emptyCatalog(func() {
					_, captureErr := RunCapture(CaptureFlags{Out: out, Events: "jsonl"})
					if captureErr != nil && captureErr.Code == envelope.ErrRealizerUnavailable {
						t.Fatalf("capture failed only because Nix is absent: %+v", captureErr)
					}
					if test.wantWritten != "" {
						if captureErr != nil {
							t.Fatalf("capture of a package list failed: %+v", captureErr)
						}
						return
					}
					if captureErr == nil {
						t.Fatal("capture with nothing to save succeeded")
					}
					if captureErr.Code != envelope.ErrCaptureFailed || !strings.Contains(captureErr.Message, test.wantMessage) {
						t.Fatalf("capture error = %+v, want CAPTURE_FAILED mentioning %q", captureErr, test.wantMessage)
					}
				})
			})
			if test.wantWritten != "" {
				if _, err := os.Stat(out); err != nil {
					t.Fatalf("capture of a package list wrote no artifact: %v", err)
				}
				var written struct {
					SourceInventory map[string][]string `json:"sourceInventory"`
				}
				if err := json.Unmarshal(readCaptureManifestBytes(t, out), &written); err != nil {
					t.Fatal(err)
				}
				if got := strings.Join(written.SourceInventory["apt"], ","); got != test.wantWritten {
					t.Fatalf("sourceInventory.apt = %q, want %q", got, test.wantWritten)
				}
			} else if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Fatalf("capture with nothing to save wrote an artifact: %v", err)
			}

			states := map[string]discovery.SourceState{}
			decoder := json.NewDecoder(bytes.NewReader(stream.Bytes()))
			for decoder.More() {
				var row discoveryWireEvent
				if err := decoder.Decode(&row); err != nil {
					t.Fatal(err)
				}
				if row.Event == "discovery-source" && row.Source != nil {
					states[row.Source.ID] = row.Source.State
				}
			}
			for _, id := range []string{"nix-user-profile", "endstate-profile"} {
				if states[id] != discovery.SourceNotAvailable {
					t.Fatalf("source %s = %q, want not_available; all sources: %v", id, states[id], states)
				}
			}
		})
	}
}
