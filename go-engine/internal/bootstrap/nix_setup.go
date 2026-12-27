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
	"unicode"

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
	// SetupUnsupported: the official installer has no rules that the SELinux of
	// this system accepts, so it stopped before its daemon.
	SetupUnsupported SetupFailure = "unsupported"
	// SetupAccountUnknown: the system gives no name for the account of the person, and
	// the setup needs one. Nobody was asked for authorization.
	SetupAccountUnknown SetupFailure = "account_unknown"
	// SetupNoWinget: Endstate sets Chocolatey up through WinGet, and this computer has none. Nobody was asked.
	SetupNoWinget SetupFailure = "no_winget"
	// SetupFoundBroken: Chocolatey is on this computer and does not answer. Nobody was asked.
	SetupFoundBroken SetupFailure = "found_broken"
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
	// Failure is why this computer cannot start the setup before the person did something else, or "".
	Failure SetupFailure
	// Undo has the commands that take back the rights that the setup gives to the
	// account of the person. They last, so the person reads of them before. It is empty
	// for a setup that gives none.
	Undo []string
}

const (
	shPath        = "/bin/sh"
	sudoPath      = "/usr/bin/sudo"
	pkexecPath    = "/usr/bin/pkexec"
	dnfPath       = "/usr/bin/dnf5"
	zypperPath    = "/usr/bin/zypper"
	systemctlPath = "/usr/bin/systemctl"
	gpasswdPath   = "/usr/bin/gpasswd"
	setfaclPath   = "/usr/bin/setfacl"
	idPath        = "/usr/bin/id"
	// distroNixPath is where a distribution package puts Nix. The official
	// installer never writes there.
	distroNixPath = "/usr/bin/nix"
	// nixStateDir exists on every host with a usable store. Without it Nix falls
	// back to a store in the home directory, whose programs do not start.
	nixStateDir = "/nix/var/nix"
	// ostreeMarker exists on a system that boots from an image.
	ostreeMarker = "/run/ostree-booted"
	// transactionalUpdatePath exists on an openSUSE whose system is read-only.
	transactionalUpdatePath = "/usr/sbin/transactional-update"
	// installerNixPath and installerService are what the official installer writes.
	// The service comes last, after the rules for SELinux.
	installerNixPath = "/nix/var/nix/profiles/default/bin/nix"
	// InstallerRemoval is the installer's own command that takes its Nix away.
	InstallerRemoval = "sudo /nix/nix-installer uninstall"
	installerService = "/etc/systemd/system/nix-daemon.service"
	selinuxDir       = "/sys/fs/selinux"
	// openSUSE lets only the members of this group reach the daemon.
	nixUsersGroup = "nix-users"
	// openSUSENixStateDir is what nixStateDir is elsewhere. Its package makes no
	// folder below /nix: the daemon does, when it is first asked.
	openSUSENixStateDir = "/var/lib/nix/nix"
	openSUSENixSocket   = openSUSENixStateDir + "/daemon-socket"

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
	userName    func() string
	distroID    func() string
	exists      func(path string) bool
	dirHasFiles func(path string) bool
	lookPath    func(name string) (string, error)
	nixBin      func() string
	run         func(cmd *exec.Cmd) error
	sleep       func(time.Duration)
}

// linuxNixHostFn gives the host of this run. A test replaces it.
var linuxNixHostFn = newLinuxNixHost

