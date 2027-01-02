// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofrs/flock"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/schedule"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

// ---------------------------------------------------------------------------
// Another run of Endstate, and what a test sees of a run
// ---------------------------------------------------------------------------

const (
	otherRunKind   = "ENDSTATE_TEST_OTHER_RUN"
	otherRunLock   = "ENDSTATE_TEST_OTHER_RUN_LOCK"
	otherRunInput  = "ENDSTATE_TEST_OTHER_RUN_INPUT"
	otherRunMarker = "ENDSTATE_TEST_OTHER_RUN_MARKER"

	longEnough = 30 * time.Second // for a busy test machine; a passing test never waits for it
	aMoment    = 400 * time.Millisecond
)

// otherRun is the work of a second process that this test binary starts.
func otherRun(kind string) {
	path := os.Getenv(otherRunLock)
	packageManagerLockPathFn = func() string { return path }
	marker := func(string) {
		if err := os.WriteFile(os.Getenv(otherRunMarker), nil, 0o600); err != nil {
			panic(err)
		}
	}
	withDriverFn(&watchedDriver{used: marker}, func() {
		switch kind {
		case "package manager": // it ends only when somebody ends it
			lock := flock.New(os.Getenv(otherRunMarker))
			if ok, err := lock.TryLock(); err != nil || !ok {
				panic(fmt.Sprint(ok, err))
			}
			time.Sleep(4 * longEnough)
		case "updates":
			hostOSFn = func() string { return "windows" }
			updateDriverFn = func(_, name string) (driver.Driver, error) {
				if name != os.Getenv(otherRunInput) { // this one does not end by itself
					return lists(driver.UpdateList{Updates: []driver.Update{{Ref: "example-tool", Version: "1.4.0", Available: "1.5.0"}}}), nil
				}
				return fakeLister{list: func(ctx context.Context) (driver.UpdateList, error) {
					_, _, err := query.Run(ctx, exec.Command(os.Args[0], "-test.run=^$"), otherRunKind+"=package manager")
					return driver.UpdateList{}, err
				}}, nil
			}
			data, _ := RunUpdates(UpdatesFlags{Events: "jsonl"})
			_ = json.NewEncoder(os.Stdout).Encode(data)
		case "hold":
			release, busy := usePackageManagers(events.NewEmitter("", false), "apply")
			if busy != nil {
				panic(busy)
			}
			defer release()
			fmt.Println("held")
			_, _ = io.Copy(io.Discard, os.Stdin)
		case "install-updates":
			runWithAClosedOutput(os.Getenv(otherRunMarker), os.Getenv(otherRunInput))
		case "whole apply", "whole rebuild", "whole restore", "whole rollback":
			wholeRun(strings.TrimPrefix(kind, "whole "), os.Getenv(otherRunMarker), os.Getenv(otherRunInput))
		case "apply":
			_, _ = RunApply(ApplyFlags{Manifest: os.Getenv(otherRunInput), Events: "jsonl"})
		case "rebuild":
			_, _ = RunRebuild(RebuildFlags{From: os.Getenv(otherRunInput), Confirm: true, Events: "jsonl"})
		}
	})
}

func startOtherRun(t *testing.T, kind, lock string, env ...string) (process *exec.Cmd, stdout, stderr *bufio.Scanner, end func()) {
	t.Helper()
	process = exec.Command(os.Args[0], "-test.run=^$")
	process.Env = append(append(os.Environ(), otherRunKind+"="+kind, otherRunLock+"="+lock), env...)
	stdin, err := process.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := process.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	errs, err := process.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = process.Process.Kill(); _ = process.Wait() })
	return process, bufio.NewScanner(out), bufio.NewScanner(errs), func() { _ = stdin.Close() }
}

// withPackageManagerLock gives a test its own lock file.
func withPackageManagerLock(t *testing.T, path string) string {
	t.Helper()
	old := packageManagerLockPathFn
	t.Cleanup(func() { packageManagerLockPathFn = old })
	packageManagerLockPathFn = func() string { return path }
	return path
}

func ownPackageManagerLock(t *testing.T) string {
	return withPackageManagerLock(t, filepath.Join(t.TempDir(), "endstate", "package-managers.lock"))
}

// holdPackageManagers is another run: a second handle of the file excludes this
// process as it would exclude a second process.
func holdPackageManagers(t *testing.T, path string) (free func()) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	lock := flock.New(path)
	ctx, cancel := context.WithTimeout(context.Background(), longEnough)
	defer cancel()
	if ok, err := lock.TryLockContext(ctx, 5*time.Millisecond); err != nil || !ok {
		t.Fatalf("take the lock: %v, %v", ok, err)
	}
	free = func() { _ = lock.Close() }
	t.Cleanup(free)
	return free
}

// inUse says whether a run holds the lock file.
func inUse(path string) bool {
	if _, err := os.Stat(path); err != nil {
		return false
	}
	lock := flock.New(path)
	defer func() { _ = lock.Close() }()
	free, err := lock.TryLock()
	return err == nil && !free
}

