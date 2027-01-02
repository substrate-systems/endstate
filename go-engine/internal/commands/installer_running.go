// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/migration"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
	"github.com/Artexis10/endstate/go-engine/internal/proclist"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// installerPatience is how long an installer can run before every command says so. A large app can
// take longer, so nothing ends it.
var installerPatience = 10 * time.Minute

// installerLook is how often a run looks for the programs that an installer starts.
var installerLook = 500 * time.Millisecond

// Seams for tests, which start no installer.
var (
	processListFn     = proclist.List
	processPathFn     = proclist.Path
	processBootFn     = proclist.Boot
	computerStartedFn = proclist.ComputerStarted
)

var errInstallerRuns = errors.New("an installer is still running")

// installerFile is the installer that `install-updates`, or the uninstaller that `rollback --remove-apps`, waits for.
// The run writes it beside the lock. It outlives a run that ended first, so that nothing else starts beside it.
type installerFile struct {
	Source  string    `json:"source"`
	Ref     string    `json:"ref"`
	Name    string    `json:"name,omitempty"`
	Since   time.Time `json:"since"`
	Process int       `json:"process"`
	Born    uint64    `json:"born,omitempty"` // with Boot, no other program with the same ID has it
	Boot    string    `json:"boot,omitempty"`
	// Asking says that Process is the run itself, in front of a permission window that it opened.
	// Nothing has started then.
	Asking bool `json:"asking,omitempty"`
	// Action is removing for an uninstaller that `rollback --remove-apps` started.
	Action string `json:"action,omitempty"`
	// Earlier is an update that was cut off before this removal. It stays known until the next update.
	Earlier *installerFile `json:"earlier,omitempty"`
}

// removing is the Action of a removal. An update has none.
const removing = "remove"

// doing is what the program does with the app.
func (f *installerFile) doing() string {
	if f.Action == removing {
		return "removed"
	}
	return "updated"
}

// fileBesideLock gives the path of a small file of the engine, or "" when there is no folder for it.
func fileBesideLock(name string) string {
	lock := packageManagerLockPathFn()
	if lock == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(lock), name)
}

func installerFilePath() string { return fileBesideLock("installer-running.json") }

// readInstallerFile gives nil when no update started, and for a file that names no process: nobody
// could ever say that its installer has ended.
func readInstallerFile() *installerFile {
	path := installerFilePath()
	if path == "" {
		return nil
	}
	raw, err := os.ReadFile(path)
	var file installerFile
	if err != nil || json.Unmarshal(raw, &file) != nil || !file.complete() {
		return nil
	}
	return &file
}

func (f *installerFile) complete() bool {
	return f.Source != "" && f.Ref != "" && f.Process > 0 && !f.Since.IsZero()
}

// writeBesideLock replaces a small file of the engine.
func writeBesideLock(path string, value any) error {
	if path == "" {
		return errors.New("there is no folder for the files of Endstate")
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return safepath.Insist(func() error { return safepath.AtomicWriteFileFor(strconv.Itoa(os.Getpid()), path, raw, 0o600) })
}

// leftFilesFolderFn is the folder for the temporary files of runs. It is a seam for tests.
var leftFilesFolderFn = os.TempDir

// askPrefix starts the name of the folder from which Homebrew asks for the password of a Mac. Homebrew goes on when
// its run has ended, and can ask again much later.
const askPrefix = "endstate-ask-"

// clearLeftFiles removes the small files of a run that somebody ended. The caller has the lock, and no
// installer runs. Each name has the process that made the file, so the files of a run that goes on stay. The
// folders come first: a run that starts after that look has no file in it.
func clearLeftFiles() {
	clearLeft("endstate-save-", "endstate-update-", "endstate-output-", "endstate-task-", askPrefix, bundle.UnpackedPrefix)
}

// clearLeft removes what ended processes left in the folder for temporary files, below a name with
// one of the prefixes, what they left in the unpack folder, and their half-written files beside the lock.
func clearLeft(prefixes ...string) {
	clearReleased()
	left := map[string]int{}
	look := func(folder string, prefixes ...string) {
		entries, _ := os.ReadDir(folder)
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), askPrefix) {
				if info, err := entry.Info(); err != nil || time.Since(info.ModTime()) < releasedAge {
					continue
				}
			}
			if maker := safepath.MakerOf(entry.Name(), prefixes...); maker > 0 && maker != os.Getpid() {
				left[filepath.Join(folder, entry.Name())] = maker
			}
		}
	}
	look(leftFilesFolderFn(), prefixes...)
	look(bundle.UnpackPlace(), bundle.UnpackedPrefix, bundle.StagingPrefix, bundle.LegacyStagingPrefix, bundle.LookPrefix, migration.StagePrefix, setPreviewPrefix)
	if beside := fileBesideLock(""); beside != "" {
		look(beside, safepath.TemporaryPrefix)
	}
	if len(left) == 0 {
		return
	}
	list, err := processListFn()
	if err != nil {
		return
	}
	for path, maker := range left {
		if !slices.ContainsFunc(list, func(p proclist.Process) bool { return p.ID == maker }) {
			_ = os.RemoveAll(path)
		}
	}
}

