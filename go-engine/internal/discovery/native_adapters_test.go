// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package discovery

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

func TestRPMAdapterUsesUserInstalledLedgerAndDNFFallback(t *testing.T) {
	runner := &fixtureRunner{outputs: map[string][]byte{
		"dnf": []byte("ripgrep\t14.1.1-2.fc42\tx86_64\nfd-find\t10.2.0-1.fc42\tx86_64\nripgrep\t14.1.1-2.fc42\ti686\n"),
	}, errors: map[string]error{"dnf5": ErrNotAvailable}}
	inventory, err := (RPMAdapter{Runner: runner}).Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []InventoryItem{
		{Source: "rpm", Kind: EvidencePackage, Ref: "fd-find", DisplayName: "fd-find", Version: "10.2.0-1.fc42", Explicit: true},
		{Source: "rpm", Kind: EvidencePackage, Ref: "ripgrep", DisplayName: "ripgrep", Version: "14.1.1-2.fc42", Explicit: true},
	}
	if !reflect.DeepEqual(inventory.Items, want) || inventory.Ignored != 1 {
		t.Fatalf("inventory = %#v ignored=%d, want %#v ignored=1", inventory.Items, inventory.Ignored, want)
	}
	if len(runner.commands) != 2 || runner.commands[0].Path != "dnf5" || runner.commands[1].Path != "dnf" {
		t.Fatalf("fallback commands = %+v", runner.commands)
	}
}

// This catches a query format whose separators only one DNF generation expands:
// dnf5 before 5.4.9 expands \n but prints \t literally, and dnf4 also ends each row itself.
func TestRPMQueryFormatParsesWithBothDNFGenerations(t *testing.T) {
	for _, test := range []struct {
		name, path, option string
		escapes            *strings.Replacer
		rowEnd             string
	}{
		{name: "dnf5", path: "dnf5", option: "--queryformat=", escapes: strings.NewReplacer(`\n`, "\n")},
		{name: "dnf4", path: "dnf", option: "--qf=", escapes: strings.NewReplacer(`\n`, "\n", `\t`, "\t"), rowEnd: "\n"},
		{name: "dnf5 as dnf", path: "dnf", option: "--qf=", escapes: strings.NewReplacer(`\n`, "\n")},
	} {
		t.Run(test.name, func(t *testing.T) {
			runner := &dnfFormatRunner{path: test.path, option: test.option, escapes: test.escapes, rowEnd: test.rowEnd}
			inventory, err := (RPMAdapter{Runner: runner}).Inventory(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			want := []InventoryItem{
				{Source: "rpm", Kind: EvidencePackage, Ref: "fd-find", DisplayName: "fd-find", Version: "10.2.0-1.fc45", Explicit: true},
				{Source: "rpm", Kind: EvidencePackage, Ref: "ripgrep", DisplayName: "ripgrep", Version: "14.1.1-2.fc45", Explicit: true},
			}
			if !reflect.DeepEqual(inventory.Items, want) || inventory.Ignored != 0 {
				t.Fatalf("inventory = %#v ignored=%d, want %#v ignored=0", inventory.Items, inventory.Ignored, want)
			}
		})
	}
}

func TestRPMAdapterUnavailableOnlyWhenNoSafeLedgerExists(t *testing.T) {
	runner := &fixtureRunner{outputs: map[string][]byte{}, errors: map[string]error{"dnf5": ErrNotAvailable, "dnf": ErrNotAvailable}}
	_, err := (RPMAdapter{Runner: runner}).Inventory(context.Background())
	if !errors.Is(err, ErrNotAvailable) {
		t.Fatalf("error = %v, want ErrNotAvailable", err)
	}
}

func TestRPMAdapterReportsFailureAfterBoundedFallback(t *testing.T) {
	runner := &fixtureRunner{errors: map[string]error{
		"dnf5": &CommandError{Path: "dnf5", ExitCode: 1},
		"dnf":  &CommandError{Path: "dnf", ExitCode: 1},
	}}
	_, err := (RPMAdapter{Runner: runner}).Inventory(context.Background())
	if err == nil || errors.Is(err, ErrNotAvailable) {
		t.Fatalf("failed inventory was reported as empty or unavailable: %v", err)
	}
	if len(runner.commands) != 2 {
		t.Fatalf("inventory exceeded its two available queries: %+v", runner.commands)
	}
}

// This catches fallback attempts disappearing from both successful and failed source reports.
func TestRPMSourceReportsBoundedFallbackAttempts(t *testing.T) {
	for _, test := range []struct {
		name    string
		results []sequenceResult
		state   SourceState
		retries int
		queries int
	}{
		{name: "first success", results: []sequenceResult{{output: []byte("ripgrep\t14\tx86_64\n")}}, state: SourceSucceeded, queries: 1},
		{name: "absent then success", results: []sequenceResult{{err: ErrNotAvailable}, {output: []byte("ripgrep\t14\tx86_64\n")}}, state: SourceSucceeded, retries: 1, queries: 2},
		{name: "failed then success", results: []sequenceResult{{err: &CommandError{Path: "dnf5", ExitCode: 1}}, {output: []byte("ripgrep\t14\tx86_64\n")}}, state: SourceSucceeded, retries: 1, queries: 2},
		{name: "exhausted", results: []sequenceResult{{err: &CommandError{Path: "dnf5", ExitCode: 1}}, {err: &CommandError{Path: "dnf", ExitCode: 2}}}, state: SourceFailed, retries: 1, queries: 2},
		{name: "both unavailable", results: []sequenceResult{{err: ErrNotAvailable}, {err: ErrNotAvailable}}, state: SourceNotAvailable, retries: 1, queries: 2},
		{name: "output bound", results: []sequenceResult{{err: &OutputLimitError{Path: "dnf5", Limit: MaxCommandOutputBytes}}}, state: SourceFailed, queries: 1},
		{name: "malformed", results: []sequenceResult{{output: []byte("malformed\n")}}, state: SourceFailed, queries: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			runner := &sequenceRunner{results: test.results}
			result, err := (Orchestrator{Adapters: []Adapter{RPMAdapter{Runner: runner}}}).Discover(context.Background(), Request{})
			if (err != nil) != (test.state != SourceSucceeded) {
				t.Fatalf("source state %s: error=%v", test.state, err)
			}
			if len(result.Sources) != 1 || result.Sources[0].State != test.state || result.Sources[0].Retries != test.retries {
				t.Errorf("source report = %+v, want state=%s retries=%d", result.Sources, test.state, test.retries)
			}
			want := []Command{
				{Path: "dnf5", Args: []string{"--disable-repo=*", "repoquery", "--userinstalled", "--queryformat=%{name}\t%{evr}\t%{arch}\n"}, MaxOutputBytes: MaxCommandOutputBytes, NamesErrors: true},
				{Path: "dnf", Args: []string{"--disablerepo=*", "repoquery", "--userinstalled", "--qf=%{name}\t%{evr}\t%{arch}\n"}, MaxOutputBytes: MaxCommandOutputBytes, NamesErrors: true},
			}
			if !reflect.DeepEqual(runner.commands, want[:test.queries]) {
				t.Fatalf("query sequence = %+v, want %+v", runner.commands, want[:test.queries])
			}
		})
	}
}