func newLinuxNixHost() *linuxNixHost {
	return &linuxNixHost{
		isRoot:      func() bool { return os.Geteuid() == 0 },
		hasTerminal: func() bool { return isTerminal(os.Stdin) },
		userName:    func() string { return accountName(idPath) },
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

// accountName is the name that the system has for the user ID of this process, or "".
// $USER can say another one, and Go reads it when it knows no name for the ID. The program
// id also asks the directory service of an organisation.
func accountName(id string) string {
	out, err := exec.Command(id, "-un").Output()
	name := strings.TrimSuffix(string(out), "\n")
	if err != nil || strings.HasPrefix(name, "-") || strings.ContainsFunc(name, unicode.IsControl) {
		return ""
	}
	return name
}

// client is the Nix client of the engine, or "" without one. After a setup from a package
// it is the client of the package, whatever the PATH says: a stopped official installer
// leaves its own client first on the PATH, and that one has no daemon. An installer that
// finished wrote its service, and its client stays.
func (h *linuxNixHost) client() string {
	if p := os.Getenv("ENDSTATE_NIX_BIN"); p != "" {
		return p
	}
	if (h.packagedFedora() || h.packagedOpenSUSE()) && h.exists(distroNixPath) && !h.exists(installerService) {
		return distroNixPath
	}
	return h.nixBin()
}

// packagedFedora reports a Fedora that installs packages. A derivative has its
// own ID and its own repositories, so only Fedora itself counts.
func (h *linuxNixHost) packagedFedora() bool {
	return h.distroID() == "fedora" && !h.exists(ostreeMarker)
}

// fedoraPackages reports whether the setup is Fedora's own packages. A Nix that
// did not come from a package stays as it is: installing the packages over it
// would mix two installations in one store. A setup of the official installer that
// stopped at SELinux never worked, so the packages take its place.
func (h *linuxNixHost) fedoraPackages() bool {
	return h.packagedFedora() && (h.nixBin() == "" || h.exists(distroNixPath) || h.stoppedAtSELinux())
}

// openSUSEPackages reports whether the setup is openSUSE's own package. Tumbleweed
// and Slowroll have it, and Leap does not.
func (h *linuxNixHost) openSUSEPackages() bool {
	return h.packagedOpenSUSE() && (h.nixBin() == "" || h.exists(distroNixPath) || h.stoppedAtSELinux())
}

func (h *linuxNixHost) packagedOpenSUSE() bool {
	id := h.distroID()
	return (id == "opensuse-tumbleweed" || id == "opensuse-slowroll") && !h.exists(transactionalUpdatePath)
}

// openSUSECommands installs and starts the package, and gives the person the lasting
// right to reach the daemon: the group, which counts from the next sign-in on, and an
// entry in the access list of the socket's folder, which counts at once. Installed
// packages need no repository any more.
func (h *linuxNixHost) openSUSECommands(startDaemon string) (commands []string) {
	if !h.exists(distroNixPath) || !h.exists(setfaclPath) {
		// The update service of the desktop can hold the lock of zypper. zypper also
		// fails after an installation that worked, for example when another repository
		// does not answer, so the installed program decides.
		commands = append(commands, "/usr/bin/env ZYPP_LOCK_TIMEOUT=300 "+zypperPath+" --non-interactive install --no-recommends nix acl || /usr/bin/test -x "+distroNixPath)
	}
	commands = append(commands, startDaemon)
	person := h.person()
	if person == "" {
		return commands
	}
	return append(commands,
		gpasswdPath+" --add "+shellWord(person)+" "+nixUsersGroup,
		setfaclPath+" --modify "+shellWord("user:"+person+":x")+" "+openSUSENixSocket)
}

// person is the name of the account that gets the rights of openSUSECommands, or "" for
// root, which needs none, and for an account without a name.
func (h *linuxNixHost) person() string {
	if h.isRoot() {
		return ""
	}
	return h.userName()
}

// undo has the commands that take back the rights of openSUSECommands.
func (h *linuxNixHost) undo() []string {
	if !h.openSUSEPackages() {
		return nil
	}
	person := h.person()
	if person == "" {
		return nil
	}
	return []string{
		"sudo " + gpasswdPath + " --delete " + shellWord(person) + " " + nixUsersGroup,
		"sudo " + setfaclPath + " --remove " + shellWord("user:"+person) + " " + openSUSENixSocket,
	}
}

// shellWord is text as one word of a shell. A plain word stays readable.
func shellWord(text string) string {
	plain := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._:-", r)
	}
	if text != "" && !strings.ContainsFunc(text, func(r rune) bool { return !plain(r) }) {
		return text
	}
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}

// stoppedAtSELinux reports what a refused SELinux rule leaves behind: the client
// of the official installer without its service. A system without systemd never
// has the service, so it does not count.
func (h *linuxNixHost) stoppedAtSELinux() bool {
	return h.nixBin() == installerNixPath && !h.exists(installerService) && h.exists(selinuxDir) && h.exists(systemctlPath)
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
	case h.openSUSEPackages():
		return h.openSUSECommands(startDaemon)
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
	case h.packagedFedora(), h.packagedOpenSUSE():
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
		return Setup{Command: terminal, TerminalCommand: terminal, NeedsTerminal: true, Undo: h.undo()}
	}
	last := len(args) - 1
	return Setup{Command: strings.Join(args[:last], " ") + " '" + strings.ReplaceAll(args[last], "'", `'\''`) + "'", TerminalCommand: terminal, Undo: h.undo()}
}

func (h *linuxNixHost) install(stdin io.Reader, stdout, stderr io.Writer) error {
	if h.setup().NeedsTerminal {
		return &SetupError{Failure: SetupNotAuthorized, Err: errors.New("the setup needs a terminal")}
	}
	commands := h.privilegedCommands()
	if commands == nil {
		// The installer asks for the password itself, and its status does not tell a
		// refused one from a failed step. The answer that sudo gets here counts for it.
		var exit *exec.ExitError
		if !h.isRoot() {
			ask := exec.Command(sudoPath, shPath, "-c", ":")
			ask.Stdin, ask.Stdout, ask.Stderr = stdin, stdout, stderr
			if err := h.run(ask); errors.As(err, &exit) {
				return &SetupError{Failure: SetupNotAuthorized, Err: err}
			}
		}
		cmd := exec.Command(shPath, "-c", h.installerCommand())
		cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
		return h.explained(h.run(cmd))
	}
	if h.openSUSEPackages() && !h.isRoot() && h.userName() == "" {
		return &SetupError{Failure: SetupAccountUnknown, Err: errors.New("the system gives no name for this account")}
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
		return h.explained(&SetupError{Failure: privilegedFailure(args[0], err), Err: err})
	}
	return nil
}

// explained names the one failure that a repeated setup cannot repair.
func (h *linuxNixHost) explained(err error) error {
	var setupErr *SetupError
	if err == nil || errors.As(err, &setupErr) && setupErr.Failure != SetupFailed || h.fedoraPackages() || h.openSUSEPackages() || !h.stoppedAtSELinux() {
		return err
	}
	return &SetupError{Failure: SetupUnsupported, Err: err}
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
	bin := h.client()
	if bin == "" || !h.exists(nixStateDir) && !(bin == distroNixPath && h.exists(openSUSENixStateDir)) {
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
		if ok || h.client() == "" || attempt == attempts || time.Now().After(deadline) {
			return ok, err
		}
		h.sleep(pause)
	}
}
