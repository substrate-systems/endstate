package dnf5

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

// ErrSignature means that a staged package has no signature that RPM can accept.
var ErrSignature = errors.New("RPM does not accept the signature of a package, so DNF5 would refuse it")

var missingKey = regexp.MustCompile(`(?m)\bkey (?:ID|fingerprint:) ([0-9A-Fa-f]{8,}): NOKEY\b`)

// MissingKeys names the keys that signed the staged packages and that the RPM database does not
// have. file is the one of keyFiles that has all of them, or empty. The check changes nothing:
// a file is tried in a database of its own. Without an rpmkeys that the system vouches for the
// answer is empty, because the replay checks each signature anyway.
func (tx *Transaction) MissingKeys(ctx context.Context, keyFiles []string) (missing []string, file string, err error) {
	state := tx.state
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.dir == "" {
		return nil, "", errors.New("DNF5 transaction is closed")
	}
	if state.remove {
		return nil, "", nil
	}
	packages, err := filepath.Glob(filepath.Join(state.dir, "stored", "packages", "*.rpm"))
	if err != nil || len(packages) == 0 {
		return nil, "", errors.New("DNF5 transaction is missing a staged RPM")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if missing, err = checkSignatures(ctx, nil, packages); err != nil || len(missing) == 0 {
		return nil, "", err
	}
	for _, candidate := range keyFiles {
		database, err := os.MkdirTemp(state.dir, "keys-")
		if err != nil {
			return missing, "", err
		}
		// Each of these alone could still name the keys of the system.
		own := []string{"--dbpath", database, "--define", "_keyring rpmdb", "--define", "_keyringpath " + database}
		if _, err := rpmkeys(ctx, append(slices.Clone(own), "--import", candidate)...); err != nil {
			continue
		}
		left, err := checkSignatures(ctx, own, packages)
		if err == nil && !slices.ContainsFunc(left, func(key string) bool { return slices.Contains(missing, key) }) {
			return missing, candidate, nil
		}
	}
	return missing, "", nil
}

func checkSignatures(ctx context.Context, options, packages []string) ([]string, error) {
	output, err := rpmkeys(ctx, slices.Concat(options, []string{"--checksig", "-v"}, packages)...)
	if err == nil {
		return nil, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if exit := (*exec.ExitError)(nil); !errors.As(err, &exit) {
		return nil, nil // rpmkeys did not run
	}
	var keys []string
	for _, match := range missingKey.FindAllStringSubmatch(output, -1) {
		keys = append(keys, match[1])
	}
	if len(keys) == 0 {
		return nil, ErrSignature
	}
	slices.Sort(keys)
	return slices.Compact(keys), nil
}
