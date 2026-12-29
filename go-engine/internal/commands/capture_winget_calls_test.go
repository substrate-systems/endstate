// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
	"github.com/Artexis10/endstate/go-engine/internal/wingettable/tabletest"
)

type wingetEnded int

func (e wingetEnded) Error() string { return "winget ended" }
func (e wingetEnded) ExitCode() int { return int(int32(uint32(e))) }

// ownWingetSources is what winget source export prints on a new computer.
const ownWingetSources = `{"Explicit":false,"Name":"msstore"}
{"Explicit":false,"Name":"winget"}
{"Explicit":true,"Name":"winget-font"}
`

// withWingetAnswers answers each call of a capture by its kind, "export", "details" or "names", and by its source, which
// is "both" for a call that names none.
func withWingetAnswers(t *testing.T, answer func(kind, source string, attempt int) (out string, err error)) *[]string {
	t.Helper()
	list, file, delay := snapshot.ExecCommand, snapshot.ExecCommandWithFile, snapshotRetryDelay
	export, names, details := wingetExportSourceFn, takeSnapshotSourceFn, wingetDetailsSourceFn
	t.Cleanup(func() {
		snapshot.ExecCommand, snapshot.ExecCommandWithFile, snapshotRetryDelay = list, file, delay
		wingetExportSourceFn, takeSnapshotSourceFn, wingetDetailsSourceFn = export, names, details
	})
	snapshotRetryDelay = 0
	wingetExportSourceFn, takeSnapshotSourceFn, wingetDetailsSourceFn = snapshot.Reader.Export, snapshot.Reader.Installed, snapshot.Reader.Details
	calls, count := &[]string{}, map[string]int{}
	ask := func(kind string, args []string) (string, error) {
		source := "both"
		if at := slices.Index(args, "--source"); at >= 0 {
			source = args[at+1]
		}
		*calls = append(*calls, kind+" "+source)
		count[kind+source]++
		return answer(kind, source, count[kind+source])
	}
	snapshot.ExecCommandWithFile = func(_ context.Context, path, _ string, args ...string) (string, error) {
		out, err := ask("export", args)
		if err != nil {
			return "", err
		}
		return "", os.WriteFile(path, []byte(out), 0o600)
	}
	snapshot.ExecCommand = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if args[0] == "source" {
			return []byte(ownWingetSources), nil
		}
		kind := "names"
		if slices.Contains(args, "--details") {
			kind = "details"
		}
		out, err := ask(kind, args)
		return []byte(out), err
	}
	return calls
}