// releasedAge is how old a folder without a process in its name has to be. No run takes that long.
const releasedAge = 24 * time.Hour

// releasedPrefixes start the names of the folders in which an earlier version kept settings while it ran.
var releasedPrefixes = []string{bundle.UnpackedPrefix, bundle.StagingPrefix, bundle.LegacyStagingPrefix, migration.StagePrefix, setPreviewPrefix, "endstate-bundle-", "endstate-capture-meta-", "endstate-preview-"}

// clearReleased removes the folders with the files of a save that an earlier version left in the folder for
// temporary files. Their names end in a number that says nothing about the run, so only their age does.
func clearReleased() {
	entries, _ := os.ReadDir(leftFilesFolderFn())
	for _, entry := range entries {
		for _, prefix := range releasedPrefixes {
			number, ok := strings.CutPrefix(entry.Name(), prefix)
			if !ok || number == "" || strings.Trim(number, "0123456789") != "" || !entry.IsDir() {
				continue
			}
			if info, err := entry.Info(); err == nil && time.Since(info.ModTime()) > releasedAge {
				_ = os.RemoveAll(filepath.Join(leftFilesFolderFn(), entry.Name()))
			}
		}
	}
}

// of names a process in the file.
func (f *installerFile) of(process proclist.Process) {
	f.Process, f.Born, f.Boot = process.ID, process.Born, processBootFn()
}

// runningProcess gives a program that runs. When the system gives no list, nobody can say that the
// program has ended, so it counts as there.
func runningProcess(id int) (proclist.Process, bool) {
	list, err := processListFn()
	if err != nil {
		return proclist.Process{ID: id}, true
	}
	at := slices.IndexFunc(list, func(p proclist.Process) bool { return p.ID == id })
	if at < 0 {
		return proclist.Process{ID: id}, false
	}
	return list[at], true
}

// runs says whether the process of the file still runs. In doubt it does: waiting for nothing is
// better than two installers.
func (f *installerFile) runs() bool {
	process, there := runningProcess(f.Process)
	switch {
	case !there || f.Boot != processBootFn():
		return false
	case f.Born != 0 && process.Born != 0:
		return f.Born == process.Born
	}
	// After a restart another program can have the ID.
	started, err := computerStartedFn()
	return err != nil || !started.After(f.Since)
}

// runningInstaller gives the installer that is in the way of every other one.
func runningInstaller() *installerFile {
	if file := readInstallerFile(); file != nil && file.runs() {
		return file
	}
	return nil
}

// installerInTheWay is the error of a command that would wait for an installer without an end.
func installerInTheWay() *envelope.Error {
	if file := runningInstaller(); file != nil && file.takesLong() {
		return file.failure()
	}
	return nil
}

