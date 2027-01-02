// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gofrs/flock"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/terminal"
)

// packageManagers is what this process has of the lock that lets one run at a time
// use the package managers. The lock file excludes every other run of the user.
var packageManagers = &packageManagerUse{}

type packageManagerUse struct {
	sync.Mutex
	commands int // a command inside another one uses the lock of the outer one
	file     *flock.Flock
}

// packageManagerLockPathFn is a variable so that no test touches the lock of a person.
var packageManagerLockPathFn = func() string {
	dir := config.UserDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "package-managers.lock")
}

// packageManagersWantedPath is a second lock. A command holds it while it waits, so that
// a run that only looks for updates sees that it is in the way.
func packageManagersWantedPath() string {
	return filepath.Join(filepath.Dir(packageManagerLockPathFn()), "package-managers.wanted")
}

// usePackageManagers waits until no other run of this user uses the package managers.
// A command calls it before its first package manager and before it takes any other
// lock or writes anything, so that a person who stops the wait leaves no change. It
// calls release after its last package manager. phase is the command's first phase. It fails
// when an installer runs so long that nobody can say when it ends.
func usePackageManagers(emitter *events.Emitter, phase string) (release func(), failure *envelope.Error) {
	release, failure, _ = takePackageManagers(context.Background(), sayThatItWaits(emitter, phase), false)
	return release, failure
}

// sayThatItWaits names the installer that is in the way, when it is one.
func sayThatItWaits(emitter *events.Emitter, phase string) func(*installerFile) {
	return func(installer *installerFile) {
		if emitter.Enabled() {
			emitter.EmitPhase(phase)
			if installer == nil {
				emitter.EmitWaiting("package-managers")
			} else {
				emitter.EmitWaitingFor("package-managers", 0, inUTC(installer.Since), installer.item())
			}
			return
		}
		if info, err := os.Stderr.Stat(); err != nil || info.Mode()&os.ModeCharDevice == 0 {
			return
		}
		if installer == nil {
			fmt.Fprintln(os.Stderr, "Another run of Endstate uses the package managers. Waiting for it to end. Press Ctrl+C to stop.")
		} else {
			fmt.Fprintf(os.Stderr, "%s is still being %s, since %s. Waiting for it to end. Press Ctrl+C to stop.\n", terminal.Line(installer.title()), installer.doing(), installer.Since.Local().Format("15:04"))
		}
	}
}

// lookWithPackageManagers is usePackageManagers for a run that only looks, as `updates`
// and `scan`: every other command goes first. ctx ends when one wants the package managers.
func lookWithPackageManagers(emitter *events.Emitter, phase string) (ctx context.Context, release func(), failure *envelope.Error) {
	ctx, stop := context.WithCancel(context.Background())
	free, failure, _ := takePackageManagers(ctx, sayThatItWaits(emitter, phase), true)
	if failure != nil {
		stop()
		return nil, nil, failure
	}
	var watch sync.WaitGroup
	watch.Go(func() {
		defer stop()
		for !packageManagersWanted() {
			select {
			case <-ctx.Done():
				return
			case <-time.After(500 * time.Millisecond):
			}
		}
	})
	return ctx, func() { stop(); watch.Wait(); free() }, nil
}

// packageManagersWanted takes the second lock only as a reader, so that two looks at it
// at the same time do not see each other.
func packageManagersWanted() bool {
	if packageManagerLockPathFn() == "" {
		return false
	}
	wanted := flock.New(packageManagersWantedPath())
	defer wanted.Close()
	free, err := wanted.TryRLock()
	return err == nil && !free
}

// takePackageManagers calls waiting once when it has to wait, and once more for each installer that
// is in the way. It gives up, with ok false, when ctx ends first or with a failure when an installer
// takes long. With last, a command that waits goes before this one.
func takePackageManagers(ctx context.Context, waiting func(*installerFile), last bool) (release func(), failure *envelope.Error, ok bool) {
	use := packageManagers
	use.Lock()
	defer use.Unlock()
	// A validation run has its own package manager in its own folder.
	if use.commands == 0 && currentValidationMode == nil {
		if use.file, failure, ok = lockPackageManagers(ctx, waiting, last); !ok {
			return nil, failure, false
		}
	}
	use.commands++
	return sync.OnceFunc(func() {
		use.Lock()
		defer use.Unlock()
		if use.commands--; use.commands == 0 && use.file != nil {
			_ = use.file.Close()
			use.file = nil
		}
	}), nil, true
}

// lockPackageManagers returns no lock when the file cannot be used, because a broken
// lock must not stop a setup. The system frees the lock when the process ends. An installer can
// go on without the run that started it, so a free lock alone does not say that nothing works.
func lockPackageManagers(ctx context.Context, waiting func(*installerFile), last bool) (lock *flock.Flock, failure *envelope.Error, ok bool) {
	path := packageManagerLockPathFn()
	if path == "" || os.MkdirAll(filepath.Dir(path), 0o755) != nil {
		return nil, nil, true
	}
	lock = flock.New(path)
	wanted := flock.New(packageManagersWantedPath())
	defer wanted.Close()
	said := map[installerFile]bool{}
	for {
		free, err := lock.TryLock()
		// Only after the lock: the run that had it can have started its installer just before.
		installer := runningInstaller()
		if free && installer == nil && !(last && packageManagersWanted()) {
			return lock, nil, true
		}
		_ = lock.Close()
		if installer != nil && installer.takesLong() {
			return nil, installer.failure(), false
		}
		if err != nil && installer == nil {
			return nil, nil, true
		}
		var now installerFile // the app, whatever process it has now
		if installer != nil {
			now = installerFile{Source: installer.Source, Ref: installer.Ref, Since: installer.Since}
		}
		if !said[now] && (installer != nil || len(said) == 0) {
			said[now] = true
			waiting(installer)
		}
		if !last {
			_, _ = wanted.TryLock() // without it, a look for updates ends by itself
		}
		select {
		case <-ctx.Done():
			return nil, nil, false
		case <-time.After(250 * time.Millisecond):
		}
	}
}
