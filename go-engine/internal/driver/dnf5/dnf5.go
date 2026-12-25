// Package dnf5 prepares and replays bounded RPM transactions with DNF5.
package dnf5

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver/native"
)

var (
	ErrUnavailable = errors.New("trusted system DNF5 is unavailable")
	ErrOffline     = errors.New("check pending offline updates before native replay")
	ErrPermission  = errors.New("DNF5 replay requires existing administrative privileges")
	ErrUncertain   = native.ErrUncertain
)

const (
	prepareTimeout = 5 * time.Minute
	replayTimeout  = 5 * time.Minute
)

type Package = native.Effect

// Transaction holds a single-use native plan. Treat Packages and Digest as read-only.
// Call Close to remove the staged files.
type Transaction struct {
	Packages []Package
	Digest   string
	state    *transactionState
}

type runCommand func(context.Context, string, ...string) error

type transactionState struct {
	mu        sync.Mutex
	dir       string
	run       runCommand
	requests  []string
	remove    bool
	plan      plan
	storeHash string
	attempted bool
}

// Prepare stores a transaction for catalogue package names or, for removal, exact installed NEVRAs.
func Prepare(ctx context.Context, names []string, remove bool) (*Transaction, error) {
	run, err := systemCommand()
	if err != nil {
		return nil, err
	}
	return prepare(ctx, names, remove, run)
}

func prepare(ctx context.Context, names []string, remove bool, run runCommand) (_ *Transaction, err error) {
	ctx, cancel := context.WithTimeout(ctx, prepareTimeout)
	defer cancel()
	requests, err := validateRequests(names, remove)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := privateTempDir()
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(dir))
		}
	}()

	store := filepath.Join(dir, "stored")
	args := commandOptions(dir)
	if remove {
		args = append(args, "--disable-repo=*", "remove", "--no-autoremove")
	} else {
		args = append(args, "--setopt=*.gpgkey=", "--setopt=*.pkg_gpgcheck=1", "install")
	}
	args = append(args, "--store="+store)
	args = append(args, requests...)
	if err := run(ctx, dir, args...); err != nil {
		err = fmt.Errorf("store DNF5 transaction: %w", err)
		if missing := notFound(err); !remove && missing != nil {
			return nil, &native.NotFound{Packages: missing, Said: err}
		}
		return nil, err
	}
	if _, missing := os.Lstat(store); !remove && errors.Is(missing, os.ErrNotExist) {
		return nil, errors.New("these packages are installed already, so there is nothing to install")
	}
	plan, storeHash, err := readPlan(ctx, store, requests, remove)
	if err != nil {
		return nil, err
	}
	return &Transaction{
		Packages: slices.Clone(plan.Packages),
		Digest:   plan.digest(),
		state: &transactionState{
			dir: dir, run: run, requests: requests, remove: remove, plan: plan, storeHash: storeHash,
		},
	}, nil
}

// Commit verifies the approved effects and staged payloads before invoking strict DNF5 replay.
// The command can fail after modifying the package database. Reconcile native state before a new attempt.
func (tx *Transaction) Commit(ctx context.Context, consentDigest string) error {
	if tx == nil || tx.state == nil {
		return errors.New("DNF5 transaction is unavailable")
	}
	state := tx.state
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.dir == "" || state.attempted {
		return errors.New("DNF5 transaction is closed or has already attempted replay")
	}
	if consentDigest != state.plan.digest() || consentDigest != tx.Digest ||
		!slices.Equal(tx.Packages, state.plan.Packages) {
		return errors.New("DNF5 transaction approval does not match the prepared effects")
	}
	ctx, cancel := context.WithTimeout(ctx, replayTimeout)
	defer cancel()
	store := filepath.Join(state.dir, "stored")
	current, storeHash, err := readPlan(ctx, store, state.requests, state.remove)
	if err != nil {
		return fmt.Errorf("verify DNF5 transaction files: %w", err)
	}
	if storeHash != state.storeHash || current.digest() != consentDigest {
		return errors.New("DNF5 transaction files changed after preparation")
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	state.attempted = true
	// Replay uses only the approved RPMs and the installed system repository.
	args := append(commandOptions(state.dir), "--disable-repo=*", "replay", store)
	if err := state.run(ctx, state.dir, args...); err != nil {
		if errors.Is(err, ErrPermission) || errors.Is(err, ErrOffline) {
			return err
		}
		return fmt.Errorf("%w: %w", ErrUncertain, err)
	}
	return nil
}

func (tx *Transaction) Close() error {
	if tx == nil || tx.state == nil {
		return nil
	}
	tx.state.mu.Lock()
	defer tx.state.mu.Unlock()
	if tx.state.dir == "" {
		return nil
	}
	if err := os.RemoveAll(tx.state.dir); err != nil {
		return err
	}
	tx.state.dir = ""
	return nil
}

var noMatch = regexp.MustCompile(`(?m)^\s*No match for argument: (\S+)$`)

// notFound are the packages that DNF5 names when no repository has them.
func notFound(err error) (names []string) {
	for _, found := range noMatch.FindAllStringSubmatch(err.Error(), -1) {
		names = append(names, found[1])
	}
	return names
}

func commandOptions(dir string) []string {
	return []string{
		"--no-plugins",
		"--assumeyes",
		"--setopt=assumeno=0",
		"--setopt=pkg_gpgcheck=1",
		"--setopt=localpkg_gpgcheck=1",
		// Native configuration may relax the solver or switch RPM into a test transaction.
		"--setopt=skip_broken=0",
		"--setopt=skip_unavailable=0",
		"--setopt=skip_system_repo_lock=0",
		"--setopt=tsflags=",
		"--setopt=logdir=" + dir,
	}
}

func privateTempDir() (string, error) {
	temp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return "", err
	}
	temp, err = filepath.Abs(temp)
	if err != nil {
		return "", err
	}
	for path := temp; ; path = filepath.Dir(path) {
		marker := filepath.Join(path, ".git")
		info, err := os.Stat(marker)
		if err == nil && info.IsDir() {
			_, err = os.Stat(filepath.Join(marker, "HEAD"))
		}
		if err == nil {
			return "", errors.New("DNF5 temporary directory must be outside a Git worktree")
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if path == filepath.Dir(path) {
			break
		}
	}
	return os.MkdirTemp(temp, "endstate-dnf5-")
}