// Winget writes its errors to stdout, so only the exit code tells an error from an answer. The details have
// the names, so a capture asks for names only without them.
func TestHowOftenACaptureAsksWinget(t *testing.T) {
	exported := map[string]string{
		"both": `{"Sources":[{"SourceDetails":{"Name":"winget"},"Packages":[{"PackageIdentifier":"Example.Notes","Version":"2.5"}]},
			{"SourceDetails":{"Name":"msstore"},"Packages":[{"PackageIdentifier":"9NBLGGH4NNS1","Version":"3.1"}]}]}`,
		"winget":  `{"Sources":[{"Packages":[{"PackageIdentifier":"Example.Notes","Version":"2.5"}]}]}`,
		"msstore": `{"Sources":[{"Packages":[{"PackageIdentifier":"9NBLGGH4NNS1","Version":"3.1"}]}]}`,
	}
	refs := map[string][]string{"winget": {"Example Notes", "Example.Notes", "2.5", "", ""}, "msstore": {"Example Paint", "9NBLGGH4NNS1", "3.1", "", ""}}
	good := func(kind, source string) string {
		switch kind {
		case "export":
			return exported[source]
		case "details":
			return refs[source][0] + " [" + refs[source][1] + "]\nVersion: " + refs[source][2] + "\n"
		}
		return tabletest.Table(tabletest.English, refs[source])
	}
	for name, tc := range map[string]struct {
		answer func(kind, source string, attempt int) (string, error)
		calls  string
		names  string
	}{
		"all is well": {func(kind, source string, _ int) (string, error) { return good(kind, source), nil },
			"export both, details winget, details msstore", "Example Notes, Example Paint"},
		"an older Winget": {func(kind, source string, _ int) (string, error) {
			if kind == "details" {
				return "Argument name was not recognized for the current command: '--details'\n", wingetEnded(0x8A150002)
			}
			return good(kind, source), nil
		}, "export both, details winget, names winget, details msstore, names msstore", "Example Notes, Example Paint"},
		"the first details fail": {func(kind, source string, attempt int) (string, error) {
			if kind == "details" && attempt == 1 {
				return "An unexpected error occurred while executing the command:\n", wingetEnded(15)
			}
			return good(kind, source), nil
		}, "export both, details winget, details winget, details msstore, details msstore", "Example Notes, Example Paint"},
		"the first names fail": {func(kind, source string, attempt int) (string, error) {
			if kind == "details" || attempt == 1 && kind == "names" {
				return "An unexpected error occurred while executing the command:\n", wingetEnded(15)
			}
			return good(kind, source), nil
		}, "export both, details winget, details winget, names winget, names winget, details msstore, details msstore, names msstore, names msstore", "Example Notes, Example Paint"},
		"names and details run out of time": {func(kind, source string, _ int) (string, error) {
			if kind != "export" {
				return "", context.DeadlineExceeded
			}
			return good(kind, source), nil
		}, "export both, details winget, names winget, export winget, details msstore, names msstore, export msstore", ", "},
		"Winget cannot search both at once": {func(kind, source string, _ int) (string, error) {
			if source == "both" {
				return "", wingetEnded(15)
			}
			return good(kind, source), nil
		}, "export both, export winget, details winget, export msstore, details msstore", "Example Notes, Example Paint"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := withWingetAnswers(t, tc.answer)
			flags := CaptureFlags{sources: captureSources{}, failures: map[string]string{}, storeNamesAsked: new(bool)}
			packages, _, err := sourceWingetCaptureEnumerator{flags: flags}.EnumerateInstalledWithWarnings()
			if err != nil {
				t.Fatal(err)
			}
			apps, names := []capturedApp{}, []string{}
			for _, ref := range []string{"Example.Notes", "9NBLGGH4NNS1"} {
				at := slices.IndexFunc(packages, func(p driver.InstalledPackage) bool { return p.Ref == ref })
				names = append(names, packages[at].DisplayName)
				apps = append(apps, capturedApp{Driver: "winget", Source: packages[at].Source, Name: packages[at].DisplayName, Refs: map[string]string{"windows": ref}})
			}
			resolver := resolveStoreDisplayNamesFn
			defer func() { resolveStoreDisplayNamesFn = resolver }()
			resolveStoreDisplayNamesFn = defaultResolveStoreDisplayNames
			enrichStoreDisplayNames(apps, flags)
			if got := strings.Join(*calls, ", "); got != tc.calls {
				t.Errorf("asked\n%s, want\n%s", got, tc.calls)
			}
			if got := strings.Join(names, ", "); got != tc.names {
				t.Errorf("names %q, want %q", got, tc.names)
			}
		})
	}
}

// Without the community source no other command is in the way, and waiting does not help.
func TestACaptureWithoutTheCommunitySourceSaysSo(t *testing.T) {
	withWingetAnswers(t, func(_, source string, _ int) (string, error) {
		if source == "winget" {
			return "", wingetEnded(0x8A150012)
		}
		return `{"Sources":[]}`, nil
	})
	enumerate, realizer, goos := enumerateCapturePackagesFn, newRealizerFn, captureGOOSFn
	defer func() { enumerateCapturePackagesFn, newRealizerFn, captureGOOSFn = enumerate, realizer, goos }()
	captureGOOSFn = func() string { return "windows" }
	enumerateCapturePackagesFn = func(flags CaptureFlags) ([]enumeratedCapturePackage, []CommandWarning, *envelope.Error) {
		_, warnings, err := sourceWingetCaptureEnumerator{flags: flags}.EnumerateInstalledWithWarnings()
		if err != nil {
			t.Error(err)
		}
		return nil, warnings, nil
	}
	flags := CaptureFlags{Drivers: []string{"winget"}, sources: captureSources{}, failures: map[string]string{}, storeNamesAsked: new(bool)}
	_, err := readWindowsApps(&flags, events.NewEmitter("run", false))
	if err == nil || !strings.Contains(err.Message, "community source") {
		t.Errorf("error %+v", err)
	}
}