// watchedDriver is a package manager that tells a test about each use.
type watchedDriver struct {
	used func(what string)
	have map[string]bool
	gone bool // it removed an app
}

func (d *watchedDriver) Name() string { return "winget" }
func (d *watchedDriver) Detect(ref string) (bool, string, error) {
	d.used("detect")
	return d.have[ref], ref, nil
}
func (d *watchedDriver) DetectBatch(refs []string) (map[string]driver.DetectResult, error) {
	d.used("detect")
	found := map[string]driver.DetectResult{}
	for _, ref := range refs {
		found[ref] = driver.DetectResult{Installed: d.have[ref], DisplayName: ref}
	}
	return found, nil
}
func (d *watchedDriver) Install(ref string) (*driver.InstallResult, error) {
	d.used("install")
	if d.have == nil {
		d.have = map[string]bool{}
	}
	d.have[ref] = true
	return &driver.InstallResult{Status: driver.StatusInstalled}, nil
}
func (d *watchedDriver) Uninstall(string) (*driver.UninstallResult, error) {
	d.used("uninstall")
	return &driver.UninstallResult{Status: driver.StatusUninstalled}, nil
}
func (d *watchedDriver) EnumerateInstalled() ([]driver.InstalledPackage, error) {
	d.used("list")
	return []driver.InstalledPackage{{Ref: "Vendor.One", DisplayName: "One", Version: "1.0", Source: "winget", InventoryRelationshipKnown: true}}, nil
}

func (d *watchedDriver) UninstallSource(ref, _ string, _ driver.UpdateWatch) (*driver.UninstallResult, error) {
	d.gone = true
	return d.Uninstall(ref)
}
func (d *watchedDriver) Copies(context.Context, string, string) ([]string, error) {
	d.used("list")
	if d.gone {
		return nil, nil
	}
	return []string{"1.0"}, nil
}

type eventLines chan map[string]interface{}

func (l eventLines) Write(line []byte) (int, error) {
	event := map[string]interface{}{}
	if err := json.Unmarshal(line, &event); err != nil {
		return 0, err
	}
	l <- event
	return len(line), nil
}

// next gives the kind of the next event, with its phase or what it waits for.
func (l eventLines) next(t *testing.T) string {
	t.Helper()
	select {
	case event := <-l:
		return eventName(event)
	case <-time.After(longEnough):
		t.Fatal("no event came")
		return ""
	}
}

func eventName(event map[string]interface{}) string {
	switch event["event"] {
	case "phase":
		return fmt.Sprintf("phase %v", event["phase"])
	case "waiting":
		return fmt.Sprintf("waiting %v", event["for"])
	}
	return fmt.Sprint(event["event"])
}

func (l eventLines) rest() []string {
	var names []string
	for {
		select {
		case event := <-l:
			names = append(names, eventName(event))
		default:
			return names
		}
	}
}

func captureEvents(t *testing.T) eventLines {
	t.Helper()
	lines := make(eventLines, 4096)
	restore := events.ActivateDefaultWriter(lines)
	t.Cleanup(restore)
	return lines
}

// filesBelow lists what a folder holds, with the size and the time of each file.
func filesBelow(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			path = fmt.Sprintf("%s %d %v", path, info.Size(), info.ModTime())
		}
		files = append(files, path)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return files
}

