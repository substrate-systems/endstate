// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
)

func TestEnumerateWingetSourceSerializesExportBeforeDetails(t *testing.T) {
	origExec, origDetails, origFallback := snapshot.ExecCommandWithFile, wingetDetailsSourceFn, takeSnapshotSourceFn
	t.Cleanup(func() {
		snapshot.ExecCommandWithFile = origExec
		wingetDetailsSourceFn = origDetails
		takeSnapshotSourceFn = origFallback
	})

	exportStarted := make(chan struct{})
	detailsAttempted := make(chan struct{})
	var exporting atomic.Bool
	snapshot.ExecCommandWithFile = func(_ context.Context, outFile string, _ string, _ ...string) (string, error) {
		exporting.Store(true)
		close(exportStarted)
		select {
		case <-detailsAttempted:
		case <-time.After(50 * time.Millisecond):
		}
		err := os.WriteFile(outFile, []byte(`{"Sources":[{"SourceDetails":{"Name":"winget"},"Packages":[{"PackageIdentifier":"Vendor.App","Version":"1.0"}]}]}`), 0o600)
		exporting.Store(false)
		return "", err
	}
	wingetDetailsSourceFn = func(snapshot.Reader, string) (map[string]snapshot.SnapshotApp, error) {
		<-exportStarted
		close(detailsAttempted)
		if exporting.Load() {
			return nil, errors.New("details overlapped export")
		}
		return map[string]snapshot.SnapshotApp{
			"vendor.app": {
				Name:                       "Vendor App",
				InventoryLocalIdentifiers:  []string{`ARP\Machine\X64\Vendor App`},
				InventoryRelationshipKnown: true,
			},
		}, nil
	}
	takeSnapshotSourceFn = func(snapshot.Reader, string) ([]snapshot.SnapshotApp, error) { return nil, nil }

	packages, err := sourceWingetCaptureEnumerator{excludeStore: true}.EnumerateInstalled()
	if err != nil {
		t.Fatal(err)
	}
	if len(packages) != 1 || !packages[0].InventoryRelationshipKnown || len(packages[0].InventoryLocalIdentifiers) != 1 {
		t.Fatalf("packages = %+v, want authoritative details after export completes", packages)
	}
}

// The details and the names come after the list, and the list counts without them. The details have the names
// too, so a second reading of names is only for a package without them. A reading that failed is
// tried once more, and one that ran out of time is not.
func TestTheListCountsWithoutNamesAndDetails(t *testing.T) {
	list, names, details, delay := wingetExportSourceFn, takeSnapshotSourceFn, wingetDetailsSourceFn, snapshotRetryDelay
	t.Cleanup(func() {
		wingetExportSourceFn, takeSnapshotSourceFn, wingetDetailsSourceFn, snapshotRetryDelay = list, names, details, delay
	})
	snapshotRetryDelay = 0
	failed, late := errors.New("exit status 1"), fmt.Errorf("winget show: %w", context.DeadlineExceeded)
	for _, tc := range []struct {
		names, details []error // of each attempt
		cut            bool    // Winget cut the name
		want           string  // name, and whether its uninstall entries are known
		calls          [2]int
	}{
		{[]error{nil}, []error{nil}, false, "Example Editor 2.0 true", [2]int{0, 1}},
		{[]error{failed, nil}, []error{failed, nil}, false, "Example Editor 2.0 true", [2]int{0, 2}},
		{[]error{failed, nil}, []error{failed, failed}, false, "Editor 2.0 false", [2]int{2, 2}},
		{[]error{failed, failed}, []error{failed, failed}, false, " 2.0 false", [2]int{2, 2}},
		{[]error{late}, []error{late}, false, " 2.0 false", [2]int{1, 1}},
		{[]error{nil}, []error{fmt.Errorf("an older Winget: %w", snapshot.ErrNoDetails)}, false, "Editor 2.0 false", [2]int{1, 1}},
		{[]error{nil}, []error{late}, true, " 2.0 false", [2]int{1, 1}},
	} {
		var calls [2]int
		next := func(which int, errs []error) error {
			calls[which]++
			return errs[min(calls[which], len(errs))-1]
		}
		wingetExportSourceFn = func(snapshot.Reader, string) ([]snapshot.SnapshotApp, error) {
			return []snapshot.SnapshotApp{{ID: "Example.Editor", Version: "2.0"}}, nil
		}
		takeSnapshotSourceFn = func(snapshot.Reader, string) ([]snapshot.SnapshotApp, error) {
			if err := next(0, tc.names); err != nil {
				return nil, err
			}
			name := "Editor"
			if tc.cut {
				name = "Edi…"
			}
			return []snapshot.SnapshotApp{{ID: "example.editor", Name: name, Version: "1.9"}}, nil
		}
		wingetDetailsSourceFn = func(snapshot.Reader, string) (map[string]snapshot.SnapshotApp, error) {
			if err := next(1, tc.details); err != nil {
				return nil, err
			}
			return map[string]snapshot.SnapshotApp{"example.editor": {Name: "Example Editor"}}, nil
		}
		flags := CaptureFlags{sources: captureSources{}, failures: map[string]string{}}
		packages, warnings, err := sourceWingetCaptureEnumerator{excludeStore: true, flags: flags}.EnumerateInstalledWithWarnings()
		if err != nil || len(packages) != 1 || len(warnings) != 0 || flags.sources["winget"] != "succeeded" {
			t.Fatalf("%+v: packages %+v, warnings %+v, sources %v, error %v", tc, packages, warnings, flags.sources, err)
		}
		if got := fmt.Sprintf("%s %s %t", packages[0].DisplayName, packages[0].Version, packages[0].InventoryRelationshipKnown); got != tc.want || calls != tc.calls {
			t.Errorf("names %v, details %v: %q after %v calls, want %q after %v", tc.names, tc.details, got, calls, tc.want, tc.calls)
		}
	}
}

