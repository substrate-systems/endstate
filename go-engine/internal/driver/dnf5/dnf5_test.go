//go:build linux

package dnf5

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const storedInstall = `{
  "rpms": [
    {"nevra":"editor-1:2.1-3.arch64","action":"Install","reason":"User","repo_id":"@stored_transaction(main)","package_path":"./packages/editor.rpm"},
    {"nevra":"editor-lib-2.1-3.noarch","action":"Install","reason":"Dependency","repo_id":"@stored_transaction(main)","package_path":"./packages/editor-lib.rpm"}
  ],
  "version":"1.0"
}`

const storedRemove = `{"rpms":[{"nevra":"editor-1:2.1-3.arch64","action":"Remove","reason":"User","repo_id":"@System"}],"version":"1.0"}`

func TestCommitBindsTheRequestedPackagesAndTheirStagedPayloads(t *testing.T) {
	run := &fixtureRunner{store: storedInstall}
	tx, err := prepare(t.Context(), []string{"editor"}, false, run.command)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Close() })
	if len(tx.Packages) != 2 || tx.Packages[0].NEVRA != "editor-1:2.1-3.arch64" ||
		tx.Packages[0].Repository != "main" || tx.Packages[1].Reason != "Dependency" {
		t.Fatalf("package effects = %+v", tx.Packages)
	}
	again, err := prepare(t.Context(), []string{"editor"}, false, run.command)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = again.Close() })
	if tx.Digest != again.Digest || tx.state.dir == again.state.dir {
		t.Fatal("expected a stable digest independent of the private directory")
	}
	differentRequest, err := prepare(t.Context(), []string{"editor-lib", "editor"}, false, run.command)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = differentRequest.Close() })
	if tx.Digest == differentRequest.Digest || !slices.Equal(tx.Packages, differentRequest.Packages) {
		t.Fatal("expected the request to change the digest for identical effects")
	}
	if err := tx.Commit(t.Context(), "different consent"); err == nil {
		t.Fatal("replay accepted a different approval")
	}
	if err := os.WriteFile(filepath.Join(again.state.dir, "stored", "packages", "editor.rpm"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := again.Commit(t.Context(), again.Digest); err == nil {
		t.Fatal("replay accepted a changed RPM")
	}
	if run.replays != 0 {
		t.Fatalf("replayed %d times before consent and integrity checks passed", run.replays)
	}
	if err := tx.Commit(t.Context(), tx.Digest); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context(), tx.Digest); err == nil || run.replays != 1 {
		t.Fatalf("second replay error = %v, replay count = %d", err, run.replays)
	}
	dir := tx.state.dir
	if err := tx.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("private directory after Close: %v", err)
	}
}

func TestStoredPlansRejectEffectsOutsideTheirRequest(t *testing.T) {
	tests := []struct {
		name    string
		store   string
		request string
		remove  bool
	}{
		{"upgrade", strings.Replace(storedInstall, `"Install"`, `"Upgrade"`, 1), "editor", false},
		{"user-selected extra", strings.Replace(storedInstall, `"Dependency"`, `"User"`, 1), "editor", false},
		{"ambiguous architecture", strings.Replace(storedInstall, "editor-lib-2.1-3.noarch", "editor-2.1-3.noarch", 1), "editor", false},
		{"local origin", strings.Replace(storedInstall, "@stored_transaction(main)", "@stored_transaction(@commandline)", 1), "editor", false},
		{"requested package left out", strings.NewReplacer("editor-1:2.1", "editor-gtk-1:2.1", `"User"`, `"Dependency"`).Replace(storedInstall), "editor", false},
		{"external payload", strings.Replace(storedInstall, "./packages/editor.rpm", "/outside/editor.rpm", 1), "editor", false},
		{"unknown effect collection", strings.Replace(storedInstall, `"rpms"`, `"groups":[],"rpms"`, 1), "editor", false},
		{"wrong installed architecture", storedRemove, "editor-1:2.1-3.arch32", true},
		{"extra removal", strings.Replace(storedRemove, `"rpms":[`, `"rpms":[{"nevra":"editor-lib-2.1-3.noarch","action":"Remove","reason":"Dependency","repo_id":"@System"},`, 1), "editor-1:2.1-3.arch64", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run := &fixtureRunner{store: tt.store}
			tx, err := prepare(t.Context(), []string{tt.request}, tt.remove, run.command)
			if err == nil {
				_ = tx.Close()
				t.Fatal("expected the stored transaction to be rejected")
			}
			if len(run.storeArgs) == 0 {
				t.Fatalf("rejected before validating the stored transaction: %v", err)
			}
		})
	}
}