func twoAppManifest(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings"), []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "two.jsonc")
	content := fmt.Sprintf(`{"version":1,"name":"two","apps":[
		{"id":"one","refs":{"windows":"Vendor.One"}},{"id":"two","refs":{"windows":"Vendor.Two"}}],
		"restore":[{"type":"copy","source":"./settings","target":%q}]}`, filepath.Join(dir, "target"))
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// ---------------------------------------------------------------------------
// One run of the package managers at a time
// ---------------------------------------------------------------------------

type waitingCommand struct {
	name, phase string
	run         func() (interface{}, *envelope.Error)
}

// commandsThatWait are those that ask a package manager or change the computer.
func commandsThatWait(t *testing.T) []waitingCommand {
	input := twoAppManifest(t)
	return []waitingCommand{
		{"capture", "capture", func() (interface{}, *envelope.Error) {
			return RunCapture(CaptureFlags{Out: filepath.Join(t.TempDir(), "saved.jsonc"), Events: "jsonl"})
		}},
		{"apply", "plan", func() (interface{}, *envelope.Error) {
			return RunApply(ApplyFlags{Manifest: input, Events: "jsonl"})
		}},
		{"apply --dry-run", "plan", func() (interface{}, *envelope.Error) {
			return RunApply(ApplyFlags{Manifest: input, DryRun: true, Events: "jsonl"})
		}},
		{"verify", "verify", func() (interface{}, *envelope.Error) {
			return RunVerify(VerifyFlags{Manifest: input, Events: "jsonl"})
		}},
		{"plan", "plan", func() (interface{}, *envelope.Error) {
			return RunPlan(PlanFlags{Manifest: input, Events: "jsonl"})
		}},
		{"scan", "scan", func() (interface{}, *envelope.Error) {
			return RunScan(ScanFlags{Events: "jsonl"})
		}},
		{"scan --manifest", "scan", func() (interface{}, *envelope.Error) {
			return RunScan(ScanFlags{Manifest: input, Events: "jsonl"})
		}},
		// It applies and verifies in one run, and must not wait for itself.
		{"rebuild", "plan", func() (interface{}, *envelope.Error) {
			return RunRebuild(RebuildFlags{From: input, Confirm: true, Events: "jsonl"})
		}},
		{"restore", "restore", func() (interface{}, *envelope.Error) {
			return RunRestore(RestoreFlags{Manifest: input, EnableRestore: true, Events: "jsonl"})
		}},
		{"rollback", "restore", func() (interface{}, *envelope.Error) {
			return RunRollback(RollbackFlags{RemoveApps: "winget:Vendor.One", Confirm: true, Events: "jsonl"})
		}},
	}
}

// Each command waits for another run before it uses a package manager, takes the
// lock of the machine state or writes. Then it holds the package managers for as
// long as it uses them. A person sees one waiting event after the first phase.
func TestEveryCommandWaitsForAnotherRunAndThenHoldsThePackageManagers(t *testing.T) {
	for _, command := range commandsThatWait(t) {
		t.Run(command.name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("ENDSTATE_ROOT", root)
			seedWingetGen(t, "Vendor.One")
			lock := ownPackageManagerLock(t)
			another := holdPackageManagers(t, lock)
			var waiting atomic.Bool
			waiting.Store(true)
			var uses atomic.Int32 // two managers can answer at the same time
			manager := &watchedDriver{used: func(what string) {
				uses.Add(1)
				if waiting.Load() {
					t.Errorf("%s while another run uses the package managers", what)
				} else if !inUse(lock) {
					t.Errorf("%s without the lock", what)
				}
			}}
			lines := captureEvents(t)
			withCaptureEnumerators(t, nil, nil)
			resolveCaptureEnumeratorFn = func(string, bool) (driver.InstalledEnumerator, error) { return manager, nil }
			before := filesBelow(t, root)

			ended := make(chan *envelope.Error, 1)
			run := func() {
				_, err := command.run()
				ended <- err
			}
			withDriverFn(manager, func() {
				create := newDriverFn
				newDriverFn = func() (driver.Driver, error) {
					manager.used("start")
					return create()
				}
				go run()
				if first, second := lines.next(t), lines.next(t); first != "phase "+command.phase || second != "waiting package-managers" {
					t.Errorf("events = %q, %q", first, second)
				}
				if unlock, err := lockMachineState(); err != nil {
					t.Error("a run that waits holds machine-state.lock")
				} else {
					unlock()
					_ = os.Remove(filepath.Join(root, "state", "machine-state.lock"))
				}
				if after := filesBelow(t, root); !reflect.DeepEqual(before, after) {
					t.Errorf("a run that waits wrote files: %q, before %q", after, before)
				}
				select {
				case err := <-ended:
					t.Fatalf("it did not wait: %+v", err)
				case <-time.After(aMoment):
				}
				waiting.Store(false)
				another()
				if err := <-ended; err != nil {
					t.Fatalf("after the other run: %+v", err)
				}
			})
			if uses.Load() == 0 {
				t.Error("no package manager was used, so this proves nothing")
			}
			after := lines.rest()
			if command.name == "restore" && len(after) > 0 && after[0] == "phase restore" {
				after = after[1:] // it looks once whether somebody still reads the events
			}
			if command.name == "rollback" { // it does the same, and names the app before its uninstaller starts
				if !slices.Equal(after, []string{"phase restore", "item"}) {
					t.Errorf("events after the wait = %q", after)
				}
				after = nil
			}
			for _, name := range after {
				if strings.HasPrefix(name, "waiting") || name == "phase "+command.phase {
					t.Errorf("a second %q event", name)
				}
			}
			if inUse(lock) {
				t.Error("the lock stays after the command")
			}
		})
	}
}