func (f *installerFile) takesLong() bool { return time.Since(f.Since) >= installerPatience }

func (f *installerFile) title() string { return cmp.Or(f.Name, f.Ref) }

func (f *installerFile) item() events.WaitingItem {
	return events.WaitingItem{ID: f.Ref, Driver: f.Source}
}

func (f *installerFile) failure() *envelope.Error {
	detail := map[string]string{"source": f.Source, "ref": f.Ref, "since": inUTC(f.Since)}
	if f.Name != "" {
		detail["name"] = f.Name
	}
	advice := "A large app can take long."
	if f.Source != "flatpak" { // it has no window
		advice += " If Windows asks for permission or an installer shows a window, answer it there."
	}
	return envelope.NewError(envelope.ErrInstallerRunning, f.title()+" is still being "+f.doing()+".").WithDetail(detail).WithRemediation(advice)
}

func inUTC(at time.Time) string { return at.UTC().Format(time.RFC3339) }

// InterruptedUpdate is an update of which nobody saw the end, because the computer or the run ended.
type InterruptedUpdate struct {
	AppName
	Name  string `json:"name,omitempty"`
	Since string `json:"since"`
}

// updateCutOff reads what an update left behind that did not come to its end. A removal since then keeps it.
func updateCutOff() *installerFile {
	file := readInstallerFile()
	if file != nil && file.Action == removing {
		file = file.Earlier
	}
	if file == nil || !file.complete() || file.Asking || file.runs() {
		return nil
	}
	return file
}

func interruptedUpdate() *InterruptedUpdate {
	file := updateCutOff()
	if file == nil {
		return nil
	}
	return &InterruptedUpdate{AppName: AppName{file.Source, file.Ref}, Name: file.Name, Since: inUTC(file.Since)}
}

// installerWatch follows the update of one app: other runs hear of it, and the person after some time.
type installerWatch struct {
	emitter *events.Emitter
	file    installerFile
	earlier *installerFile // an update that was cut off before this one
	asked   bool           // the driver opened a permission window itself
	started bool

	speaks sync.Mutex // the timer speaks while the update runs
	timer  *time.Timer
	over   bool

	program int                      // the package manager
	known   map[int]proclist.Process // the programs that belong to this update
	endLook func()
}

func watchInstaller(emitter *events.Emitter, app UpdatedApp) *installerWatch {
	return &installerWatch{emitter: emitter, file: installerFile{Source: app.Source, Ref: app.Ref, Name: app.Name}}
}

func (w *installerWatch) watch() driver.UpdateWatch {
	return driver.UpdateWatch{Asking: w.onAsking, Starting: w.onStarting, Started: w.onStarted, Ended: w.onEnded}
}

// begin starts the ten minutes, at the first window or program.
func (w *installerWatch) begin() {
	if w.timer != nil {
		return
	}
	w.file.Since = time.Now().UTC()
	w.earlier = updateCutOff()
	if w.file.Action == removing {
		w.file.Earlier = w.earlier // the file can outlive this run
	}
	item := w.file.item()
	w.timer = time.AfterFunc(installerPatience, func() { w.takesLong(item) })
}

// takesLong can come when the update has just ended. Then it says nothing.
func (w *installerWatch) takesLong(item events.WaitingItem) {
	w.speaks.Lock()
	defer w.speaks.Unlock()
	if !w.over {
		w.emitter.EmitWaitingFor("installer", 0, inUTC(w.file.Since), item)
	}
}

// write tells the other runs. Without the file an update still works, and only they do not hear of it.
func (w *installerWatch) write() { _ = writeBesideLock(installerFilePath(), w.file) }

func (w *installerWatch) onAsking() {
	w.asked = true
	w.waitsHere(true)
}

// onStarting names this run in front of the program: when the run is killed directly after the start,
// the file still says that an update was cut off.
func (w *installerWatch) onStarting() { w.waitsHere(false) }