// Winget asks for each package alone, so a capture gives the details a longer time than the list. A
// person waits for a look, so that has no longer one.
func TestTheDetailsHaveALongerTimeInACapture(t *testing.T) {
	left := func(ctx context.Context, cancel context.CancelFunc) time.Duration {
		defer cancel()
		end, limited := ctx.Deadline()
		if !limited {
			t.Fatal("nothing would end the reading")
		}
		return time.Until(end)
	}
	if got := left(CaptureFlags{}.detailsContext()); got <= sourceTimeout {
		t.Errorf("a capture gives the details %v, want more than %v", got, sourceTimeout)
	}
	if got := left(CaptureFlags{looking: true}.detailsContext()); got > sourceTimeout {
		t.Errorf("a look gives the details %v, want at most %v", got, sourceTimeout)
	}
}

// Of the two sources of Winget, only a missing Store is silent.
func TestAMissingCommunitySourceIsNamed(t *testing.T) {
	list := enumerateWingetSourceFn
	t.Cleanup(func() { enumerateWingetSourceFn = list })
	for missing, want := range map[string]string{"winget": "winget_source_unavailable ", "msstore": ""} {
		enumerateWingetSourceFn = func(_ snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
			if source == missing {
				return nil, snapshot.ErrNoSource
			}
			return []driver.InstalledPackage{{Ref: "Vendor.App", Source: source}}, nil
		}
		_, warnings, err := sourceWingetCaptureEnumerator{}.EnumerateInstalledWithWarnings()
		got := ""
		for _, warning := range warnings {
			got += warning.Code + " "
		}
		if err != nil || got != want {
			t.Errorf("without %s: warnings %q, error %v; want %q", missing, got, err, want)
		}
	}
}

func TestEnumerateWingetSourceDoesNotTryAgainAfterItsTime(t *testing.T) {
	orig, origDelay := enumerateWingetSourceFn, snapshotRetryDelay
	t.Cleanup(func() { enumerateWingetSourceFn = orig; snapshotRetryDelay = origDelay })
	snapshotRetryDelay = 0
	ctx, stop := context.WithCancel(context.Background())
	calls := 0
	enumerateWingetSourceFn = func(snapshot.Reader, string) ([]driver.InstalledPackage, error) {
		calls++
		stop()
		return nil, ctx.Err()
	}
	if _, err := enumerateWingetSourceWithRetry(ctx, snapshot.Reader{}, "winget"); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("error %v after %d calls, want the end after one", err, calls)
	}
}

func TestEnumerateWingetSourceKeepsTheBestAttempt(t *testing.T) {
	orig, origDelay := enumerateWingetSourceFn, snapshotRetryDelay
	t.Cleanup(func() { enumerateWingetSourceFn = orig; snapshotRetryDelay = origDelay })
	snapshotRetryDelay = 0
	for name, tc := range map[string]struct {
		counts []int // of the packages of each attempt; the ones below zero end without an error
		want   int
		err    bool
	}{
		"the first":     {[]int{2, 1, 0}, 2, true},
		"the second":    {[]int{1, 3, 2}, 3, true},
		"without error": {[]int{3, -2}, 2, false},
	} {
		calls := 0
		enumerateWingetSourceFn = func(snapshot.Reader, string) ([]driver.InstalledPackage, error) {
			count := tc.counts[calls]
			calls++
			if count < 0 {
				return make([]driver.InstalledPackage, -count), nil
			}
			return make([]driver.InstalledPackage, count), driver.ErrUpdatesUnreachable
		}
		packages, err := enumerateWingetSourceWithRetry(context.Background(), snapshot.Reader{}, "winget")
		if len(packages) != tc.want || (err != nil) != tc.err {
			t.Errorf("%s: %d packages, error %v", name, len(packages), err)
		}
	}
}