// A person who saves or updates an app must not wait for a look at the internet, whichever
// package manager is slow, and what the look started must not disturb the other command.
func TestACommandStopsALookForUpdatesWithinTwoSeconds(t *testing.T) {
	for name, command := range map[string]struct {
		slow string
		run  func(t *testing.T, used func(string))
	}{
		"a save": {"winget", func(t *testing.T, used func(string)) {
			manager := &watchedDriver{used: used}
			withCaptureEnumerators(t, nil, nil)
			resolveCaptureEnumeratorFn = func(string, bool) (driver.InstalledEnumerator, error) { return manager, nil }
			withDriverFn(manager, func() {
				if _, err := RunCapture(CaptureFlags{Out: filepath.Join(t.TempDir(), "saved.jsonc")}); err != nil {
					t.Fatalf("the save failed: %+v", err)
				}
			})
		}},
		"an update of an app": {"chocolatey", func(t *testing.T, used func(string)) {
			lock := packageManagerLockPathFn()
			pc := live(t, func(pc *liveComputer) { pc.winget.versions["Example.Paint"] = []string{"1.0"} })
			packageManagerLockPathFn = func() string { return lock } // live has a lock of its own
			pc.winget.update["Example.Paint"] = func(request driver.UpdateRequest) (driver.UpdateResult, error) {
				used("the update starts")
				return pc.winget.works(request, func(int) {})
			}
			if result, _, err := liveRun(t, InstallUpdatesFlags{}, app("winget", "Example.Paint", "1.0", "1.1")); err != nil || result.Summary.Updated != 1 {
				t.Fatalf("the update answers %+v, %+v", result, err)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			var waited time.Duration
			var first sync.Once // two managers can answer at the same time
			var started time.Time
			lock, runs := ownPackageManagerLock(t), filepath.Join(t.TempDir(), "slow manager runs")
			_, answer, lines, _ := startOtherRun(t, "updates", lock, otherRunMarker+"="+runs, otherRunInput+"="+command.slow)
			for deadline := time.Now().Add(longEnough); !inUse(runs); time.Sleep(20 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("the look for updates did not start")
				}
			}

			started = time.Now()
			command.run(t, func(what string) {
				first.Do(func() { waited = time.Since(started) })
				// Windows can free the locks of a stopped process a moment after its end.
				for freed := time.Now().Add(time.Second / 2); inUse(runs); time.Sleep(10 * time.Millisecond) {
					if time.Now().After(freed) {
						t.Errorf("%s while %s still looks for updates", what, command.slow)
						break
					}
				}
			})
			if waited == 0 || waited > 2*time.Second {
				t.Errorf("the command had its turn after %v, want at most two seconds", waited)
			}

			var got UpdatesResult
			if !answer.Scan() || json.Unmarshal(answer.Bytes(), &got) != nil {
				t.Fatalf("answer of updates = %q", answer.Text())
			}
			want := []UpdateSource{{Source: "winget", Status: "succeeded"}, {Source: "msstore", Status: "not_checked"}, {Source: "chocolatey", Status: "succeeded"}}
			for i := range want {
				if want[i].Source == command.slow {
					want[i].Status, want[i].Reason = "failed", "stopped"
				}
			}
			if !reflect.DeepEqual(got.Sources, want) || got.Count != 1 {
				t.Errorf("sources = %+v, count %d; want %+v and 1", got.Sources, got.Count, want)
			}
			var last string
			for lines.Scan() {
				if strings.HasPrefix(lines.Text(), "{") {
					last = lines.Text()
				}
			}
			if !strings.Contains(last, `"sources":[{"source":"`+command.slow+`","status":"failed","reason":"stopped"}],"updates":[],"notChecked":[],"remaining":[]}`) {
				t.Errorf("last event = %s", last)
			}
		})
	}
}

// looksForUpdates runs `updates` beside the test. asked gets a value when it asks a manager.
func looksForUpdates(t *testing.T, lock string, answer func(context.Context) error) (asked chan struct{}, ended chan UpdatesResult) {
	t.Helper()
	asked, ended = make(chan struct{}, 1), make(chan UpdatesResult, 1)
	oldGOOS, oldDriver := hostOSFn, updateDriverFn
	t.Cleanup(func() { hostOSFn, updateDriverFn = oldGOOS, oldDriver })
	hostOSFn = func() string { return "darwin" }
	updateDriverFn = func(string, string) (driver.Driver, error) {
		return fakeLister{list: func(ctx context.Context) (driver.UpdateList, error) {
			if !inUse(lock) {
				t.Error("it asks without the lock")
			}
			asked <- struct{}{}
			return driver.UpdateList{}, answer(ctx)
		}}, nil
	}
	go func() {
		data, _ := RunUpdates(UpdatesFlags{Events: "jsonl"})
		ended <- data.(UpdatesResult)
	}()
	return asked, ended
}

// A person who goes from the list of apps to a save must not wait for the rest of the list.
func TestACommandStopsAScan(t *testing.T) {
	for _, source := range []string{"winget", "chocolatey"} {
		t.Run(source, func(t *testing.T) {
			recordWindows(t, nil)
			lock := ownPackageManagerLock(t)
			asked, questions := make(chan struct{}), 0
			snapshotRetryDelay = longEnough // no pause outlives the scan
			endless := func(ctx context.Context) error {
				close(asked)
				<-ctx.Done()
				return ctx.Err()
			}
			if source == "winget" {
				enumerateWingetSourceFn = func(snapshot.Reader, string) ([]driver.InstalledPackage, error) {
					if questions++; questions == 1 { // Winget works until the scan ends it
						close(asked)
						for !packageManagersWanted() {
							time.Sleep(20 * time.Millisecond)
						}
						time.Sleep(time.Second)
					}
					return nil, context.Canceled
				}
			} else {
				resolve := resolveCaptureEnumeratorFn
				resolveCaptureEnumeratorFn = func(name string, events bool) (driver.InstalledEnumerator, error) {
					if name != source {
						return resolve(name, events)
					}
					return endlessEnumerator{endless}, nil
				}
			}
			ended := make(chan ScanResult, 1)
			go func() {
				data, err := RunScan(ScanFlags{})
				if err != nil {
					t.Error(err)
				}
				result, _ := data.(ScanResult)
				ended <- result
			}()
			<-asked
			started := time.Now()
			_, held, _, end := startOtherRun(t, "hold", lock)
			defer end()
			if !held.Scan() || time.Since(started) > longEnough/2 {
				t.Fatal("the other command does not get its turn")
			}
			got := <-ended
			reasons := map[string]string{}
			for _, row := range got.Sources {
				reasons[row.Source] = row.Status + " " + row.Reason
			}
			if reasons[source] != "failed stopped" {
				t.Errorf("the sources are %+v", got.Sources)
			}
		})
	}
}