func (w *installerWatch) waitsHere(asking bool) {
	w.begin()
	self, _ := runningProcess(os.Getpid())
	w.file.of(self)
	w.file.Asking = asking
	w.write()
}

func (w *installerWatch) onStarted(id int) {
	w.begin()
	w.started, w.file.Asking = true, false
	process, _ := runningProcess(id)
	w.file.of(process)
	w.write()
	w.program, w.known = id, map[int]proclist.Process{id: process}
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			w.look()
			select {
			case <-stop:
				return
			case <-time.After(installerLook):
			}
		}
	}()
	w.endLook = func() { close(stop); <-stopped }
}

// look gives the programs of the update that run now. An ID can go to another program later, and a
// child is never older than its parent.
func (w *installerWatch) look() []proclist.Process {
	list, _ := processListFn()
	for added := true; added; {
		added = false
		for _, process := range list {
			parent, belongs := w.known[process.Parent]
			if _, there := w.known[process.ID]; belongs && !there && process.Born >= parent.Born {
				w.known[process.ID], added = process, true
			}
		}
	}
	return slices.DeleteFunc(list, func(p proclist.Process) bool { return w.known[p.ID] != p })
}

// onEnded waits for an installer that goes on after its package manager.
func (w *installerWatch) onEnded() {
	if w.endLook != nil {
		w.endLook()
		w.endLook = nil
	}
	for {
		left := slices.DeleteFunc(w.look(), func(p proclist.Process) bool {
			return p.ID == w.program || !isInstaller(processPathFn(p.ID), p.Name)
		})
		if len(left) == 0 {
			return
		}
		if w.file.Process != left[0].ID {
			w.file.of(left[0])
			w.write()
		}
		time.Sleep(installerLook)
	}
}

// leave ends the wait for a program that goes on. The file stays, so every command that uses the package managers
// finds the program there until it has ended.
func (w *installerWatch) leave() {
	w.speaks.Lock()
	w.over = true
	w.speaks.Unlock()
	w.timer.Stop()
}

// close ends the watch after the last program of the app.
func (w *installerWatch) close() {
	if w.timer == nil {
		return // no window opened and nothing started
	}
	w.leave()
	if w.earlier != nil && (!w.started || w.file.Action == removing) {
		_ = writeBesideLock(installerFilePath(), w.earlier)
		return
	}
	if path := installerFilePath(); path != "" {
		_ = safepath.Insist(func() error {
			if err := os.Remove(path); !errors.Is(err, os.ErrNotExist) {
				return err
			}
			return nil
		})
	}
}

// isInstaller says of a program that an update left behind whether it still belongs to the
// installation. Many installers open the app at their end, and that one can run for days. So a
// program counts only when it certainly is an installer.
func isInstaller(path, name string) bool {
	if strings.EqualFold(name, "msiexec.exe") {
		return true
	}
	folder := strings.ToLower(path[:strings.LastIndexByte(path, '\\')+1])
	return strings.Contains(folder, `\temp\`) || strings.Contains(folder, `\package cache\`) || strings.Contains(folder, `\windows\installer\`)
}

// readAppsBesideInstaller reads what this Windows knows without a package manager, because each of
// them waits for an installer, or fails. Its apps can belong to a package that nobody listed.
func readAppsBesideInstaller(flags *CaptureFlags, _ *events.Emitter) (*installedReading, *envelope.Error) {
	flags.sources, flags.failures, flags.storeNamesAsked = captureSources{}, map[string]string{}, new(bool)
	for _, source := range []string{"winget", packagesource.MSStore, "chocolatey"} {
		flags.answered(source, errInstallerRuns)
	}
	list := readUninstallList()
	flags.answered("uninstall_list", list.Err)
	reading := &installedReading{listed: list.Entries}
	reading.leaveOutClosed(list.Closed, nil)
	if list.Err != nil {
		return reading, nil
	}
	reading.apps = collapseSharedInstallRows(reading.appsOfNoPackage())
	assignDeterministicCaptureIDs(reading.apps, nil)
	return reading, nil
}