func TestRPMCancellationStopsBeforeFallback(t *testing.T) {
	for _, canceled := range []error{context.Canceled, context.DeadlineExceeded} {
		runner := &sequenceRunner{results: []sequenceResult{{err: canceled}, {}}}
		inventory, err := (RPMAdapter{Runner: runner}).Inventory(context.Background())
		if !errors.Is(err, canceled) || len(runner.commands) != 1 || inventory.Retries != 0 || len(inventory.Items) != 0 {
			t.Fatalf("cancellation tried another query or returned inventory: commands=%+v inventory=%+v err=%v", runner.commands, inventory, err)
		}
	}
}

func TestArchAdapterDiscoversExplicitPackages(t *testing.T) {
	runner := &fixtureRunner{outputs: map[string][]byte{
		"pacman": []byte("ripgrep 14.1.1-1\nfd 10.2.0-1\n"),
	}, errors: map[string]error{}}
	inventory, err := (ArchAdapter{Runner: runner}).Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []InventoryItem{
		{Source: "arch", Kind: EvidencePackage, Ref: "fd", DisplayName: "fd", Version: "10.2.0-1", Explicit: true},
		{Source: "arch", Kind: EvidencePackage, Ref: "ripgrep", DisplayName: "ripgrep", Version: "14.1.1-1", Explicit: true},
	}
	if !reflect.DeepEqual(inventory.Items, want) {
		t.Fatalf("items = %#v, want %#v", inventory.Items, want)
	}
}

func TestFlatpakAdapterFiltersAndCountsRuntimes(t *testing.T) {
	runnerWithSequence := &sequenceRunner{results: []sequenceResult{
		{output: []byte("org.mozilla.firefox\t142.0\ncom.visualstudio.code\t1.103\n")},
		{output: []byte("org.freedesktop.Platform\norg.gnome.Platform\n")},
	}}
	inventory, err := (FlatpakAdapter{Runner: runnerWithSequence}).Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if inventory.Ignored != 2 || len(inventory.Items) != 2 {
		t.Fatalf("inventory = %#v ignored=%d", inventory.Items, inventory.Ignored)
	}
	if inventory.Items[0].Ref != "com.visualstudio.code" || inventory.Items[1].Ref != "org.mozilla.firefox" {
		t.Fatalf("items not stable: %#v", inventory.Items)
	}
	if len(runnerWithSequence.commands) != 2 || !reflect.DeepEqual(runnerWithSequence.commands[0].Args, []string{"list", "--app", "--columns=application,version,installation"}) || !reflect.DeepEqual(runnerWithSequence.commands[1].Args, []string{"list", "--runtime", "--columns=application"}) {
		t.Fatalf("commands = %+v", runnerWithSequence.commands)
	}
}