type endlessEnumerator struct{ list func(context.Context) error }

func (e endlessEnumerator) EnumerateInstalled() ([]driver.InstalledPackage, error) {
	return nil, e.list(context.Background())
}
func (e endlessEnumerator) EnumerateInstalledWithin(ctx context.Context) ([]driver.InstalledPackage, error) {
	return nil, e.list(ctx)
}

// A setup or a save goes first, also when it only waits for its turn.
func TestALookForUpdatesWaitsForACommandAndStopsNone(t *testing.T) {
	for _, name := range []string{"package-managers.lock", "package-managers.wanted"} {
		t.Run(name, func(t *testing.T) {
			lock := ownPackageManagerLock(t)
			free := holdPackageManagers(t, filepath.Join(filepath.Dir(lock), name))
			lines := captureEvents(t)
			asked, ended := looksForUpdates(t, lock, func(context.Context) error { return nil })
			if first, second := lines.next(t), lines.next(t); first != "phase updates" || second != "waiting package-managers" {
				t.Errorf("events = %q, %q", first, second)
			}
			select {
			case <-asked:
				t.Fatal("it did not wait")
			case <-time.After(aMoment):
			}
			if name == "package-managers.lock" && packageManagersWanted() {
				t.Error("it asks the other command to stop")
			}
			free()
			if got := <-ended; got.Sources[0].Status != "succeeded" {
				t.Errorf("sources = %+v", got.Sources)
			}
			if inUse(lock) {
				t.Error("the lock is still held")
			}
			if rest := lines.rest(); !slices.Equal(rest, []string{"updates"}) {
				t.Errorf("events after the wait = %q", rest)
			}
		})
	}
}

// Two windows can look at the same time. The one that waits looks whether a command wants
// the package managers, and the other one must not take that for a command.
func TestTwoLooksForUpdatesDoNotStopEachOther(t *testing.T) {
	lock := ownPackageManagerLock(t)
	if err := os.MkdirAll(filepath.Dir(lock), 0o700); err != nil {
		t.Fatal(err)
	}
	other := flock.New(filepath.Join(filepath.Dir(lock), "package-managers.wanted"))
	if ok, err := other.TryRLock(); err != nil || !ok {
		t.Fatal(ok, err)
	}
	defer other.Close()
	_, ended := looksForUpdates(t, lock, func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(1200 * time.Millisecond): // two looks at the file
			return nil
		}
	})
	if got := <-ended; got.Sources[0].Status != "succeeded" {
		t.Errorf("sources = %+v", got.Sources)
	}
}

