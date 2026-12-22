// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
)

// SetupFailure names how a backend setup ended without a working backend.
type SetupFailure string

const (
	// SetupCancelled: the person closed the authorization window, and the desktop
	// says so. KDE's window reports SetupNotAuthorized instead.
	SetupCancelled SetupFailure = "cancelled"
	// SetupNotAuthorized: authorization was refused or could not be requested.
	SetupNotAuthorized SetupFailure = "not_authorized"
	// SetupBlocked: a system update that the next restart installs comes first.
	SetupBlocked SetupFailure = "blocked"
	// SetupUpdateStored: dnf holds a downloaded update that a normal restart
	// does not install.
	SetupUpdateStored SetupFailure = "update_stored"
	// SetupSourcesUnavailable: the distribution's repositories do not offer the
	// packages, or cannot be reached. Nobody was asked for authorization.
	SetupSourcesUnavailable SetupFailure = "sources_unavailable"
	// SetupFailed: the authorized step itself failed.
	SetupFailed SetupFailure = "failed"
)

// SetupError is a setup that ended early, with the reason a caller can report.
type SetupError struct {
	Failure SetupFailure
	Err     error
}

func (e *SetupError) Error() string { return e.Err.Error() }

func (e *SetupError) Unwrap() error { return e.Err }

// Setup describes how this host gets a backend.
type Setup struct {
	// Command is the exact command the engine would run.
	Command string
	// TerminalCommand does the same for a person who runs it in a terminal.
	TerminalCommand string
	// NeedsTerminal means the engine cannot run the setup from this process.
	NeedsTerminal bool
}

const (
	shPath        = "/bin/sh"
	sudoPath      = "/usr/bin/sudo"
	pkexecPath    = "/usr/bin/pkexec"
	dnfPath       = "/usr/bin/dnf5"
	systemctlPath = "/usr/bin/systemctl"
	// distroNixPath is where a distribution package puts Nix. The official
	// installer never writes there.
	distroNixPath = "/usr/bin/nix"
	// nixStateDir exists on every host with a usable store. Without it Nix falls
	// back to a store in the home directory, whose programs do not start.
	nixStateDir = "/nix/var/nix"
	// ostreeMarker exists on a system that boots from an image.
	ostreeMarker = "/run/ostree-booted"

	// stepFailedExit is the status of a privileged step that ran and failed.
	// pkexec uses 126 and 127 for its own outcomes and sudo uses 1, so the step
	// must never return those itself.
	stepFailedExit = 3

	storeProbeTimeout  = 15 * time.Second
	sourceCheckTimeout = 5 * time.Minute
)

var fedoraNixPackages = []string{"nix", "nix-daemon"}

// linuxNixHost sets up Nix on a Linux host. Every read of the host and every
// process goes through a field, so tests never touch the real system.
type linuxNixHost struct {
	isRoot      func() bool
	hasTerminal func() bool
	distroID    func() string
	exists      func(path string) bool
	dirHasFiles func(path string) bool
	lookPath    func(name string) (string, error)
	nixBin      func() string
	run         func(cmd *exec.Cmd) error
	sleep       func(time.Duration)
}

func newLinuxNixHost() *linuxNixHost {
	return &linuxNixHost{
		isRoot:      func() bool { return os.Geteuid() == 0 },
		hasTerminal: func() bool { return isTerminal(os.Stdin) },
		distroID: func() string {
			release, err := distro.New().Release()
			if err != nil {
				return ""
			}
			return release.ID
		},
		exists: func(path string) bool { _, err := os.Lstat(path); return err == nil },
		dirHasFiles: func(path string) bool {
			entries, _ := os.ReadDir(path)
			return len(entries) > 0
		},
		lookPath: exec.LookPath,
		nixBin:   func() string { return resolveBin(BackendNix) },
		run:      func(cmd *exec.Cmd) error { return runInstallerCommandFn(cmd) },
		sleep:    time.Sleep,
	}
}

// packagedFedora reports a Fedora that installs packages. A derivative has its
// own ID and its own repositories, so only Fedora itself counts.
func (h *linuxNixHost) packagedFedora() bool {
	return h.distroID() == "fedora" && !h.exists(ostreeMarker)
}

// fedoraPackages reports whether the setup is Fedora's own packages. A Nix that
// did not come from a package stays as it is: installing the packages over it
// would mix two installations in one store.
func (h *linuxNixHost) fedoraPackages() bool {
	return h.packagedFedora() && (h.nixBin() == "" || h.exists(distroNixPath))
}

// privilegedCommands lists the commands that the setup runs as root, or nil when
// the official installer does the setup. Absolute paths keep a file that the
// person can write out of a root process. dnf leaves installed packages alone,
// so the step also finishes a setup that stopped before the daemon started. The
// service is enabled, never the socket: SELinux stops the socket from listening
// on Fedora.
func (h *linuxNixHost) privilegedCommands() []string {
	startDaemon := systemctlPath + " enable --now nix-daemon.service"
	switch {
	case h.fedoraPackages():
		return []string{dnfPath + " install -y --repo=fedora,updates " + strings.Join(fedoraNixPackages, " "), startDaemon}
	case h.nixBin() != "":
		// The official installer repairs nothing over its own receipt.
		return []string{startDaemon}
	default:
		return nil
	}
}