// Winget names an app that both sources have in the list of one of them. Its settings go with the ID of
// winget, and a save that has the other ID would call the app gone.
func TestOneListOfBothSourcesHidesNoApp(t *testing.T) {
	list := func(source string, refs ...string) string {
		text := ""
		for i, ref := range refs {
			refs[i] = fmt.Sprintf(`{"PackageIdentifier":%q,"Version":"1.0"}`, ref)
		}
		if len(refs) > 0 {
			text = fmt.Sprintf(`{"SourceDetails":{"Name":%q},"Packages":[%s]}`, source, strings.Join(refs, ","))
		}
		return text
	}
	const notes, paint, player, corp = "Example.Notes", "Example.Paint", "9NBLGGH40001", "Example.Corp"
	for name, tc := range map[string]struct {
		both           []string // each list of the answer for both sources
		winget, store  []string // what each source has
		savedFromStore bool
		older          bool // a Winget without details
		cut            bool // that cuts an ID in its table
		calls          string
	}{
		"no app from the Store":                       {both: []string{list("winget", notes, paint)}, winget: []string{notes, paint}, calls: "both, msstore"},
		"an older Winget":                             {both: []string{list("winget", notes, paint)}, winget: []string{notes, paint}, older: true, calls: "both, msstore"},
		"the Store is searched only when it is named": {both: []string{list("winget", notes)}, winget: []string{notes}, store: []string{player}, calls: "both, msstore"},
		"a save has an app from the Store": {both: []string{list("winget", notes)}, winget: []string{notes}, store: []string{player},
			savedFromStore: true, calls: "both, winget, msstore"},
		"an app of winget is with the Store": {both: []string{list("winget", notes), list("msstore", player)}, winget: []string{notes, paint}, store: []string{player},
			calls: "both, winget"},
		"the same with an older Winget": {both: []string{list("winget", notes), list("msstore", player)}, winget: []string{notes, paint}, store: []string{player},
			older: true, calls: "both, winget"},
		"the same with a cut ID": {both: []string{list("winget", notes), list("msstore", player)}, winget: []string{notes, paint}, store: []string{player},
			older: true, cut: true, calls: "both, winget"},
		"an app of the Store is with winget": {both: []string{list("winget", notes), list("msstore", player)}, winget: []string{notes}, store: []string{player, "9NBLGGH40002"},
			calls: "both, msstore"},
		"each app is where it belongs": {both: []string{list("winget", notes), list("msstore", player)}, winget: []string{notes}, store: []string{player},
			older: true, calls: "both"},
		"another source has one": {both: []string{list("winget", notes), list("corp", corp)}, winget: []string{notes}, store: []string{player},
			calls: "both, winget, msstore"},
		"nothing at all": {winget: []string{notes}, store: []string{player}, calls: "both, winget, msstore"},
	} {
		t.Run(name, func(t *testing.T) {
			has := map[string][]string{"winget": tc.winget, "msstore": tc.store}
			calls := withWingetAnswers(t, func(kind, source string, _ int) (string, error) {
				switch {
				case source == "both":
					return `{"Sources":[` + strings.Join(tc.both, ",") + `]}`, nil
				case kind == "export":
					return `{"Sources":[` + list(source, slices.Clone(has[source])...) + `]}`, nil
				case kind == "details" && tc.older:
					return "", wingetEnded(0x8A150002)
				}
				var details string
				var rows [][]string
				for i, ref := range has[source] {
					details += fmt.Sprintf("(%d/%d) App [%s]\nVersion: 1.0\n", i+1, len(has[source]), ref)
					if tc.cut && ref == paint {
						ref = "Example.Pai…"
					}
					rows = append(rows, []string{"App", ref, "1.0", "", ""})
				}
				if kind == "details" {
					return details, nil
				}
				return tabletest.Table(tabletest.English, rows...), nil
			})
			flags := CaptureFlags{sources: captureSources{}, failures: map[string]string{}, savedFromStore: tc.savedFromStore}
			packages, warnings, err := sourceWingetCaptureEnumerator{flags: flags}.EnumerateInstalledWithWarnings()
			if err != nil || len(warnings) > 0 {
				t.Fatal(warnings, err)
			}
			var got, asked []string
			for _, p := range packages {
				got = append(got, p.Source+" "+p.Ref+" "+p.DisplayName)
			}
			var want []string
			for source, refs := range has {
				for _, ref := range refs {
					name := " App"
					if tc.cut && ref == paint {
						name = " " // the uninstall list has it
					}
					want = append(want, source+" "+ref+name)
				}
			}
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("packages %q, want %q", got, want)
			}
			for _, call := range *calls {
				if source, export := strings.CutPrefix(call, "export "); export {
					asked = append(asked, source)
				}
			}
			if got := strings.Join(asked, ", "); got != tc.calls {
				t.Errorf("exports of %s, want %s; all calls %q", got, tc.calls, *calls)
			}
			if store := map[bool]discovery.SourceState{true: discovery.SourceSucceeded, false: discovery.SourceNotAvailable}[len(tc.store) > 0]; flags.sources["winget"] != discovery.SourceSucceeded || flags.sources["msstore"] != store {
				t.Errorf("sources %v", flags.sources)
			}
		})
	}
}