// A lock for each call would let another run in between two installations.
func TestNoOtherRunComesBetweenTwoInstallations(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	lock := ownPackageManagerLock(t)
	came := make(chan struct{})
	installs := 0
	manager := &watchedDriver{}
	manager.used = func(what string) {
		if what == "install" {
			installs++
		}
		if installs == 1 && what == "install" {
			go func() {
				other := flock.New(lock)
				_, _ = other.TryLockContext(context.Background(), time.Millisecond)
				close(came)
				_ = other.Close()
			}()
		}
		if installs > 0 {
			select {
			case <-came:
				t.Errorf("another run came before this %s", what)
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	withDriverFn(manager, func() {
		if _, err := RunApply(ApplyFlags{Manifest: twoAppManifest(t)}); err != nil {
			t.Fatal(err)
		}
	})
	if installs != 2 {
		t.Fatalf("installations = %d, want 2", installs)
	}
	select {
	case <-came:
	case <-time.After(longEnough):
		t.Fatal("the other run never came")
	}
}

// The system frees the lock with the process, so a killed run blocks nobody.
func TestARunGoesOnWhenTheOtherProcessEndsOrIsKilled(t *testing.T) {
	for _, how := range []string{"ends", "is killed"} {
		t.Run(how, func(t *testing.T) {
			lock := ownPackageManagerLock(t)
			process, stdout, _, end := startOtherRun(t, "hold", lock)
			if !stdout.Scan() || stdout.Text() != "held" {
				t.Fatalf("the other process said %q", stdout.Text())
			}
			lines := captureEvents(t)
			ended := make(chan *envelope.Error, 1)
			withDriverFn(&watchedDriver{used: func(string) {}}, func() {
				go func() {
					_, err := RunVerify(VerifyFlags{Manifest: bareManifest(t), Events: "jsonl"})
					ended <- err
				}()
				if first, second := lines.next(t), lines.next(t); first != "phase verify" || second != "waiting package-managers" {
					t.Errorf("events = %q, %q", first, second)
				}
				if how == "ends" {
					end()
				} else if err := process.Process.Kill(); err != nil {
					t.Fatal(err)
				}
				select {
				case err := <-ended:
					if err != nil {
						t.Fatal(err)
					}
				case <-time.After(longEnough):
					t.Fatal("still waiting")
				}
			})
		})
	}
}

// A lock that cannot be used must not stop a setup.
func TestALockFileThatCannotBeUsedDoesNotStopARun(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{
		"its folder is a file": filepath.Join(file, "package-managers.lock"),
		"it is a folder":       t.TempDir(),
		"no home folder":       "",
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			withPackageManagerLock(t, path)
			lines := captureEvents(t)
			installs := 0
			manager := &watchedDriver{used: func(what string) {
				if what == "install" {
					installs++
				}
			}}
			withDriverFn(manager, func() {
				if _, err := RunApply(ApplyFlags{Manifest: twoAppManifest(t), Events: "jsonl"}); err != nil {
					t.Fatal(err)
				}
			})
			if installs != 2 {
				t.Errorf("installations = %d, want 2", installs)
			}
			if slices.Contains(lines.rest(), "waiting package-managers") {
				t.Error("it says that it waits")
			}
		})
	}
}

// A person stops a setup that waits. A real process gets the signal of the terminal.
func TestStoppingARunThatWaitsChangesNothing(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "setup.endstate")
	if err := bundle.CreateBundle(twoAppManifest(t), nil, input, "test-1.0"); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"apply", "rebuild"} {
		t.Run(command, func(t *testing.T) {
			lock := ownPackageManagerLock(t)
			another := holdPackageManagers(t, lock)
			root := t.TempDir()
			marker := filepath.Join(t.TempDir(), "used")
			env := []string{"ENDSTATE_ROOT=" + root, "ENDSTATE_STATE_ROOT=", otherRunInput + "=" + input, otherRunMarker + "=" + marker}
			for _, name := range []string{"TMPDIR", "TEMP", "TMP"} {
				if err := os.MkdirAll(filepath.Join(root, "temporary"), 0o700); err != nil {
					t.Fatal(err)
				}
				env = append(env, name+"="+filepath.Join(root, "temporary"))
			}
			before := filesBelow(t, root)
			process, _, stderr, _ := startOtherRun(t, command, lock, env...)
			said := ""
			for !strings.Contains(said, `"event":"waiting"`) && stderr.Scan() {
				said = stderr.Text()
			}
			if !strings.Contains(said, `"event":"waiting"`) {
				t.Fatalf("it did not wait; its last event is %s", said)
			}
			stop := os.Interrupt
			if runtime.GOOS == "windows" {
				stop = os.Kill // the desktop app ends the process as well
			}
			if err := process.Process.Signal(stop); err != nil {
				t.Fatal(err)
			}
			if err := process.Wait(); err == nil {
				t.Error("the stopped run reports success")
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Errorf("it used a package manager: %v", err)
			}
			if after := filesBelow(t, root); !reflect.DeepEqual(before, after) {
				t.Errorf("it left files: %q, before %q", after, before)
			}
			another()
			if inUse(lock) {
				t.Error("the stopped run holds the lock")
			}
		})
	}
}

// A validation run has its own package manager in its own folder, so it neither
// waits for the person's runs nor touches their lock.
func TestAValidationRunLeavesTheLockOfThePersonAlone(t *testing.T) {
	context := validationContext(t, validationmode.Inventory{
		AppID: "studio-one", Driver: "validation", Ref: "studio-one", DisplayName: "Studio One", Version: "7", InitialState: "present",
	})
	original := currentValidationMode
	currentValidationMode = context
	t.Cleanup(func() { currentValidationMode = original })
	old := packageManagerLockPathFn
	t.Cleanup(func() { packageManagerLockPathFn = old })
	asked := false
	packageManagerLockPathFn = func() string { asked = true; return "" }

	use := func() {
		release, busy := usePackageManagers(events.NewEmitter("", false), "verify")
		if busy != nil {
			t.Fatal(busy)
		}
		release()
	}
	use()
	if asked {
		t.Error("a validation run looked for the lock of the person")
	}
	currentValidationMode = original
	use()
	if !asked {
		t.Error("an ordinary run did not look for the lock, so this proves nothing")
	}
}

// ---------------------------------------------------------------------------
// The scheduled run
// ---------------------------------------------------------------------------