// Flatpak drops an empty last column, so an app without a version can be one field.
func TestFlatpakApplicationWithoutAVersionKeepsTheOtherApplications(t *testing.T) {
	for name, output := range map[string]string{
		"version is the last column":      "org.example.NoVersion\norg.example.One\t3.1\n",
		"installation is the last column": "org.example.NoVersion\t\tsystem\norg.example.One\t3.1\tuser\n",
	} {
		t.Run(name, func(t *testing.T) {
			items, err := parseFlatpakApplications([]byte(output))
			if err != nil {
				t.Fatal(err)
			}
			if len(items) != 2 || items[0].Ref != "org.example.NoVersion" || items[0].Version != "" || items[1].Ref != "org.example.One" || items[1].Version != "3.1" {
				t.Fatalf("items = %+v", items)
			}
		})
	}
}

// The save reads the same applications through the Flatpak driver. Both must
// name the version of the user's copy, whatever order Flatpak prints.
func TestFlatpakDiscoveryPrefersTheUsersCopy(t *testing.T) {
	const system, user = "org.example.Both\t1.0\tsystem\n", "org.example.Both\t2.0\tuser\n"
	for name, test := range map[string]struct{ output, want string }{
		"system first":            {system + user, "2.0"},
		"user first":              {user + system, "2.0"},
		"user without a version":  {system + "org.example.Both\t\tuser\n", ""},
		"two system-wide copies":  {system + "org.example.Both\t3.0\textra\n", "1.0"},
		"two copies for the user": {user + "org.example.Both\t3.0\tuser\n", "2.0"},
	} {
		t.Run(name, func(t *testing.T) {
			items, err := parseFlatpakApplications([]byte(test.output))
			if err != nil {
				t.Fatal(err)
			}
			if len(items) != 1 || items[0].Version != test.want {
				t.Fatalf("items = %+v, want one at version %q", items, test.want)
			}
		})
	}
}

// A computer with one of these package managers has packages. One that cannot open its data can answer
// with nothing and exit code 0, and every app of a save would then be gone.
func TestAListWithoutAPackageIsNoAnswer(t *testing.T) {
	const one = "ripgrep\t14.1.0-1\tii \tno\toptional\tutils\n"
	for name, test := range map[string]struct {
		adapter func(CommandRunner) Adapter
		outputs map[string][]byte
	}{
		"dnf":           {func(r CommandRunner) Adapter { return RPMAdapter{Runner: r} }, nil},
		"apt":           {func(r CommandRunner) Adapter { return DebianAdapter{Runner: r} }, map[string][]byte{"dpkg-query": []byte(one)}},
		"apt with dpkg": {func(r CommandRunner) Adapter { return DebianAdapter{Runner: r} }, map[string][]byte{"apt-mark": []byte("ripgrep\n")}},
		"pacman":        {func(r CommandRunner) Adapter { return ArchAdapter{Runner: r} }, map[string][]byte{"pacman": []byte("\n")}},
	} {
		t.Run(name, func(t *testing.T) {
			adapter := test.adapter(&fixtureRunner{outputs: test.outputs})
			result, err := (Orchestrator{Adapters: []Adapter{adapter}}).Discover(context.Background(), Request{})
			if err == nil || len(result.Sources) != 1 || result.Sources[0].State != SourceFailed {
				t.Fatalf("source = %+v, error %v", result.Sources, err)
			}
			if got := result.Sources[0].Diagnostic; got == nil || got.Code != "empty_list" {
				t.Errorf("diagnostic = %+v", got)
			}
		})
	}
	// Every package of this computer belongs to the system. That is an answer.
	runner := &fixtureRunner{outputs: map[string][]byte{"apt-mark": []byte("base\n"), "dpkg-query": []byte("base\t1\tii \tyes\trequired\tadmin\n")}}
	if inventory, err := (DebianAdapter{Runner: runner}).Inventory(context.Background()); err != nil || len(inventory.Items) != 0 || inventory.Ignored != 1 {
		t.Errorf("inventory = %+v, error %v", inventory, err)
	}
}