// The question for both sources is a short cut. A slow or silent Store must not take the time of the community
// source, and a source that somebody added hears nothing of this question.
func TestTheQuestionForBothSourcesCostsNoApp(t *testing.T) {
	limit := sourceTimeout
	t.Cleanup(func() { sourceTimeout = limit })
	for name, tc := range map[string]struct {
		sources     string
		both, store time.Duration
		calls       string
		apps        int
	}{
		"both answer slowly":       {ownWingetSources, 700 * time.Millisecond, 700 * time.Millisecond, "both, winget, msstore", 2},
		"the Store never answers":  {ownWingetSources, time.Hour, time.Hour, "both, winget, msstore", 1},
		"a company added a source": {ownWingetSources + `{"Explicit":false,"Name":"corp"}`, 0, 0, "winget, msstore", 2},
		"nobody knows the sources": {"No sources", 0, 0, "winget, msstore", 2},
	} {
		t.Run(name, func(t *testing.T) {
			withWingetAnswers(t, func(string, string, int) (string, error) { return "", wingetEnded(0x8A150002) })
			sourceTimeout = 2 * time.Second
			snapshot.ExecCommand = func(_ context.Context, _ string, args ...string) ([]byte, error) {
				if args[0] == "source" {
					return []byte(tc.sources), nil
				}
				return nil, wingetEnded(0x8A150002)
			}
			var asked []string
			snapshot.ExecCommandWithFile = func(ctx context.Context, path, _ string, args ...string) (string, error) {
				source, wait := "both", tc.both
				if at := slices.Index(args, "--source"); at >= 0 {
					source, wait = args[at+1], map[string]time.Duration{"msstore": tc.store}[args[at+1]]
				}
				asked = append(asked, source)
				select {
				case <-ctx.Done():
					return "", ctx.Err()
				case <-time.After(wait):
				}
				ref := map[string]string{"winget": "Example.Notes", "msstore": "9NBLGGH40001"}[source]
				return "", os.WriteFile(path, fmt.Appendf(nil, `{"Sources":[{"SourceDetails":{"Name":%q},"Packages":[{"PackageIdentifier":%q,"Version":"1.0"}]}]}`, source, ref), 0o600)
			}
			flags := CaptureFlags{sources: captureSources{}, failures: map[string]string{}}
			packages, _, err := sourceWingetCaptureEnumerator{flags: flags}.EnumerateInstalledWithWarnings()
			if err != nil || len(packages) != tc.apps || packages[len(packages)-1].Ref != "Example.Notes" {
				t.Errorf("packages %+v, error %v", packages, err)
			}
			if got := strings.Join(asked, ", "); got != tc.calls {
				t.Errorf("asked %s, want %s", got, tc.calls)
			}
		})
	}
}

// Winget locks its database, so a second call beside the first one can fail.
func TestACaptureAsksWingetOneThingAtATime(t *testing.T) {
	recordWindows(t, nil)
	enumerateWingetSourceFn = enumerateWingetSource
	var winget sync.Mutex
	alone := func() {
		if !winget.TryLock() {
			t.Error("two calls of Winget at the same time")
			return
		}
		defer winget.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	calls := withWingetAnswers(t, func(kind, source string, _ int) (string, error) {
		alone()
		if kind == "export" {
			return `{"Sources":[{"SourceDetails":{"Name":"winget"},"Packages":[{"PackageIdentifier":"Example.Notes","Version":"2.5"}]}]}`, nil
		}
		return "", wingetEnded(15)
	})
	own := snapshot.ExecCommand
	snapshot.ExecCommand = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if args[0] == "source" {
			alone()
		}
		return own(ctx, name, args...)
	}
	if _, result := seenCapture(t, CaptureFlags{Icons: true}); len(result.AppsIncluded) == 0 || len(*calls) < 3 {
		t.Errorf("%d apps after the calls %q", len(result.AppsIncluded), *calls)
	}
}
