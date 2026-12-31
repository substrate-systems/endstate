package packagekit

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/godbus/dbus/v5"
)

const (
	testOwner = ":1.19"
	testPath  = "/test/transaction"
)

func TestResolveUsesExactNamesArchitecturesAndRepositoryIDs(t *testing.T) {
	report, err := collectSignals(t,
		&dbus.Signal{Sender: ":1.20", Path: testPath, Name: transactionInterface + ".Finished", Body: []any{uint32(1), uint32(0)}},
		transactionSignal("Packages", [][]any{
			{uint32(1), "editor;1;arch64;installed", "Editor"},
			{uint32(2), "editor;2;arch64;main", "Editor update"},
			{uint32(2), "viewer;2;arch32;main", "Incompatible architecture"},
			{uint32(2), "TextViewer;2;arch64;main", "Different capitalisation"},
			{uint32(2), "reader-extra;2;arch64;main", "Different name"},
		}),
		transactionSignal("Package", uint32(2), "viewer;2;arch64;main", "Viewer"),
		transactionSignal("Package", uint32(2), "viewer;2;arch64;main", "Viewer repeated"),
		transactionSignal("Package", uint32(2), "browser;2;arch64;main", "Browser"),
		transactionSignal("Package", uint32(2), "browser;2;arch64;other", "Browser from another repository"),
		transactionSignal("Finished", uint32(1), uint32(0)),
	)
	input := []Resolution{
		{Request: Request{Name: "editor", Architecture: "arch64"}, Status: Unknown},
		{Request: Request{Name: "viewer", Architecture: "arch64"}, Status: Unknown},
		{Request: Request{Name: "browser", Architecture: "arch64"}, Status: Unknown},
		{Request: Request{Name: "textviewer", Architecture: "arch64"}, Status: Unknown},
		{Request: Request{Name: "reader", Architecture: "arch64"}, Status: Unknown},
	}
	result, err := resolveResults(input, report.packages, err)
	if err != nil {
		t.Fatal(err)
	}
	want := []Status{Installed, Available, Ambiguous, Missing, Missing}
	for i, resolution := range result {
		if resolution.Status != want[i] {
			t.Errorf("%s status = %s, want %s", resolution.Request.Name, resolution.Status, want[i])
		}
	}
	if len(result[1].Candidates) != 1 || result[1].Candidates[0].ID != "viewer;2;arch64;main" {
		t.Errorf("viewer candidates = %v", result[1].Candidates)
	}
	if len(result[2].Candidates) != 2 {
		t.Errorf("browser candidates = %v", result[2].Candidates)
	}
}

func TestFailedResolveDoesNotPresentAPartialReadAsPresenceOrAbsence(t *testing.T) {
	report, err := collectSignals(t,
		transactionSignal("Package", uint32(1), "editor;1;arch64;installed", "Editor"),
		transactionSignal("ErrorCode", uint32(2), "private repository diagnostic"),
		transactionSignal("Finished", uint32(2), uint32(0)),
	)
	input := []Resolution{
		{Request: Request{Name: "editor", Architecture: "arch64"}, Status: Unknown},
		{Request: Request{Name: "viewer", Architecture: "arch64"}, Status: Unknown},
	}
	result, err := resolveResults(input, report.packages, err)
	if !errors.Is(err, ErrPartial) {
		t.Fatalf("resolve error = %v, want partial", err)
	}
	if result[0].Status != Unknown || result[1].Status != Unknown || len(result[0].Candidates) != 1 {
		t.Fatalf("resolve result = %+v, want unknown statuses and the partial candidate", result)
	}
}

func TestRefreshReturnsTransactionError(t *testing.T) {
	original := refreshCacheTransaction
	t.Cleanup(func() { refreshCacheTransaction = original })
	for name, want := range map[string]error{
		"finished": nil, "refused or failed": ErrPartial, "unsupported": ErrUnsupported,
	} {
		t.Run(name, func(t *testing.T) {
			called := false
			refreshCacheTransaction = func(_ context.Context, method string, args ...any) (transactionReport, error) {
				called = true
				if method != "RefreshCache" || !slices.Equal(args, []any{false}) {
					t.Errorf("transaction %q with arguments %v, want RefreshCache(false)", method, args)
				}
				if want == nil {
					return collectSignals(t, transactionSignal("Finished", uint32(1), uint32(0)))
				}
				code := uint32(2)
				if want == ErrUnsupported {
					code = notSupported
				}
				return collectSignals(t, transactionSignal("ErrorCode", code, "refresh failed"),
					transactionSignal("Finished", uint32(2), uint32(0)))
			}
			if err := Refresh(t.Context()); !errors.Is(err, want) || !called {
				t.Errorf("refresh called = %t, error = %v, want a call and %v", called, err, want)
			}
		})
	}
}

func TestPackageStateWithUpdateSeverity(t *testing.T) {
	const id = "orbit-quill;3^post;arch64;plume"
	report, err := collectSignals(t,
		transactionSignal("Package", uint32(8<<16|11), id, "Actualización"),
		transactionSignal("Finished", uint32(1), uint32(0)),
	)
	preview, err := previewEffects(report, []string{id}, Install, err)
	if err != nil || len(preview.Effects) != 1 || preview.Effects[0].Action != Update {
		t.Fatalf("preview = %+v, %v, want one update", preview, err)
	}
}

