//go:build linux

package dnf5

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// The text is that of rpmkeys: a short ID for a missing key, a fingerprint for one that is there.
func TestMissingKeysNamesTheKeysOfThePackages(t *testing.T) {
	const signed = "a.rpm:\n    Header OpenPGP DSA signature: NOTFOUND\n    Header OpenPGP V4 RSA/SHA256 signature, key ID "
	const unsigned = "a.rpm:\n    Header OpenPGP signature: NOTFOUND\n    Header SHA256 digest: OK\n"
	refused := exec.Command("go", "no-such-command").Run()
	if exit := (*exec.ExitError)(nil); !errors.As(refused, &exit) {
		t.Fatalf("no exit status to use: %v", refused)
	}
	for name, tc := range map[string]struct {
		system  string            // the answer about the packages, empty when RPM accepts them
		files   map[string]string // the answer with only the key of this file
		err     error             // that rpmkeys gives instead
		missing []string
		file    string
		refuses bool
	}{
		"the key is there":         {},
		"no rpmkeys to trust":      {err: errors.New("not the system's own")},
		"the distribution's key":   {system: signed + "0123abcd: NOKEY\n", files: map[string]string{"/keys/own": ""}, missing: []string{"0123abcd"}, file: "/keys/own"},
		"a file with another key":  {system: signed + "0123abcd: NOKEY\n", files: map[string]string{"/keys/own": signed + "0123abcd: NOKEY\n"}, missing: []string{"0123abcd"}},
		"no file at all":           {system: signed + "0123abcd: NOKEY\n", missing: []string{"0123abcd"}},
		"packages of two sources":  {system: signed + "4567cdef: NOKEY\n" + signed + "0123abcd: NOKEY\n", files: map[string]string{"/keys/own": signed + "4567cdef: NOKEY\n"}, missing: []string{"0123abcd", "4567cdef"}},
		"only one of two is there": {system: signed + "0123abcd: NOKEY\n", files: map[string]string{"/keys/own": signed + "4567cdef: NOKEY\n"}, missing: []string{"0123abcd"}, file: "/keys/own"},
		"a package without one":    {system: unsigned, refuses: true},
	} {
		t.Run(name, func(t *testing.T) {
			before := rpmkeys
			t.Cleanup(func() { rpmkeys = before })
			imported := ""
			rpmkeys = func(_ context.Context, args ...string) (string, error) {
				if tc.err != nil {
					return "", tc.err
				}
				own := slices.Contains(args, "--dbpath")
				if i := slices.Index(args, "--import"); i >= 0 {
					if !own {
						t.Fatalf("a key for the system itself: %q", args)
					}
					imported = args[i+1]
					return "", nil
				}
				answer := tc.system
				if own {
					answer = tc.files[imported]
				}
				if answer == "" {
					return "a.rpm:\n    Header OpenPGP V4 RSA/SHA256 signature, key fingerprint: 0123abcd: OK\n", nil
				}
				return answer, refused
			}
			tx, err := prepare(t.Context(), []string{"editor"}, false, (&fixtureRunner{store: storedInstall}).command)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Close()
			var files []string
			for file := range tc.files {
				files = append(files, file)
			}
			missing, file, err := tx.MissingKeys(t.Context(), files)
			if !slices.Equal(missing, tc.missing) || file != tc.file || errors.Is(err, ErrSignature) != tc.refuses || !tc.refuses && err != nil {
				t.Errorf("missing %q, file %q, %v", missing, file, err)
			}
			if err := tx.Commit(t.Context(), tx.Digest); err != nil && strings.Contains(err.Error(), "files") {
				t.Errorf("the check left something in the approved files: %v", err)
			}
		})
	}
}
