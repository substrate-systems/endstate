// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package distro reads the host Linux distribution's own package manager. It
// is read-only: it answers which packages the host already holds and which
// packages the user installed by hand. Endstate never installs through a
// distribution manager; those packages are source inventory and host
// equivalents only.
package distro

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
)

// Manager names one distribution package manager. The set is closed: it is the
// key set of a module's platforms.linux.equivalents and of a manifest's
// sourceInventory.
type Manager string

const (
	APT    Manager = "apt"
	DNF    Manager = "dnf"
	Pacman Manager = "pacman"
	Zypper Manager = "zypper"
)

// AliasSource names the package catalogue alias namespace that holds this
// manager's package names. The Debian and the RPM families each share one
// namespace across their managers.
func (m Manager) AliasSource() string {
	switch m {
	case APT:
		return "debian"
	case DNF, Zypper:
		return "rpm"
	case Pacman:
		return "arch"
	}
	return ""
}

// Managers returns the supported managers in a stable order.
func Managers() []Manager { return []Manager{APT, DNF, Pacman, Zypper} }

// IsManager reports whether name is a supported manager key.
func IsManager(name string) bool {
	for _, m := range Managers() {
		if string(m) == name {
			return true
		}
	}
	return false
}

// familyManagers maps os-release ID tokens to their manager. The os-release
// specification fixes ID and ID_LIKE as the identity of a distribution and its
// parents, so a derivative (Linux Mint, Rocky, Manjaro) resolves through
// ID_LIKE. A distribution outside this set has no supported manager.
var familyManagers = map[string]Manager{
	"debian": APT, "ubuntu": APT,
	"fedora": DNF, "rhel": DNF, "centos": DNF,
	"arch": Pacman,
	"suse": Zypper, "opensuse": Zypper, "opensuse-leap": Zypper, "opensuse-tumbleweed": Zypper, "sles": Zypper,
}

// ErrUnavailable means the host has no supported manager: the distribution is
// outside the supported set, os-release is unreadable, or the manager's query
// tool is not installed. Callers report it as an unavailable source, not an
// error and not an empty result.
var ErrUnavailable = errors.New("distribution package manager unavailable")

// Host runs the read-only manager queries. Both seams are injectable so tests
// never read the real os-release or spawn a real package tool.
type Host struct {
	ReadFile    func(path string) ([]byte, error)
	ExecCommand func(name string, args ...string) *exec.Cmd
}

// New returns a Host backed by the real file system and exec.Command.
func New() *Host { return &Host{ReadFile: os.ReadFile, ExecCommand: exec.Command} }

type Release struct {
	ID, Version string
	Manager     Manager
}

func ParseRelease(content []byte) Release {
	fields := map[string]string{}
	scanner := bufio.NewScanner(bytes.NewReader(content))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		fields[key] = strings.ToLower(strings.Trim(strings.TrimSpace(value), `"'`))
	}
	release := Release{ID: fields["ID"], Version: fields["VERSION_ID"]}
	candidates := append([]string{fields["ID"]}, strings.Fields(fields["ID_LIKE"])...)
	for _, id := range candidates {
		if m, ok := familyManagers[id]; ok {
			release.Manager = m
			break
		}
	}
	return release
}

// Manager reads os-release (the /etc copy, then the /usr/lib fallback the
// specification names) and returns the host's manager, or ErrUnavailable.
func (h *Host) Manager() (Manager, error) {
	release, err := h.Release()
	return release.Manager, err
}

func (h *Host) Release() (Release, error) {
	for _, path := range []string{"/etc/os-release", "/usr/lib/os-release"} {
		data, err := h.ReadFile(path)
		if err != nil {
			continue
		}
		if release := ParseRelease(data); release.Manager != "" {
			return release, nil
		}
		break
	}
	return Release{}, ErrUnavailable
}

// Installed gives the version of each of names that the host manager holds as
// installed, as the manager writes it. One query covers every name. A missing
// query tool returns ErrUnavailable.
func (h *Host) Installed(m Manager, names []string) (map[string]string, error) {
	out := map[string]string{}
	if len(names) == 0 {
		return out, nil
	}
	var name string
	var args []string
	switch m {
	case APT:
		// db:Status-Status separates "installed" from "config-files" (removed,
		// configuration kept), which dpkg-query -W alone also lists.
		name, args = "dpkg-query", append([]string{"-W", "-f", "${Package}\t${Version}\t${db:Status-Status}\n", "--"}, names...)
	case DNF, Zypper:
		name, args = "rpm", append([]string{"-q", "--qf", "%{NAME}\t%{VERSION}\n", "--"}, names...)
	case Pacman:
		name, args = "pacman", append([]string{"-Q", "--"}, names...)
	default:
		return nil, ErrUnavailable
	}
	stdout, err := h.run(true, name, args...)
	if err != nil {
		return nil, err
	}
	wanted := map[string]bool{}
	for _, n := range names {
		wanted[n] = true
	}
	for _, line := range lines(stdout) {
		fields := strings.Fields(line)
		if len(fields) < 2 || !wanted[fields[0]] || m == APT && fields[len(fields)-1] != "installed" {
			continue
		}
		out[fields[0]] = fields[1]
	}
	return out, nil
}

// ManualInstalls lists the packages the user installed explicitly, sorted and
// de-duplicated. Dependencies pulled in automatically are excluded by each
// manager's own bookkeeping.
func (h *Host) ManualInstalls(m Manager) ([]string, error) {
	var stdout string
	var err error
	switch m {
	case APT:
		stdout, err = h.run(false, "apt-mark", "showmanual")
	case DNF:
		stdout, err = h.run(false, "dnf", "repoquery", "--userinstalled", "--queryformat", "%{name}\n")
	case Pacman:
		stdout, err = h.run(false, "pacman", "-Qqe")
	default:
		return nil, ErrUnavailable
	}
	if err != nil {
		return nil, err
	}
	// dnf4 prints the queryformat escape literally where dnf5 expands it, so a
	// literal "\n" is a record separator here too.
	stdout = strings.ReplaceAll(stdout, `\n`, "\n")
	seen := map[string]bool{}
	var names []string
	for _, line := range lines(stdout) {
		fields := strings.Fields(line)
		if len(fields) != 1 || seen[fields[0]] {
			continue
		}
		seen[fields[0]] = true
		names = append(names, fields[0])
	}
	sort.Strings(names)
	return names, nil
}

// FlatpakInstallHint names the command that installs Flatpak on the host's
// distribution. Installing it needs root, which Endstate never takes, so the
// engine only shows this command.
func FlatpakInstallHint(m Manager) string {
	switch m {
	case APT:
		return "sudo apt install flatpak"
	case DNF:
		return "sudo dnf install flatpak"
	case Pacman:
		return "sudo pacman -S flatpak"
	case Zypper:
		return "sudo zypper install flatpak"
	default:
		return "Install Flatpak with your distribution's package manager"
	}
}

// run executes a query tool. With partialExit, a non-zero exit still returns
// stdout: rpm, dpkg-query and pacman exit non-zero when any named package is
// absent, and they still list the present ones. Without it a non-zero exit is
// a failed read.
func (h *Host) run(partialExit bool, name string, args ...string) (string, error) {
	cmd := h.ExecCommand(name, args...)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		var execErr *exec.Error
		if errors.As(err, &execErr) {
			return "", ErrUnavailable
		}
		var exitErr *exec.ExitError
		if !partialExit || !errors.As(err, &exitErr) {
			return "", fmt.Errorf("%s: %w", name, err)
		}
	}
	return stdout.String(), nil
}

func lines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}