func TestAPTInstallPreviewMatchesPendingMode(t *testing.T) {
	const prefix = "orbit-quill;4:1~rc;arch64;"
	for _, mode := range []string{"+manual:", "+auto:"} {
		id := prefix + mode + "plume"
		report, err := collectSignals(t,
			transactionSignal("Package", uint32(12), id, "安装"),
			transactionSignal("Finished", uint32(1), uint32(0)),
		)
		preview, err := previewEffects(report, []string{prefix + "plume"}, Install, err)
		if err != nil || len(preview.Effects) != 1 || preview.Effects[0].Package.ID != id {
			t.Fatalf("preview = %+v, %v, want install of %q", preview, err, id)
		}
		if _, err := previewEffects(report, []string{prefix + "cloud"}, Install, nil); !errors.Is(err, ErrPartial) {
			t.Errorf("different repository matched %q", id)
		}
	}
}

func TestSimulationReportsDependencyRemovalAndRestart(t *testing.T) {
	const target = "editor;2;arch64;main"
	report, err := collectSignals(t,
		transactionSignal("Package", uint32(12), target, "Editor"),
		transactionSignal("Package", uint32(27), "editor-common;2;any;main", "Shared dependency"),
		transactionSignal("Package", uint32(13), "old-editor;1;arch64;installed", "Old editor"),
		transactionSignal("Package", uint32(11), "editor-runtime;2;arch64;main", "Updated dependency"),
		transactionSignal("Package", uint32(18), target, "Transaction progress"),
		transactionSignal("RequireRestart", uint32(4), target),
		transactionSignal("Finished", uint32(1), uint32(0)),
	)
	preview, err := previewEffects(report, []string{target}, Install, err)
	if err != nil {
		t.Fatal(err)
	}
	var actions []Action
	for _, effect := range preview.Effects {
		actions = append(actions, effect.Action)
	}
	if want := []Action{Install, Update, Install, Remove}; !slices.Equal(actions, want) {
		t.Errorf("actions = %v, want %v", actions, want)
	}
	if len(preview.Restarts) != 1 || preview.Restarts[0].Kind != "system" || preview.Restarts[0].Package.ID != target {
		t.Errorf("restarts = %v", preview.Restarts)
	}
	preview, err = previewEffects(report, []string{"editor;1;arch64;main"}, Install, nil)
	if !errors.Is(err, ErrPartial) || len(preview.Effects) != 4 {
		t.Errorf("preview for changed target = %v, %v, want partial with existing effects", preview, err)
	}
}

func TestRemovalSimulationRequiresAnExactRemoval(t *testing.T) {
	const target = "editor;2;arch64;installed:main"
	report, err := collectSignals(t,
		transactionSignal("Package", uint32(28), target, "Editor"),
		transactionSignal("Package", uint32(13), "editor-addon;1;arch64;installed:main", "Dependent addon"),
		transactionSignal("Package", uint32(11), "editor;2;arch32;installed:main", "Other architecture"),
		transactionSignal("Finished", uint32(1), uint32(0)),
	)
	preview, err := previewEffects(report, []string{target}, Remove, err)
	if err != nil || len(preview.Effects) != 3 {
		t.Fatalf("preview = %v, %v, want the target and both collateral effects", preview, err)
	}
	preview, err = previewEffects(report, []string{"editor;2;arch32;installed:main"}, Remove, nil)
	if !errors.Is(err, ErrPartial) || len(preview.Effects) != 3 {
		t.Errorf("preview = %v, %v, want partial with all reported effects", preview, err)
	}
}

func TestRemovalSimulationRejectsAnAvailablePackage(t *testing.T) {
	pkg, err := parseID("editor;2;arch64;main")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := SimulateRemove(ctx, []Package{pkg}); err == nil || errors.Is(err, context.Canceled) {
		t.Errorf("simulation error = %v, want input rejected before contacting the backend", err)
	}
}

func TestSimulationKeepsEffectsWhenUntrustedOrUnsupported(t *testing.T) {
	const target = "editor;2;arch64;main"
	t.Run("untrusted package", func(t *testing.T) {
		report, err := collectSignals(t,
			transactionSignal("Package", uint32(12), target, "Editor"),
			transactionSignal("Package", uint32(23), "editor-common;2;any;main", "Shared dependency"),
			transactionSignal("Finished", uint32(1), uint32(0)),
		)
		preview, err := previewEffects(report, []string{target}, Install, err)
		if !errors.Is(err, ErrPartial) || len(preview.Effects) != 2 || preview.Effects[0].Action != Untrusted {
			t.Errorf("preview = %v, %v, want partial and untrusted package effect", preview, err)
		}
	})
	t.Run("unsupported simulation", func(t *testing.T) {
		report, err := collectSignals(t,
			transactionSignal("ErrorCode", uint32(3), "Simulation unsupported"),
			transactionSignal("Finished", uint32(2), uint32(0)),
		)
		_, err = previewEffects(report, []string{target}, Install, err)
		if !errors.Is(err, ErrUnsupported) {
			t.Errorf("error = %v, want unsupported", err)
		}
	})
}

func transactionSignal(name string, body ...any) *dbus.Signal {
	return &dbus.Signal{Sender: testOwner, Path: testPath, Name: transactionInterface + "." + name, Body: body}
}

func collectSignals(t *testing.T, events ...*dbus.Signal) (transactionReport, error) {
	t.Helper()
	signals := make(chan *dbus.Signal, len(events))
	for _, signal := range events {
		signals <- signal
	}
	close(signals)
	return collect(t.Context(), signals, testOwner, testPath)
}