// scheduledState prepares an enabled schedule with a completed result.
func scheduledState(t *testing.T, autoPush bool) (stateDir string) {
	t.Helper()
	root := t.TempDir()
	withStateRoot(t, root)
	withFakeRegistrar(t, &fakeScheduleRegistrar{})
	stateDir = filepath.Join(root, "state")
	if err := schedule.WriteConfig(schedule.ConfigPath(stateDir), &schedule.Config{SchemaVersion: "1.0", Enabled: true, Manifest: "first.jsonc", AutoPush: autoPush}); err != nil {
		t.Fatal(err)
	}
	if err := schedule.WriteLastRun(schedule.LastRunPath(stateDir), &schedule.LastRun{SchemaVersion: "1.0", RunID: "schedule-prior", TimestampUTC: "2026-08-10T00:00:00Z",
		Status: "completed", Verify: &schedule.LastRunVerify{Summary: schedule.LastRunVerifySummary{Total: 1, Pass: 1}}}); err != nil {
		t.Fatal(err)
	}
	verify, capture, backup, wait := scheduleVerifyFn, scheduleCaptureFn, scheduleBackupFn, schedulePackageManagerWait
	t.Cleanup(func() {
		scheduleVerifyFn, scheduleCaptureFn, scheduleBackupFn, schedulePackageManagerWait = verify, capture, backup, wait
	})
	return stateDir
}

func startScheduledRun() <-chan *envelope.Error {
	ended := make(chan *envelope.Error, 1)
	go func() {
		_, err := RunSchedule(ScheduleFlags{Subcommand: "run"})
		ended <- err
	}()
	return ended
}

func stillRuns(t *testing.T, ended <-chan *envelope.Error, why string) {
	t.Helper()
	select {
	case err := <-ended:
		t.Fatalf("%s: the scheduled run ended: %+v", why, err)
	case <-time.After(aMoment):
	}
}

func endOf(t *testing.T, ended <-chan *envelope.Error) *envelope.Error {
	t.Helper()
	select {
	case err := <-ended:
		return err
	case <-time.After(longEnough):
		t.Fatal("the scheduled run did not end")
		return nil
	}
}

func TestAScheduledRunThatFindsThePackageManagersBusyKeepsTheLastResult(t *testing.T) {
	if schedulePackageManagerWait != time.Hour {
		t.Errorf("a scheduled run waits %v, want one hour", schedulePackageManagerWait)
	}
	stateDir := scheduledState(t, true)
	schedulePackageManagerWait = 50 * time.Millisecond
	holdPackageManagers(t, ownPackageManagerLock(t))
	scheduleVerifyFn = func(VerifyFlags) (interface{}, *envelope.Error) {
		t.Error("it checked while another run uses the package managers")
		return &VerifyResult{}, nil
	}
	before := filesBelow(t, stateDir)
	if err := endOf(t, startScheduledRun()); err == nil || err.Code != "PACKAGE_MANAGER_BUSY" || err.Remediation == "" {
		t.Errorf("error = %+v, want PACKAGE_MANAGER_BUSY with a remedy", err)
	}
	if after := filesBelow(t, stateDir); !reflect.DeepEqual(before, after) {
		t.Errorf("it changed its files: %q, before %q", after, before)
	}
}

func TestAScheduleCanBeChangedWhileItsRunWaits(t *testing.T) {
	scheduledState(t, false)
	free := holdPackageManagers(t, ownPackageManagerLock(t))
	checked := ""
	scheduleVerifyFn = func(flags VerifyFlags) (interface{}, *envelope.Error) {
		checked = flags.Manifest
		return &VerifyResult{}, nil
	}
	ended := startScheduledRun()
	stillRuns(t, ended, "another run uses the package managers")

	other := bareManifest(t)
	enabled := make(chan *envelope.Error, 1)
	executable := scheduleExecutableFn
	t.Cleanup(func() { scheduleExecutableFn = executable })
	scheduleExecutableFn = func() (string, error) { return filepath.Join(t.TempDir(), "endstate"), nil }
	go func() {
		_, err := RunSchedule(ScheduleFlags{Subcommand: "enable", Manifest: other})
		enabled <- err
	}()
	if err := endOf(t, enabled); err != nil {
		t.Fatalf("schedule enable during the wait: %+v", err)
	}
	stillRuns(t, ended, "after schedule enable")
	free()
	if err := endOf(t, ended); err != nil {
		t.Fatal(err)
	}
	if want, err := canonicalSchedulePath(other); err != nil || checked != want {
		t.Errorf("it checked %q, want the setup of the new schedule %q (%v)", checked, want, err)
	}
}