// A computer without the Store as a source of Winget is a normal one, so nothing is tried again and no
// save warns about it.
func TestSourceWingetCapture_WithoutTheStore(t *testing.T) {
	orig, origDelay := enumerateWingetSourceFn, snapshotRetryDelay
	t.Cleanup(func() { enumerateWingetSourceFn = orig; snapshotRetryDelay = origDelay })
	snapshotRetryDelay = 0
	for name, tc := range map[string]struct {
		store error
		calls int
	}{
		"no such source": {snapshot.ErrNoSource, 1},
		"no app from it": {nil, 2},
	} {
		calls := 0
		enumerateWingetSourceFn = func(_ snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
			if source == "winget" {
				return []driver.InstalledPackage{{Ref: "Vendor.App", Source: source}}, nil
			}
			if source == "msstore" {
				calls++
			}
			return nil, tc.store
		}
		flags := CaptureFlags{sources: captureSources{}, failures: map[string]string{}}
		packages, warnings, err := (sourceWingetCaptureEnumerator{flags: flags}).EnumerateInstalledWithWarnings()
		if err != nil || len(packages) != 1 || len(warnings) != 0 || calls != tc.calls {
			t.Errorf("%s: %d packages, warnings %+v, error %v, %d calls", name, len(packages), warnings, err, calls)
		}
		if flags.sources["msstore"] != "not_available" || flags.sources["winget"] != "succeeded" {
			t.Errorf("%s: sources %v", name, flags.sources)
		}
	}
}

// Winget can lose a part of a source and give the rest. What is there still belongs into a save, and the
// source does not count as read.
func TestEnumerateWingetSourceKeepsAPartOfTheList(t *testing.T) {
	origExec, origDetails, origDelay := snapshot.ExecCommandWithFile, wingetDetailsSourceFn, snapshotRetryDelay
	t.Cleanup(func() {
		snapshot.ExecCommandWithFile, wingetDetailsSourceFn, snapshotRetryDelay = origExec, origDetails, origDelay
	})
	snapshotRetryDelay = 0
	calls := 0
	snapshot.ExecCommandWithFile = func(_ context.Context, outFile string, _ string, args ...string) (string, error) {
		calls++
		id := "Example.Editor"
		if slices.Contains(args, "msstore") {
			id = "9NBLGGH4NNS1"
		}
		return "Failed when searching source; results will not be included: msstore\n",
			os.WriteFile(outFile, []byte(`{"Sources":[{"Packages":[{"PackageIdentifier":"`+id+`","Version":"1.0"}]}]}`), 0o600)
	}
	wingetDetailsSourceFn = func(snapshot.Reader, string) (map[string]snapshot.SnapshotApp, error) {
		return map[string]snapshot.SnapshotApp{"9nblggh4nns1": {Name: "Example Notes"}, "example.editor": {Name: "Example Editor"}}, nil
	}
	flags := CaptureFlags{sources: captureSources{}, failures: map[string]string{}}
	packages, warnings, err := (sourceWingetCaptureEnumerator{flags: flags}).EnumerateInstalledWithWarnings()
	if err != nil || len(packages) != 2 || packages[0].DisplayName != "Example Notes" {
		t.Errorf("packages = %+v, %v; want the part that Winget gave", packages, err)
	}
	if calls != 1+1+1+wingetSourceRetries || flags.failures["msstore"] != "unreachable" {
		t.Errorf("%d calls, failures %v; want one for both, one for winget, three for msstore, and msstore unreachable", calls, flags.failures)
	}
	if len(warnings) != 1 || warnings[0].Code != "store_source_unavailable" {
		t.Errorf("warnings = %+v", warnings)
	}
}

func TestSourceWingetCaptureSerializesSelectedSources(t *testing.T) {
	orig := enumerateWingetSourceFn
	t.Cleanup(func() { enumerateWingetSourceFn = orig })
	var active atomic.Int32
	var overlapped atomic.Bool
	enumerateWingetSourceFn = func(_ snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
		if active.Add(1) > 1 {
			overlapped.Store(true)
		}
		time.Sleep(20 * time.Millisecond)
		active.Add(-1)
		return []driver.InstalledPackage{{Ref: source + ".App", Source: source}}, nil
	}

	packages, _, err := (sourceWingetCaptureEnumerator{}).EnumerateInstalledWithWarnings()
	if err != nil {
		t.Fatal(err)
	}
	if overlapped.Load() {
		t.Fatal("selected winget sources were enumerated concurrently")
	}
	if len(packages) != 2 {
		t.Fatalf("packages = %+v, want both serialized sources", packages)
	}
}