// installerCommand is the official installer through a downloader the host has.
func (h *linuxNixHost) installerCommand() string {
	if _, err := h.lookPath("curl"); err != nil {
		if _, err := h.lookPath("wget"); err == nil {
			return `wget -qO- https://install.determinate.systems/nix | sh -s -- install --no-confirm`
		}
	}
	return InstallerCommand(BackendNix)
}

// privilegedArgs is the one privileged call for commands, or nil when this
// process cannot make it.
func (h *linuxNixHost) privilegedArgs(commands []string) []string {
	script := fmt.Sprintf("%s || exit %d", strings.Join(commands, " && "), stepFailedExit)
	switch {
	case h.isRoot():
		return []string{shPath, "-c", script}
	case h.hasTerminal():
		return []string{sudoPath, shPath, "-c", script}
	case h.packagedFedora():
		// The internal agent asks on the controlling terminal, which nobody
		// watches when the engine was started without one.
		return []string{pkexecPath, "--disable-internal-agent", shPath, "-c", script}
	default:
		return nil
	}
}

func (h *linuxNixHost) setup() Setup {
	commands := h.privilegedCommands()
	if commands == nil {
		command := h.installerCommand()
		return Setup{Command: command, TerminalCommand: command, NeedsTerminal: !h.isRoot() && !h.hasTerminal()}
	}
	terminal := "sudo " + strings.Join(commands, " && sudo ")
	args := h.privilegedArgs(commands)
	if args == nil {
		return Setup{Command: terminal, TerminalCommand: terminal, NeedsTerminal: true}
	}
	last := len(args) - 1
	return Setup{Command: strings.Join(args[:last], " ") + " '" + args[last] + "'", TerminalCommand: terminal}
}

func (h *linuxNixHost) install(stdin io.Reader, stdout, stderr io.Writer) error {
	if h.setup().NeedsTerminal {
		return &SetupError{Failure: SetupNotAuthorized, Err: errors.New("the setup needs a terminal")}
	}
	commands := h.privilegedCommands()
	if commands == nil {
		cmd := exec.Command(shPath, "-c", h.installerCommand())
		cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
		return h.run(cmd)
	}
	if h.fedoraPackages() {
		if err := h.checkFedoraPackages(stderr); err != nil {
			return err
		}
	}
	args := h.privilegedArgs(commands)
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	if err := h.run(cmd); err != nil {
		return &SetupError{Failure: privilegedFailure(args[0], err), Err: err}
	}
	return nil
}

// privilegedFailure separates an authorization that did not happen from a step
// that ran and failed.
func privilegedFailure(program string, err error) SetupFailure {
	code := -1
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if program != shPath {
		return SetupNotAuthorized // pkexec or sudo is missing
	}
	switch {
	case program == pkexecPath && code == 126:
		return SetupCancelled
	case program == pkexecPath && code == 127, program == sudoPath && code == 1:
		return SetupNotAuthorized
	default:
		return SetupFailed
	}
}

// checkFedoraPackages stops a step that cannot succeed before anyone is asked
// for a password. It runs without privilege.
func (h *linuxNixHost) checkFedoraPackages(stderr io.Writer) error {
	// A package transaction invalidates an update that waits.
	if h.exists("/system-update") || h.exists("/etc/system-update") {
		return &SetupError{Failure: SetupBlocked, Err: errors.New("a system update waits for a restart")}
	}
	if h.dirHasFiles("/usr/lib/sysimage/libdnf5/offline") {
		return &SetupError{Failure: SetupUpdateStored, Err: errors.New("dnf holds a downloaded system update")}
	}
	ctx, cancel := context.WithTimeout(context.Background(), sourceCheckTimeout)
	defer cancel()
	args := append([]string{"--refresh", "--repo=fedora,updates", "repoquery", "--available", "--queryformat", "%{name}\n"}, fedoraNixPackages...)
	cmd := exec.CommandContext(ctx, dnfPath, args...)
	cmd.WaitDelay = 5 * time.Second
	var found bytes.Buffer
	cmd.Stdout, cmd.Stderr = &found, stderr
	if err := h.run(cmd); err != nil {
		return &SetupError{Failure: SetupSourcesUnavailable, Err: fmt.Errorf("the package repositories did not answer: %w", err)}
	}
	// dnf exits 0 when it knows no such package.
	offered := map[string]bool{}
	for _, name := range strings.Fields(found.String()) {
		offered[name] = true
	}
	for _, name := range fedoraNixPackages {
		if !offered[name] {
			return &SetupError{Failure: SetupSourcesUnavailable, Err: fmt.Errorf("the package repositories do not offer %s", name)}
		}
	}
	return nil
}

// present reports whether the store that the engine uses answers, through the
// daemon or directly on a single-user installation. The client alone proves
// nothing: it runs while the daemon is stopped, and every install then fails.
func (h *linuxNixHost) present() (bool, error) {
	bin := h.nixBin()
	if bin == "" || !h.exists(nixStateDir) {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "store", "info", "--extra-experimental-features", "nix-command")
	cmd.WaitDelay = time.Second
	if err := h.run(cmd); err != nil {
		return false, err
	}
	return true, nil
}

// verify is present with a short wait for a daemon that is still starting.
func (h *linuxNixHost) verify() (bool, error) {
	const attempts, pause = 20, 500 * time.Millisecond
	deadline := time.Now().Add(storeProbeTimeout)
	for attempt := 1; ; attempt++ {
		ok, err := h.present()
		if ok || h.nixBin() == "" || attempt == attempts || time.Now().After(deadline) {
			return ok, err
		}
		h.sleep(pause)
	}
}