func TestAnUploadDoesNotHoldThePackageManagers(t *testing.T) {
	stateDir := scheduledState(t, true)
	lock := ownPackageManagerLock(t)
	missing := 1
	scheduleVerifyFn = func(VerifyFlags) (interface{}, *envelope.Error) {
		if !inUse(lock) {
			t.Error("the check does not hold the package managers")
		}
		return &VerifyResult{Summary: VerifySummary{Total: 1, Fail: missing}}, nil
	}
	scheduleCaptureFn = func(flags CaptureFlags) (interface{}, *envelope.Error) {
		if !inUse(lock) {
			t.Error("the save does not hold the package managers")
		}
		return &CaptureResult{OutputPath: flags.Out}, wrapWrite(os.WriteFile(flags.Out, []byte("saved"), 0o600))
	}
	uploads := 0
	scheduleBackupFn = func(BackupFlags) (interface{}, *envelope.Error) {
		uploads++
		if inUse(lock) {
			t.Error("the upload holds the package managers")
		}
		if !inUse(filepath.Join(stateDir, "schedule", "run.lock")) {
			t.Error("the upload does not hold run.lock")
		}
		if missing == 1 {
			return nil, envelope.NewError(envelope.ErrBackendUnreachable, "offline")
		}
		return &PushResult{}, nil
	}
	// The second run has only the upload that the first one could not finish.
	for ; missing >= 0; missing-- {
		if err := endOf(t, startScheduledRun()); err != nil {
			t.Fatal(err)
		}
	}
	if uploads != 2 {
		t.Errorf("uploads = %d, want 2", uploads)
	}
	if inUse(lock) {
		t.Error("the lock stays after the run")
	}
}

func wrapWrite(err error) *envelope.Error {
	if err == nil {
		return nil
	}
	return envelope.NewError(envelope.ErrInternalError, err.Error())
}

// Another scheduled run can hold run.lock for a long upload. Waiting for it with the
// package managers in hand would block every other command.
func TestAScheduledRunDoesNotHoldThePackageManagersWhileAnotherOneRuns(t *testing.T) {
	stateDir := scheduledState(t, false)
	lock := ownPackageManagerLock(t)
	scheduleVerifyFn = func(VerifyFlags) (interface{}, *envelope.Error) {
		if !inUse(lock) {
			t.Error("the check does not hold the package managers")
		}
		return &VerifyResult{}, nil
	}
	endOther := holdPackageManagers(t, filepath.Join(stateDir, "schedule", "run.lock"))
	ended := startScheduledRun()
	if runtime.GOOS != "linux" {
		if err := endOf(t, ended); err == nil || !strings.Contains(err.Message, "already in progress") {
			t.Errorf("error = %+v, want that a run is in progress", err)
		}
		if inUse(lock) {
			t.Error("the refused run holds the package managers")
		}
		return
	}
	stillRuns(t, ended, "another scheduled run")
	free := holdPackageManagers(t, lock)
	endOther()
	stillRuns(t, ended, "another run uses the package managers")
	if inUse(filepath.Join(stateDir, "schedule", "run.lock")) {
		t.Error("it holds run.lock while it waits for the package managers")
	}
	free()
	if err := endOf(t, ended); err != nil {
		t.Fatal(err)
	}
}

// A package manager that never answers holds the daily check, which nobody sees. It must not hold the commands of
// the person with it.
func TestADailyCheckWithoutAnAnswerEnds(t *testing.T) {
	limit, alone := scheduleCheckLimit, scheduleCheckAlone
	t.Cleanup(func() { scheduleCheckLimit, scheduleCheckAlone = limit, alone })
	if limit > 30*time.Minute || alone > 2*time.Minute {
		t.Errorf("the daily check keeps the package managers for %v, and for %v when another command waits", limit, alone)
	}
	for name, tc := range map[string]struct {
		limit, alone time.Duration
		waits, ends  bool
	}{
		"nobody waits, too long":      {limit: aMoment, alone: longEnough, ends: true},
		"nobody waits":                {limit: longEnough, alone: 0},
		"another command waits":       {limit: longEnough, alone: aMoment, waits: true, ends: true},
		"another command, just begun": {limit: longEnough, alone: longEnough, waits: true},
	} {
		t.Run(name, func(t *testing.T) {
			stateDir := scheduledState(t, true)
			ownPackageManagerLock(t)
			scheduleCheckLimit, scheduleCheckAlone = tc.limit, tc.alone
			answer, begun := make(chan struct{}), make(chan struct{})
			scheduleVerifyFn = func(VerifyFlags) (interface{}, *envelope.Error) {
				close(begun)
				<-answer
				return &VerifyResult{}, nil
			}
			scheduleCaptureFn = func(CaptureFlags) (interface{}, *envelope.Error) {
				t.Error("it saved after a check without a result")
				return nil, nil
			}
			ended := startScheduledRun()
			<-begun
			if tc.waits {
				wanted := flock.New(packageManagersWantedPath())
				if got, err := wanted.TryLock(); !got || err != nil {
					t.Fatal(got, err)
				}
				defer wanted.Close()
			}
			if !tc.ends {
				stillRuns(t, ended, name)
				close(answer)
				if err := endOf(t, ended); err != nil {
					t.Error(err)
				}
				return
			}
			defer close(answer)
			if err := endOf(t, ended); err == nil || err.Code != envelope.ErrPackageManagerBusy || err.Remediation == "" {
				t.Errorf("error = %+v, want PACKAGE_MANAGER_BUSY with a remedy", err)
			}
			last, err := schedule.ReadLastRun(schedule.LastRunPath(stateDir))
			if err != nil || last == nil || last.Error == nil || last.Error.Code != "PACKAGE_MANAGER_BUSY" || last.Verify != nil {
				t.Errorf("the last run says %+v, %v", last, err)
			}
		})
	}
}