func TestSourceWingetCapture_DefaultDualSourceAndPartialWarning(t *testing.T) {
	orig, origDelay := enumerateWingetSourceFn, snapshotRetryDelay
	t.Cleanup(func() { enumerateWingetSourceFn = orig; snapshotRetryDelay = origDelay })
	snapshotRetryDelay = 0
	var mu sync.Mutex
	var sources []string
	enumerateWingetSourceFn = func(_ snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
		mu.Lock()
		sources = append(sources, source)
		mu.Unlock()
		if source == "msstore" {
			return nil, errors.New("store disabled by policy")
		}
		return []driver.InstalledPackage{{Ref: "Vendor.App", DisplayName: "App", Source: source}}, nil
	}
	enumerator := sourceWingetCaptureEnumerator{}
	packages, warnings, err := enumerator.EnumerateInstalledWithWarnings()
	if err != nil {
		t.Fatal(err)
	}
	if len(packages) != 1 || packages[0].Source != "winget" {
		t.Fatalf("packages = %+v", packages)
	}
	if len(warnings) != 1 || warnings[0].Code != "store_source_unavailable" || warnings[0].Source != "msstore" {
		t.Fatalf("warnings = %+v", warnings)
	}
	joined := strings.Join(sources, ",")
	if !strings.Contains(joined, "winget") || !strings.Contains(joined, "msstore") {
		t.Fatalf("sources = %v", sources)
	}
}

func TestSourceWingetCapture_ExcludeStoreAvoidsAccess(t *testing.T) {
	orig := enumerateWingetSourceFn
	t.Cleanup(func() { enumerateWingetSourceFn = orig })
	var sources []string
	enumerateWingetSourceFn = func(_ snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
		sources = append(sources, source)
		return []driver.InstalledPackage{{Ref: "Vendor.App", Source: source}}, nil
	}
	enumerator := sourceWingetCaptureEnumerator{excludeStore: true}
	_, _, err := enumerator.EnumerateInstalledWithWarnings()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(sources, ",") != "winget" {
		t.Fatalf("sources = %v, want only winget", sources)
	}
}

func TestSourceWingetCapture_RetriesOnlyWhenAggregateIsEmpty(t *testing.T) {
	orig, origDelay := enumerateWingetSourceFn, snapshotRetryDelay
	t.Cleanup(func() { enumerateWingetSourceFn = orig; snapshotRetryDelay = origDelay })
	snapshotRetryDelay = 0
	calls := map[string]int{}
	var mu sync.Mutex
	enumerateWingetSourceFn = func(_ snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
		mu.Lock()
		calls[source]++
		n := calls[source]
		mu.Unlock()
		if source == "winget" && n == 2 {
			return []driver.InstalledPackage{{Ref: "Vendor.App", Source: source}}, nil
		}
		return []driver.InstalledPackage{}, nil
	}
	packages, warnings, err := (sourceWingetCaptureEnumerator{}).EnumerateInstalledWithWarnings()
	if err != nil || len(packages) != 1 || len(warnings) != 0 {
		t.Fatalf("packages=%+v warnings=%+v err=%v", packages, warnings, err)
	}
	if calls["winget"] != 2 || calls["msstore"] != 2 {
		t.Fatalf("calls = %v, want one retry per selected source", calls)
	}
}

func TestSourceWingetCapture_SuccessfulEmptyStoreHasNoUnavailableWarning(t *testing.T) {
	orig := enumerateWingetSourceFn
	t.Cleanup(func() { enumerateWingetSourceFn = orig })
	enumerateWingetSourceFn = func(_ snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
		if source == "winget" {
			return []driver.InstalledPackage{{Ref: "Vendor.App", Source: source}}, nil
		}
		return []driver.InstalledPackage{}, nil
	}
	_, warnings, err := (sourceWingetCaptureEnumerator{}).EnumerateInstalledWithWarnings()
	if err != nil || len(warnings) != 0 {
		t.Fatalf("warnings=%+v err=%v", warnings, err)
	}
}

func TestSourceWingetCapture_StoreOnlySuccessWarnsCommunityUnavailable(t *testing.T) {
	orig, origDelay := enumerateWingetSourceFn, snapshotRetryDelay
	t.Cleanup(func() { enumerateWingetSourceFn = orig; snapshotRetryDelay = origDelay })
	snapshotRetryDelay = 0
	enumerateWingetSourceFn = func(_ snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
		if source == "winget" {
			return nil, errors.New("community source blocked")
		}
		return []driver.InstalledPackage{{Ref: "9NBLGGH4NNS1", Source: source}}, nil
	}
	packages, warnings, err := (sourceWingetCaptureEnumerator{}).EnumerateInstalledWithWarnings()
	if err != nil || len(packages) != 1 || len(warnings) != 1 || warnings[0].Code != "winget_source_unavailable" || warnings[0].Source != "winget" {
		t.Fatalf("packages=%+v warnings=%+v err=%v", packages, warnings, err)
	}
}

