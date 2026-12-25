//go:build linux

package dnf5

import (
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
		cmd := exec.CommandContext(ctx, executable, args...)
		cmd.Dir = dir
		// Inherited environment settings can change DNF5's repositories or RPM behaviour.
		cmd.Env = []string{"LANG=C", "PATH=/usr/sbin:/usr/bin:/sbin:/bin", "TMPDIR=" + dir}
		cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
		cmd.WaitDelay = 5 * time.Second
		if err := cmd.Run(); err != nil {
			return errors.Join(ctx.Err(), err)
		}
		return ctx.Err()
	}, nil
}

// HasKeys reports whether the RPM database has any signing key. A new system has none until
// DNF itself installs a package, and a replay then refuses every package. An unknown answer
// is true, because the replay still checks each signature.
func HasKeys(ctx context.Context) bool {
	const rpmkeys = "/usr/bin/rpmkeys"
	if native.CheckExecutable(rpmkeys) != nil {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, rpmkeys, "--list")
	cmd.Dir = "/"
	cmd.Env = []string{"LANG=C", "PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
	output, err := cmd.Output()
	return err != nil || strings.TrimSpace(string(output)) != ""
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
