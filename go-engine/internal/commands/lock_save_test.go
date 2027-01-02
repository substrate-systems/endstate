// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/lockedsave"
)

const inventedPassword = "Zwölf blue ladders 88"

// typed gives the password as the app does: one line on a standard input that is no terminal.
func typed(t *testing.T, password string, say io.Writer) lockedsave.Asker {
	t.Helper()
	path := filepath.Join(t.TempDir(), "input")
	if err := os.WriteFile(path, []byte(password+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = in.Close() })
	return lockedsave.AskAt(in, say)
}

func onlyInvented(content io.ReaderAt, size int64) error {
	start := make([]byte, 8)
	if _, err := content.ReadAt(start, 0); err != nil || string(start) != "invented" {
		return errors.New("something else")
	}
	return nil
}

// Each answer is also searched for the password.
func TestLockAndUnlockASave(t *testing.T) {
	folder := t.TempDir()
	path := func(name string) string { return filepath.Join(folder, name) }
	saved := []byte("invented content of a save")
	for name, content := range map[string][]byte{"save.endstate": saved, "other.endstate": []byte("a holiday photo")} {
		if err := os.WriteFile(path(name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var said bytes.Buffer
	run := func(call func(from, out string, asker lockedsave.Asker, check saveCheck) (*LockedSaveResult, *envelope.Error), from, out, password string, want envelope.ErrorCode) *LockedSaveResult {
		t.Helper()
		result, envErr := call(path(from), path(out), typed(t, password, &said), onlyInvented)
		var got envelope.ErrorCode
		if envErr != nil {
			got = envErr.Code
		}
		if got != want {
			t.Fatalf("%s to %s: %+v, want %q", from, out, envErr, want)
		}
		answer, err := json.Marshal(map[string]any{"data": result, "error": envErr})
		if err != nil {
			t.Fatal(err)
		}
		if text := string(answer) + said.String(); strings.Contains(text, "ladders") {
			t.Fatalf("the answer holds the password: %s", text)
		}
		return result
	}

	run(runLock, "save.endstate", "none.endstate", "", envelope.ErrSavePasswordMissing)
	run(runLock, "save.endstate", "short.endstate", "elevenchars", envelope.ErrSavePasswordTooShort)
	run(runLock, "save.endstate", "mark.endstate", "\ufeff"+inventedPassword, envelope.ErrSavePasswordNotText)
	run(runLock, "save.endstate", "locked.zip", inventedPassword, envelope.ErrManifestValidationError)
	run(runLock, "missing.endstate", "locked.endstate", inventedPassword, envelope.ErrManifestNotFound)
	run(runLock, "save.endstate", "no folder/locked.endstate", inventedPassword, envelope.ErrManifestWriteFailed)
	run(runLock, "save.endstate", "save.endstate", inventedPassword, envelope.ErrSaveOutputExists)
	run(runLock, "other.endstate", "photo.endstate", inventedPassword, envelope.ErrManifestParseError)
	locked := run(runLock, "save.endstate", "locked.endstate", inventedPassword, "")
	if locked.LockedSave != path("locked.endstate") || locked.ReadableCopy != path("save.endstate") || !strings.Contains(locked.Note, "older one") {
		t.Errorf("lock says %+v", locked)
	}
	run(runLock, "locked.endstate", "twice.endstate", inventedPassword, envelope.ErrSaveLocked)

	unlock := func(from, out string, asker lockedsave.Asker, check saveCheck) (*LockedSaveResult, *envelope.Error) {
		return runUnlock(from, out, asker, check, nil)
	}
	run(unlock, "save.endstate", "plain.endstate", inventedPassword, envelope.ErrSaveNotLocked)
	run(unlock, "locked.endstate", "plain", inventedPassword, envelope.ErrManifestValidationError)
	run(unlock, "locked.endstate", "save.endstate", inventedPassword, envelope.ErrSaveOutputExists)
	run(unlock, "locked.endstate", "plain.endstate", "", envelope.ErrSavePasswordMissing)
	run(unlock, "locked.endstate", "plain.endstate", "Zwölf red ladders 88", envelope.ErrSavePasswordWrong)
	// The other form of the accented letter, as another system types it.
	unlocked := run(unlock, "locked.endstate", "plain.endstate", strings.Replace(inventedPassword, "ö", "o\u0308", 1), "")
	if unlocked.LockedSave != path("locked.endstate") || unlocked.ReadableCopy != path("plain.endstate") {
		t.Errorf("unlock says %+v", unlocked)
	}
	if got, err := os.ReadFile(path("plain.endstate")); err != nil || !bytes.Equal(got, saved) {
		t.Errorf("unlocked: %q, %v", got, err)
	}
	entries, err := os.ReadDir(folder)
	if err != nil || len(entries) != 4 {
		t.Errorf("the folder holds %v, %v, want the two files, the locked and the unlocked one", entries, err)
	}
}

// The program refuses a locked save before the command. These readers see one too: a save can
// become locked after that, or be the baseline of a scheduled check.
func TestAReaderBehindTheCommandKnowsALockedSave(t *testing.T) {
	t.Setenv("ENDSTATE_STATE_ROOT", t.TempDir())
	for _, name := range []string{"save.endstate", "save.jsonc"} {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte("age-encryption.org/v1\n-> scrypt invented 18\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		for reader, read := range map[string]func() *envelope.Error{
			"plan": func() *envelope.Error { _, err := RunPlan(PlanFlags{Manifest: path}); return err },
			"plan --target": func() *envelope.Error {
				_, err := RunPlan(PlanFlags{Manifest: path, Target: "windows"})
				return err
			},
			"apply --install-added": func() *envelope.Error {
				_, err := RunApply(ApplyFlags{Manifest: path, DryRun: true, InstallAdded: "all"})
				return err
			},
			"capture --update": func() *envelope.Error {
				_, err := readSaveToUpdate(&CaptureFlags{Manifest: path, Update: true}, nil)
				return err
			},
			"verify":       func() *envelope.Error { _, err := RunVerify(VerifyFlags{Manifest: path}); return err },
			"rebuild":      func() *envelope.Error { _, err := RunRebuild(RebuildFlags{From: path, DryRun: true}); return err },
			"loadManifest": func() *envelope.Error { _, err := loadManifest(path); return err },
		} {
			if err := read(); err == nil || err.Code != envelope.ErrSaveLocked {
				t.Errorf("%s of %s: %+v, want SAVE_LOCKED", reader, name, err)
			}
		}
	}
}

func TestAReadableCopyThatStaysIsNamedWithTheReason(t *testing.T) {
	left := &lockedsave.LeftError{Paths: []string{"/disk/plain.endstate"}, Cause: errors.New("the disk is full")}
	envErr := lockedSaveError(fmt.Errorf("unlock: %w", left), "/disk/locked.endstate")
	detail, ok := envErr.Detail.(readableCopyLeft)
	if envErr.Code != envelope.ErrSaveReadableCopyLeft || !ok || len(detail.Paths) != 1 || detail.Reason.Code != envelope.ErrManifestWriteFailed {
		t.Errorf("%+v", envErr)
	}
}

func TestADiskErrorSaysNothingAboutTheContent(t *testing.T) {
	gone := &os.PathError{Op: "read", Path: "/disk/save", Err: errors.New("input/output error")}
	for want, err := range map[envelope.ErrorCode]error{
		envelope.ErrInternalError:       fmt.Errorf("%w: %w", errNoSave, gone),
		envelope.ErrPermissionDenied:    &os.PathError{Op: "open", Path: "/disk/save", Err: os.ErrPermission},
		envelope.ErrManifestWriteFailed: &os.PathError{Op: "write", Path: "/disk/new", Err: errors.New("no space left on device")},
		envelope.ErrSaveCostTooHigh:     lockedsave.ErrCostTooHigh,
		envelope.ErrSaveStopped:         lockedsave.ErrStopped,
		envelope.ErrManifestParseError:  fmt.Errorf("%w: cut", lockedsave.ErrDamaged),
	} {
		if got := lockedSaveError(err, "/disk/save"); got.Code != want {
			t.Errorf("%v: %+v, want %s", err, got, want)
		}
	}
}

// Three files that cannot be opened have one code. A program tells them apart by the reason and not by the words.
func TestAFileThatCannotBeOpenedHasAReason(t *testing.T) {
	for want, err := range map[string]error{
		"damaged":         fmt.Errorf("%w: cut", lockedsave.ErrDamaged),
		"locked_with_key": lockedsave.ErrForKey,
		"not_a_save":      fmt.Errorf("%w: cut", errNoSave),
	} {
		got := lockedSaveError(err, "/disk/save")
		if detail, _ := got.Detail.(map[string]string); got.Code != envelope.ErrManifestParseError || detail["reason"] != want {
			t.Errorf("%v: %+v, want the reason %s", err, got, want)
		}
	}
}

// A person reads what happened and what to do. The words of the system and of the library stand only in the
// detail.
func TestAPersonReadsPlainWords(t *testing.T) {
	technical := errors.New("chacha20poly1305: message authentication failed")
	refused := &os.PathError{Op: "mkdir", Path: "/disk/.endstate-unlock-0.tmp", Err: os.ErrPermission}
	for want, err := range map[string]error{
		"damaged or incomplete":                        fmt.Errorf("%w: %w", lockedsave.ErrDamaged, technical),
		"holds no save":                                fmt.Errorf("%w: %w", errNoSave, technical),
		"not allowed to write":                         refused,
		"not allowed to read":                          &os.PathError{Op: "open", Path: "/disk/save", Err: os.ErrPermission},
		"could not be read":                            &os.PathError{Op: "read", Path: "/disk/save", Err: technical},
		"could not be written":                         &os.LinkError{Op: "link", Old: "/disk/a", New: "/disk/b", Err: technical},
		"one of your own on the disk of this computer": &os.PathError{Op: "protect", Path: "/disk/a", Err: fmt.Errorf("%w: %w", lockedsave.ErrNotPrivate, technical)},
		"not allowed to write into the folder of the new file. A readable copy": &lockedsave.LeftError{Paths: []string{"/disk/a"}, Cause: refused},
	} {
		got := lockedSaveError(err, "/disk/save")
		detail, jsonErr := json.Marshal(got.Detail)
		if jsonErr != nil {
			t.Fatal(jsonErr)
		}
		if text := got.Message + got.Remediation; !strings.Contains(text, want) || strings.Contains(text, "chacha") || strings.Contains(text, "mkdir") || strings.Contains(text, "denied") || got.Remediation == "" {
			t.Errorf("%v: %q, %q", err, got.Message, got.Remediation)
		}
		if !strings.Contains(string(detail), "chacha") && !strings.Contains(string(detail), "permission denied") {
			t.Errorf("%v: the detail %s holds no reason", err, detail)
		}
	}
	if got := passwordInputError(technical); strings.Contains(got.Message, "chacha") || got.Remediation == "" {
		t.Errorf("%+v", got)
	}
}

func TestRootHearsToLeaveSudoOut(t *testing.T) {
	if root, person := ownFolder(true), ownFolder(false); !strings.HasPrefix(root, person) || !strings.Contains(root, "sudo") || strings.Contains(person, "sudo") {
		t.Errorf("%q and %q", root, person)
	}
}

func TestNoPasswordIsNoWrongOne(t *testing.T) {
	if got := passwordInputError(lockedsave.ErrNoPassword); got.Code != envelope.ErrSavePasswordMissing || !strings.Contains(got.Message, "No password came in") {
		t.Errorf("%+v", got)
	}
}

func TestThePlaceOfAReadableCopyIsCleanText(t *testing.T) {
	var said bytes.Buffer
	if err := tellAt(&said)("/disk/a\x1b]0;b\x07\nc.tmp"); err != nil {
		t.Fatal(err)
	}
	if text := said.String(); strings.ContainsAny(text, "\x1b\x07") || strings.Count(text, "\n") != 1 || !strings.Contains(text, "/disk/a") {
		t.Errorf("%q", text)
	}
	if err := tellAt(noReader{})("/disk/a"); err == nil {
		t.Error("nobody reads the place, and that is no error")
	}
}

type noReader struct{}

func (noReader) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestATerminalThatShowsThePasswordGetsAnAdvice(t *testing.T) {
	if got := passwordInputError(lockedsave.ErrPasswordShown); got.Code != envelope.ErrSavePasswordNotHidden || !strings.Contains(got.Message, "would show") || !strings.Contains(got.Remediation, "winpty") {
		t.Errorf("%+v", got)
	}
}