// A transient community-source failure (e.g. exit status 0x8a150001) that
// clears within the retry budget must recover the full community list and emit
// no unavailable warning.
func TestSourceWingetCapture_RetriesTransientCommunityFailureThenSucceeds(t *testing.T) {
	orig, origDelay := enumerateWingetSourceFn, snapshotRetryDelay
	t.Cleanup(func() { enumerateWingetSourceFn = orig; snapshotRetryDelay = origDelay })
	snapshotRetryDelay = 0
	calls := map[string]int{}
	var mu sync.Mutex
	enumerateWingetSourceFn = func(_ snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
		mu.Lock()
		calls[source]++
		n := calls[source]
		mu.Unlock()
		if source == "winget" && n < 3 {
			return nil, errors.New("winget list --source winget failed: exit status 0x8a150001")
		}
		if source == "msstore" {
			return []driver.InstalledPackage{{Ref: "9NBLGGH4NNS1", Source: source}}, nil
		}
		return []driver.InstalledPackage{{Ref: "Vendor.App", Source: source}}, nil
	}
	packages, warnings, err := (sourceWingetCaptureEnumerator{}).EnumerateInstalledWithWarnings()
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings=%+v, want none after transient recovery", warnings)
	}
	var hasCommunity bool
	for _, pkg := range packages {
		if pkg.Ref == "Vendor.App" {
			hasCommunity = true
		}
	}
	if !hasCommunity {
		t.Fatalf("packages=%+v, want community app recovered after retry", packages)
	}
	if calls["winget"] != 3 {
		t.Fatalf("winget calls=%d, want 3 (initial + 2 retries)", calls["winget"])
	}
}

// When every retry attempt fails, the community source is declared unavailable
// exactly once — no duplicate warnings from the extra attempts.
func TestSourceWingetCapture_CommunityUnavailableWarnsOnceAfterExhaustingRetries(t *testing.T) {
	orig, origDelay := enumerateWingetSourceFn, snapshotRetryDelay
	t.Cleanup(func() { enumerateWingetSourceFn = orig; snapshotRetryDelay = origDelay })
	snapshotRetryDelay = 0
	calls := map[string]int{}
	var mu sync.Mutex
	enumerateWingetSourceFn = func(_ snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
		mu.Lock()
		calls[source]++
		mu.Unlock()
		if source == "winget" {
			return nil, errors.New("exit status 0x8a150001")
		}
		return []driver.InstalledPackage{{Ref: "9NBLGGH4NNS1", Source: source}}, nil
	}
	packages, warnings, err := (sourceWingetCaptureEnumerator{}).EnumerateInstalledWithWarnings()
	if err != nil {
		t.Fatal(err)
	}
	if len(packages) != 1 {
		t.Fatalf("packages=%+v, want store-only survivor", packages)
	}
	if len(warnings) != 1 || warnings[0].Code != "winget_source_unavailable" || warnings[0].Source != "winget" {
		t.Fatalf("warnings=%+v, want exactly one winget_source_unavailable", warnings)
	}
	if calls["winget"] != 3 {
		t.Fatalf("winget calls=%d, want 3 (initial + 2 retries) before degrading", calls["winget"])
	}
}

// A missing winget binary is not a transient failure and must never be retried:
// doing so would slow every capture on winget-less machines for no benefit.
func TestSourceWingetCapture_DoesNotRetryWhenWingetMissing(t *testing.T) {
	orig, origDelay := enumerateWingetSourceFn, snapshotRetryDelay
	t.Cleanup(func() { enumerateWingetSourceFn = orig; snapshotRetryDelay = origDelay })
	snapshotRetryDelay = 0
	calls := map[string]int{}
	var mu sync.Mutex
	enumerateWingetSourceFn = func(_ snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
		mu.Lock()
		calls[source]++
		mu.Unlock()
		return nil, &exec.Error{Name: "winget", Err: exec.ErrNotFound}
	}
	_, _, err := (sourceWingetCaptureEnumerator{}).EnumerateInstalledWithWarnings()
	if err == nil {
		t.Fatal("expected error when winget binary is missing")
	}
	// The answer of capture has a code of its own for it.
	if !notInstalled(err) {
		t.Errorf("err = %v does not say that Winget is missing", err)
	}
	if calls["winget"] != 1 || calls["msstore"] != 1 {
		t.Fatalf("calls=%v, want a single attempt per source (no retry on missing binary)", calls)
	}
}

func TestSourceWingetCapture_AllSourcesFailAfterRetry(t *testing.T) {
	orig, origDelay := enumerateWingetSourceFn, snapshotRetryDelay
	t.Cleanup(func() { enumerateWingetSourceFn = orig; snapshotRetryDelay = origDelay })
	snapshotRetryDelay = 0
	calls := 0
	var mu sync.Mutex
	enumerateWingetSourceFn = func(_ snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		return nil, errors.New(source + " failed")
	}
	_, _, err := (sourceWingetCaptureEnumerator{}).EnumerateInstalledWithWarnings()
	// Once for both sources, then each attempted three times (initial + 2 retries) before
	// the aggregate is declared a structured failure.
	if err == nil || calls != 7 {
		t.Fatalf("err=%v calls=%d, want structured failure after per-source retries", err, calls)
	}
}

