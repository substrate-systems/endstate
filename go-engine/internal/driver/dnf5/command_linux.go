//go:build linux

package dnf5

import (
	"bytes"
	"context"
	"errors"
	"github.com/Artexis10/endstate/go-engine/internal/driver/native"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func systemCommand() (runCommand, error) {
	executable, err := filepath.EvalSymlinks("/usr/bin/dnf5")
	if err != nil || !filepath.IsAbs(executable) {
		return nil, ErrUnavailable
	}
	if err := native.CheckExecutable(executable); err != nil {
		return nil, err
	}
	return func(ctx context.Context, dir string, args ...string) error {
		if len(args) >= 2 && args[len(args)-2] == "replay" && args[len(args)-1] == filepath.Join(dir, "stored") {
			if os.Geteuid() != 0 {
				return ErrPermission
			}
			// A successful replay can invalidate an already staged offline update.
			if _, err := os.Lstat("/system-update"); !errors.Is(err, os.ErrNotExist) {
				return ErrOffline
			}
			if entries, err := os.ReadDir("/usr/lib/sysimage/libdnf5/offline"); len(entries) > 0 || (err != nil && !errors.Is(err, os.ErrNotExist)) {
				return ErrOffline
			}
		}
		return runDNF(ctx, executable, dir, args)
	}, nil
}

func runDNF(ctx context.Context, executable, dir string, args []string) error {
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Dir = dir
	// Inherited environment settings can change DNF5's repositories or RPM behaviour.
	cmd.Env = []string{"LANG=C", "PATH=/usr/sbin:/usr/bin:/sbin:/bin", "TMPDIR=" + dir}
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 5 * time.Second
	// Files, because a program that a package starts could keep a pipe open after DNF5 ends.
	stdout, err := os.CreateTemp(dir, "stdout-")
	if err != nil {
		return err
	}
	defer stdout.Close()
	stderr, err := os.CreateTemp(dir, "stderr-")
	if err != nil {
		return err
	}
	defer stderr.Close()
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		words := lastPart(stderr)
		if len(bytes.TrimSpace(words)) == 0 {
			words = lastPart(stdout)
		}
		return native.Said("DNF5", errors.Join(ctx.Err(), err), words)
	}
	return ctx.Err()
}

func lastPart(file *os.File) []byte {
	info, err := file.Stat()
	if err != nil {
		return nil
	}
	const most = 16 << 10
	part := make([]byte, min(info.Size(), most))
	n, _ := file.ReadAt(part, info.Size()-int64(len(part)))
	part = part[:n]
	if info.Size() > most { // it can begin in the middle of an address, which then keeps its sign-in
		_, part, _ = bytes.Cut(part, []byte("\n"))
	}
	return part
}

// rpmkeys runs the distribution's own rpmkeys. Its answer is also valid with an error.
var rpmkeys = func(ctx context.Context, args ...string) (string, error) {
	const program = "/usr/bin/rpmkeys"
	if err := native.CheckExecutable(program); err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = "/"
	cmd.Env = []string{"LANG=C", "PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
	output, err := cmd.Output()
	return string(output), err
}

// FromPackage reports whether an installed package brought this file.
func FromPackage(ctx context.Context, file string) bool {
	const rpm = "/usr/bin/rpm"
	if native.CheckExecutable(rpm) != nil {
		return false
	}
	cmd := exec.CommandContext(ctx, rpm, "-qf", "--", file)
	cmd.Dir = "/"
	cmd.Env = []string{"LANG=C", "PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
	return cmd.Run() == nil
}

// Verify compares the installed package database with every approved effect.
func Verify(ctx context.Context, effects []Package) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	const rpm = "/usr/bin/rpm"
	if err := native.CheckExecutable(rpm); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, rpm, "-qa", "--qf", "%{NEVRA}\t%{DBINSTANCE}\t%{INSTALLTID}\n")
	cmd.Dir = "/"
	cmd.Env = []string{"LANG=C", "PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
	output, err := cmd.Output()
	if err != nil || len(output) == 0 {
		return nil, errors.New("cannot verify RPM inventory after native replay")
	}
	// A reinstall can have the same NEVRA. Bind undo to the RPM database
	// instance and installation transaction observed after replay.
	installed := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		row := strings.Split(line, "\t")
		if len(row) != 3 || row[0] == "" {
			return nil, errors.New("incomplete RPM inventory")
		}
		if _, duplicate := installed[row[0]]; duplicate {
			installed[row[0]] = ""
			continue
		}
		installed[row[0]] = row[1] + ":" + row[2]
	}
	identities := map[string]string{}
	for _, p := range effects {
		identity, found := installed[p.NEVRA]
		if found != (p.Action == "Install") {
			return nil, errors.New("RPM inventory differs from the native transaction")
		}
		if found {
			instance, tid, ok := strings.Cut(identity, ":")
			db, dbErr := strconv.ParseUint(instance, 10, 64)
			txn, txnErr := strconv.ParseUint(tid, 10, 64)
			if !ok || dbErr != nil || txnErr != nil || db == 0 || txn == 0 {
				return nil, errors.New("cannot establish the installed RPM identity")
			}
			identities[p.NEVRA] = identity
		}
	}
	return identities, nil
}