// Flatpak writes no column for a version that an app does not have.
func TestAFlatpakAppWithoutAVersion(t *testing.T) {
	runner := &sequenceRunner{results: []sequenceResult{{output: []byte("org.example.Notes\norg.example.Paint\t2.1\norg.example.Tool\t\n")}, {}}}
	inventory, err := (FlatpakAdapter{Runner: runner}).Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, item := range inventory.Items {
		got = append(got, item.Ref+" "+item.Version)
	}
	if want := []string{"org.example.Notes ", "org.example.Paint 2.1", "org.example.Tool "}; !reflect.DeepEqual(got, want) {
		t.Errorf("apps = %q, want %q", got, want)
	}
}

func TestNativeAdaptersRejectMalformedRows(t *testing.T) {
	if _, _, err := parseRPMExplicit([]byte("bad row\n")); err == nil {
		t.Fatal("RPM parser accepted malformed output")
	}
	if _, err := parseArchExplicit([]byte("bad row with spaces\n")); err == nil {
		t.Fatal("Arch parser accepted malformed output")
	}
	for _, row := range []string{"not-an-app\t1\n", "not-an-app\n", "\t1.0\tuser\n", "org.example.App\t1.0\tuser\textra\n"} {
		if _, err := parseFlatpakApplications([]byte(row)); err == nil {
			t.Fatalf("Flatpak parser accepted malformed output %q", row)
		}
	}
}

// dnfFormatRunner renders the requested query format as one DNF generation does.
type dnfFormatRunner struct {
	path, option string
	escapes      *strings.Replacer
	rowEnd       string
}

func (runner *dnfFormatRunner) Run(_ context.Context, command Command) ([]byte, error) {
	if command.Path != runner.path {
		return nil, ErrNotAvailable
	}
	format, ok := strings.CutPrefix(command.Args[len(command.Args)-1], runner.option)
	if !ok {
		return nil, errors.New("query has no format option")
	}
	var output strings.Builder
	for _, row := range [][3]string{{"ripgrep", "14.1.1-2.fc45", "x86_64"}, {"fd-find", "10.2.0-1.fc45", "x86_64"}} {
		tags := strings.NewReplacer("%{name}", row[0], "%{evr}", row[1], "%{arch}", row[2])
		output.WriteString(tags.Replace(runner.escapes.Replace(format)) + runner.rowEnd)
	}
	return []byte(output.String()), nil
}

type sequenceResult struct {
	output []byte
	err    error
}

type sequenceRunner struct {
	results  []sequenceResult
	commands []Command
}

func (runner *sequenceRunner) Run(_ context.Context, command Command) ([]byte, error) {
	runner.commands = append(runner.commands, command)
	if len(runner.results) == 0 {
		return nil, errors.New("unexpected command")
	}
	result := runner.results[0]
	runner.results = runner.results[1:]
	return result.output, result.err
}

// slowProfile is a package profile that ends only with its time.
type slowProfile struct{ realizer.Realizer }

func (slowProfile) Current() (realizer.Set, error) { return realizer.Set{}, nil }

func (slowProfile) CurrentWithin(ctx context.Context) (realizer.Set, error) {
	<-ctx.Done()
	return realizer.Set{}, ctx.Err()
}

func TestTheProfileOfEndstateHasTheLimitOfASource(t *testing.T) {
	ctx, stop := context.WithTimeout(context.Background(), time.Millisecond)
	defer stop()
	if _, err := (RealizerInventoryAdapter{Realizer: slowProfile{}}).Inventory(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want the end of the time", err)
	}
}

// A package manager can skip a damaged record, say so and succeed. What it gave is right, and the
// source does not count as read.
func TestAListWithADamagedRecordIsReadInPart(t *testing.T) {
	list := func(text string) CommandRunner {
		return &sequenceRunner{results: []sequenceResult{{output: []byte(text), err: ErrIncomplete}}}
	}
	for _, adapter := range []Adapter{
		RPMAdapter{Runner: list("ripgrep\t14.1-1\tx86_64\n")},
		ZypperAdapter{Runner: list("S  | Repository | Name | Version | Arch\n---+---+---+---+---\ni+ | @System | ripgrep | 14.1-1 | x86_64\n")},
		ArchAdapter{Runner: list("ripgrep 14.1-1\n")},
	} {
		result, err := Orchestrator{Adapters: []Adapter{adapter}, Catalog: testPackageCatalog(t)}.Discover(context.Background(), Request{})
		if err != nil || len(result.Sources) != 1 || len(result.Unresolved) != 1 || len(result.Warnings) != 1 {
			t.Fatalf("%s: %+v, %v", adapter.ID(), result, err)
		}
		if source := result.Sources[0]; source.State != SourceFailed || source.Diagnostic == nil || source.Discovered != 1 {
			t.Errorf("%s: %+v", adapter.ID(), source)
		}
	}
}