func TestDedupeWingetSourcePackages_UsesRefSpecificSourcePrecedence(t *testing.T) {
	packages := dedupeWingetSourcePackages([]driver.InstalledPackage{
		{Ref: "9NBLGGH4NNS1", Source: "winget"}, {Ref: "9NBLGGH4NNS1", Source: "msstore"},
		{Ref: "Vendor.App", Source: "msstore"}, {Ref: "Vendor.App", Source: "winget"},
	})
	if len(packages) != 2 {
		t.Fatalf("packages=%+v", packages)
	}
	for _, pkg := range packages {
		if pkg.Ref == "9NBLGGH4NNS1" && pkg.Source != "msstore" {
			t.Fatalf("store ref winner=%+v", pkg)
		}
		if pkg.Ref == "Vendor.App" && pkg.Source != "winget" {
			t.Fatalf("community ref winner=%+v", pkg)
		}
	}
}

// TestCollapseSharedInstallRows catches one installed program that winget
// lists under two sources becoming two manifest entries, which a new PC shows
// and installs twice. Rows that only look alike stay separate.
func TestCollapseSharedInstallRows(t *testing.T) {
	powerToys := func() *manifest.InstallFingerprint {
		return &manifest.InstallFingerprint{Key: "{1EACF27D}", Publisher: "Microsoft Corporation", Version: "0.98.1"}
	}
	tests := []struct {
		name string
		apps []capturedApp
		want []string
	}{
		{
			name: "same fingerprint across sources keeps the community entry",
			apps: []capturedApp{
				{Driver: "winget", Source: "msstore", Refs: map[string]string{"windows": "XP89DCGQ3K6VLD"}, Fingerprint: powerToys()},
				{Refs: map[string]string{"windows": "Microsoft.PowerToys"}, Fingerprint: powerToys()},
			},
			want: []string{"Microsoft.PowerToys"},
		},
		{
			name: "different fingerprint versions stay separate",
			apps: []capturedApp{
				{Refs: map[string]string{"windows": "Microsoft.PowerToys"}, Fingerprint: powerToys()},
				{Driver: "winget", Source: "msstore", Refs: map[string]string{"windows": "XP89DCGQ3K6VLD"},
					Fingerprint: &manifest.InstallFingerprint{Key: "{1EACF27D}", Publisher: "Microsoft Corporation", Version: "0.99.0"}},
			},
			want: []string{"Microsoft.PowerToys", "XP89DCGQ3K6VLD"},
		},
		{
			name: "a fingerprint without a version is never collapsed",
			apps: []capturedApp{
				{Refs: map[string]string{"windows": "Vendor.App"}, Fingerprint: &manifest.InstallFingerprint{Key: "App", Publisher: "Vendor"}},
				{Driver: "winget", Source: "msstore", Refs: map[string]string{"windows": "9NBLGGH4NNS1"}, Fingerprint: &manifest.InstallFingerprint{Key: "App", Publisher: "Vendor"}},
			},
			want: []string{"Vendor.App", "9NBLGGH4NNS1"},
		},
		{
			name: "rows without a fingerprint stay separate",
			apps: []capturedApp{
				{Refs: map[string]string{"windows": "Vendor.App"}},
				{Driver: "winget", Source: "msstore", Refs: map[string]string{"windows": "9NBLGGH4NNS1"}},
			},
			want: []string{"Vendor.App", "9NBLGGH4NNS1"},
		},
		{
			name: "rows from different package managers stay separate",
			apps: []capturedApp{
				{Refs: map[string]string{"windows": "Microsoft.PowerToys"}, Fingerprint: powerToys()},
				{Driver: "chocolatey", Refs: map[string]string{"windows": "powertoys"}, Fingerprint: powerToys()},
			},
			want: []string{"Microsoft.PowerToys", "powertoys"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, app := range collapseSharedInstallRows(tt.apps) {
				got = append(got, app.Refs["windows"])
			}
			if strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Fatalf("kept refs = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPossibleDuplicateWarnings_DifferentRefsAcrossSourcesAreRetained(t *testing.T) {
	// Community + Store are both the winget manager. Two rows for one physical
	// package (differing only by winget source) are the same manager surfacing
	// the app twice, not a cross-manager collision, so no warning fires.
	apps := []capturedApp{
		{Refs: map[string]string{"windows": "Vendor.App"}, Name: "Same Name"},
		{Driver: "winget", Source: "msstore", Refs: map[string]string{"windows": "9NBLGGH4NNS1"}, Name: "Same Name"},
	}
	if warnings := possibleDuplicateWarnings(apps); len(warnings) != 0 {
		t.Fatalf("expected no warning for same-manager rows, got %+v", warnings)
	}
}

func TestPossibleDuplicateWarnings_EnrichedStoreNameDoesNotCollideWithCommunity(t *testing.T) {
	// A single Store-installed app surfaces as two winget rows — the community
	// ref (Microsoft.PowerToys) and the msstore ref (XP89DCGQ3K6VLD) — and
	// enrichStoreDisplayNames rewrites the Store row's raw product ID to the
	// same friendly display name. Both rows share the effective winget manager,
	// so this is one package captured twice, not a genuine duplicate, and must
	// not warn (regression: false positive introduced by v2.27.1 enrichment).
	apps := []capturedApp{
		{Refs: map[string]string{"windows": "Microsoft.PowerToys"}, Name: "PowerToys (Preview) x64"},
		{Driver: "winget", Source: "msstore", Refs: map[string]string{"windows": "XP89DCGQ3K6VLD"}, Name: "PowerToys (Preview) x64"},
	}
	if warnings := possibleDuplicateWarnings(apps); len(warnings) != 0 {
		t.Fatalf("expected no possible_duplicate warning for one Store app across winget sources, got %+v", warnings)
	}
}

func TestPossibleDuplicateWarnings_CrossManagerWarnsWithManagerNames(t *testing.T) {
	// A genuine cross-manager collision: the same display name is captured from
	// two different package managers. Both copies survive to the manifest, so a
	// single warning is emitted naming both managers in friendly language.
	apps := []capturedApp{
		{Refs: map[string]string{"windows": "Vendor.App"}, Name: "Shared Name"},
		{Driver: "chocolatey", Refs: map[string]string{"windows": "shared-app"}, Name: "Shared Name"},
	}
	warnings := possibleDuplicateWarnings(apps)
	if len(warnings) != 1 || warnings[0].Code != "possible_duplicate" {
		t.Fatalf("expected exactly one cross-manager warning, got %+v", warnings)
	}
	msg := warnings[0].Message
	if !strings.Contains(msg, "winget") || !strings.Contains(msg, "chocolatey") {
		t.Fatalf("message should name both managers, got %q", msg)
	}
	if strings.Contains(msg, "package driver") {
		t.Fatalf("message should avoid jargon, got %q", msg)
	}
}

func TestRunCapture_RuntimeFilterAppliesAcrossWingetSources(t *testing.T) {
	origResolve, origRealizer, origGOOS := resolveCaptureEnumeratorFn, newRealizerFn, captureGOOSFn
	t.Cleanup(func() {
		resolveCaptureEnumeratorFn = origResolve
		newRealizerFn = origRealizer
		captureGOOSFn = origGOOS
	})
	newRealizerFn = func() (realizer.Realizer, error) { return nil, ErrNoRealizer }
	captureGOOSFn = func() string { return "windows" }
	resolveCaptureEnumeratorFn = func(string, bool) (driver.InstalledEnumerator, error) {
		return sourceCaptureFixture{packages: []driver.InstalledPackage{
			{Ref: "Microsoft.DotNet.Runtime.8", Source: "winget"},
			{Ref: "Microsoft.DotNet.DesktopRuntime.8", Source: "msstore"},
			{Ref: "9NBLGGH4NNS1", Source: "msstore"},
		}}, nil
	}
	emptyCatalog(func() {
		raw, eerr := RunCapture(CaptureFlags{Out: filepath.Join(t.TempDir(), "runtime.jsonc"), Drivers: []string{"winget"}})
		if eerr != nil {
			t.Fatal(eerr)
		}
		result := raw.(*CaptureResult)
		if result.Counts.FilteredRuntimes != 2 || result.Counts.Included != 1 {
			t.Fatalf("counts=%+v", result.Counts)
		}
	})
}

func TestRunCapture_PreservesStoreSourceAndOmitsStorePin(t *testing.T) {
	withUninstallList(t)
	origResolve := resolveCaptureEnumeratorFn
	origRealizer := newRealizerFn
	origGOOS := captureGOOSFn
	t.Cleanup(func() {
		resolveCaptureEnumeratorFn = origResolve
		newRealizerFn = origRealizer
		captureGOOSFn = origGOOS
	})
	newRealizerFn = func() (realizer.Realizer, error) { return nil, ErrNoRealizer }
	captureGOOSFn = func() string { return "windows" }
	resolveCaptureEnumeratorFn = func(name string, structured bool) (driver.InstalledEnumerator, error) {
		return sourceCaptureFixture{packages: []driver.InstalledPackage{
			{Ref: "Vendor.App", DisplayName: "Community", Version: "1.2.3", Source: "winget", InventoryRelationshipKnown: true},
			{Ref: "9NBLGGH4NNS1", DisplayName: "Store App", Version: "9.9.9", Source: "msstore", InventoryRelationshipKnown: true},
		}}, nil
	}
	out := filepath.Join(t.TempDir(), "capture.jsonc")
	emptyCatalog(func() {
		raw, eerr := RunCapture(CaptureFlags{Out: out, Pin: true, Drivers: []string{"winget"}})
		if eerr != nil {
			t.Fatalf("capture: %+v", eerr)
		}
		res := raw.(*CaptureResult)
		if len(res.Warnings) != 1 || res.Warnings[0].Code != "store_version_unpinned" || res.Warnings[0].Source != "msstore" {
			t.Fatalf("warnings = %+v", res.Warnings)
		}
		data := readCaptureManifestBytes(t, out)
		text := string(data)
		if !strings.Contains(text, `"source": "msstore"`) || strings.Contains(text, `"version": "9.9.9"`) || !strings.Contains(text, `"version": "1.2.3"`) {
			t.Fatalf("manifest = %s", text)
		}
	})
}

func TestRunCapture_UpdatePinClearsExistingStoreVersion(t *testing.T) {
	origResolve, origRealizer, origGOOS := resolveCaptureEnumeratorFn, newRealizerFn, captureGOOSFn
	t.Cleanup(func() {
		resolveCaptureEnumeratorFn = origResolve
		newRealizerFn = origRealizer
		captureGOOSFn = origGOOS
	})
	newRealizerFn = func() (realizer.Realizer, error) { return nil, ErrNoRealizer }
	captureGOOSFn = func() string { return "windows" }
	resolveCaptureEnumeratorFn = func(string, bool) (driver.InstalledEnumerator, error) {
		return sourceCaptureFixture{packages: []driver.InstalledPackage{{
			Ref: "Vendor.StoreAlias", DisplayName: "Store App", Version: "9.9.9", Source: "msstore",
		}}}, nil
	}

	dir := t.TempDir()
	existingPath := filepath.Join(dir, "existing.jsonc")
	if err := os.WriteFile(existingPath, []byte(`{
  "version": 1,
  "apps": [{
    "id": "store-app",
    "driver": "winget",
    "source": "msstore",
    "version": "1.2.3",
    "refs": {"windows": "Vendor.StoreAlias"}
  }]
}`), 0644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "capture.jsonc")
	emptyCatalog(func() {
		_, eerr := RunCapture(CaptureFlags{
			Out: out, Manifest: existingPath, Update: true, Pin: true, Drivers: []string{"winget"},
		})
		if eerr != nil {
			t.Fatalf("capture: %+v", eerr)
		}
	})

	version, found := manifestAppVersion(readManifestApps(t, out), "Vendor.StoreAlias")
	if !found {
		t.Fatal("expected Store app in merged manifest")
	}
	if version != "" {
		t.Fatalf("Store version = %q, want omitted under --update --pin", version)
	}
}

func TestRunCapture_StoreItemEventUsesWingetDriverAndCanonicalStatus(t *testing.T) {
	origResolve, origRealizer, origGOOS := resolveCaptureEnumeratorFn, newRealizerFn, captureGOOSFn
	t.Cleanup(func() {
		resolveCaptureEnumeratorFn = origResolve
		newRealizerFn = origRealizer
		captureGOOSFn = origGOOS
	})
	newRealizerFn = func() (realizer.Realizer, error) { return nil, ErrNoRealizer }
	captureGOOSFn = func() string { return "windows" }
	resolveCaptureEnumeratorFn = func(string, bool) (driver.InstalledEnumerator, error) {
		return sourceCaptureFixture{packages: []driver.InstalledPackage{{
			Ref: "9NBLGGH4NNS1", DisplayName: "Store App", Source: "msstore",
		}}}, nil
	}

	stderr := captureStderr(t, func() {
		emptyCatalog(func() {
			_, eerr := RunCapture(CaptureFlags{
				Out: filepath.Join(t.TempDir(), "capture.jsonc"), Drivers: []string{"winget"}, Events: "jsonl",
			})
			if eerr != nil {
				t.Fatalf("capture: %+v", eerr)
			}
		})
	})

	for _, line := range strings.Split(strings.TrimSpace(stderr), "\n") {
		var event map[string]interface{}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("decode event: %v\n%s", err, line)
		}
		if event["event"] != "item" || event["id"] != "9NBLGGH4NNS1" {
			continue
		}
		if event["driver"] != "winget" || event["status"] != "present" || event["reason"] != "detected" {
			t.Fatalf("Store item event = %+v, want winget present/detected", event)
		}
		return
	}
	t.Fatalf("Store item event missing from stream:\n%s", stderr)
}

type sourceCaptureFixture struct{ packages []driver.InstalledPackage }

func (s sourceCaptureFixture) EnumerateInstalled() ([]driver.InstalledPackage, error) {
	return s.packages, nil
}