// The replay runs with administrator rights some time after the person approved the plan. A plan that
// another user could have changed since then, or that has a file more, must not start.
func TestCommitRefusesAPlanThatOthersCanReach(t *testing.T) {
	open := func(mode os.FileMode, path ...string) func(string) error {
		return func(dir string) error { return os.Chmod(filepath.Join(append([]string{dir}, path...)...), mode) }
	}
	for name, change := range map[string]func(dir string) error{
		"private folder": open(0o755),
		"plan folder":    open(0o770, "stored"),
		"package folder": open(0o777, "stored", "packages"),
		"package":        open(0o666, "stored", "packages", "editor.rpm"),
		"additional file": func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "stored", "packages", "other.rpm"), nil, 0o600)
		},
	} {
		t.Run(name, func(t *testing.T) {
			run := &fixtureRunner{store: storedInstall}
			tx, err := prepare(t.Context(), []string{"editor"}, false, run.command)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = tx.Close() })
			if err := change(tx.state.dir); err != nil {
				t.Fatal(err)
			}
			if err := tx.Commit(t.Context(), tx.Digest); err == nil || run.replays != 0 {
				t.Errorf("Commit() = %v after %d replays", err, run.replays)
			}
		})
	}
}

func TestReplayCanRequireReconciliationAndIsSingleUseAfterFailure(t *testing.T) {
	run := &fixtureRunner{store: storedRemove, replayErr: context.DeadlineExceeded}
	tx, err := prepare(t.Context(), []string{"editor-1:2.1-3.arch64"}, true, run.command)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Close() })
	if !slices.Contains(run.storeArgs, "--no-autoremove") || !slices.Contains(run.storeArgs, "--disable-repo=*") {
		t.Fatalf("unexpected removal arguments: %v", run.storeArgs)
	}
	err = tx.Commit(t.Context(), tx.Digest)
	if !errors.Is(err, ErrUncertain) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("replay error = %v, want uncertain and deadline", err)
	}
	if err := tx.Commit(t.Context(), tx.Digest); err == nil || run.replays != 1 {
		t.Fatalf("replay retries after uncertainty: %v, replay count = %d", err, run.replays)
	}
}

func TestVerifyExplicitZeroEpoch(t *testing.T) {
	const nevra = "orbit-quill-2~pre^git-4.arch64"
	const row = "orbit-quill-0:2~pre^git-4.arch64\t7\t9\n"
	effects := []Package{{NEVRA: nevra, Action: "Install"}}
	got, err := verifyInventory([]byte(row), effects)
	if err != nil || got[nevra] != "7:9" {
		t.Errorf("installed = %v, %v, want the approved NEVRA with instance 7:9", got, err)
	}
	if _, err := verifyInventory([]byte(row+nevra+"\t8\t9\n"), effects); err == nil {
		t.Error("accepted duplicate RPM instances")
	}
	effects[0].Action = "Remove"
	if _, err := verifyInventory([]byte(row), effects); err == nil {
		t.Error("verified removal of a package still installed")
	}
}

func TestUserOperandsCannotBecomeDNFOptionsOrLocalSources(t *testing.T) {
	for _, request := range []string{"--nogpgcheck", "editor.rpm", "https://example.invalid/editor.rpm", "@editors", "editor*"} {
		if _, err := validateRequests([]string{request}, false); err == nil {
			t.Errorf("accepted nonliteral install operand %q", request)
		}
	}
	if _, err := validateRequests([]string{"editor"}, true); err == nil {
		t.Error("accepted a name for removal without a complete NEVRA")
	}
}

type fixtureRunner struct {
	store     string
	storeArgs []string
	replays   int
	replayErr error
}

func (r *fixtureRunner) command(_ context.Context, dir string, args ...string) error {
	if !slices.Contains(args, "--setopt=localpkg_gpgcheck=1") || !slices.Contains(args, "--setopt=pkg_gpgcheck=1") {
		return errors.New("test runner requires package signature checks")
	}
	stored := filepath.Join(dir, "stored")
	if len(args) >= 2 && slices.Equal(args[len(args)-2:], []string{"replay", stored}) {
		if !slices.Contains(args, "--disable-repo=*") || slices.Contains(args, "--ignore-extras") {
			return errors.New("test runner requires strict stored-only replay")
		}
		r.replays++
		return r.replayErr
	}
	if !slices.Contains(args, "--store="+stored) {
		return errors.New("test runner permits only storing a transaction")
	}
	r.storeArgs = slices.Clone(args)
	if err := os.MkdirAll(filepath.Join(stored, "packages"), 0o700); err != nil {
		return err
	}
	for _, file := range []string{"editor.rpm", "editor-lib.rpm"} {
		if strings.Contains(r.store, "./packages/"+file) {
			if err := os.WriteFile(filepath.Join(stored, "packages", file), []byte(file), 0o600); err != nil {
				return err
			}
		}
	}
	return os.WriteFile(filepath.Join(stored, transactionFile), []byte(r.store), 0o600)
}
