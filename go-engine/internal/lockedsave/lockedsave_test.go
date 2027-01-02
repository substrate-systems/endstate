// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	agetest "c2sp.org/CCTV/age"
	"filippo.io/age"
	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
)

const (
	password = "Vier Wörter ohne Bezug"
	lowCost  = 10
	part     = 64 << 10  // of the content
	sealed   = part + 16 // the same part in the file
	keyNonce = 16        // between the header and the first part
)

func anySave(io.ReaderAt, int64) error { return nil }

// lockedFile gives the path of a locked file with this content. The source, a.endstate, is beside it.
func lockedFile(t *testing.T, content []byte) string {
	t.Helper()
	folder := t.TempDir()
	from, out := filepath.Join(folder, "a.endstate"), filepath.Join(folder, "b.endstate")
	write(t, from, content)
	if err := lock(from, out, password, lowCost, anySave); err != nil {
		t.Fatal(err)
	}
	return out
}

func write(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func pattern(size int) []byte {
	content := make([]byte, size)
	for i := range content {
		content[i] = byte(i>>16 ^ i>>8 ^ i)
	}
	return content
}

func open(file []byte, password string) ([]byte, error) {
	content, size, err := Open(bytes.NewReader(file), int64(len(file)), password)
	if err != nil {
		return nil, err
	}
	return io.ReadAll(io.NewSectionReader(content, 0, size))
}

// unlockFails wants one of these errors, no file at any time, and no word of the password.
func unlockFails(t *testing.T, name string, file []byte, password string, want ...error) {
	t.Helper()
	from, target := filepath.Join(t.TempDir(), "in"), t.TempDir()
	write(t, from, file)
	opened := watch(t)
	err := Unlock(from, filepath.Join(target, "out.endstate"), password, anySave, nil)
	if !oneOf(err, want) {
		t.Errorf("%s: %v, and not one of %v", name, err, want)
	} else if password != "" && strings.Contains(err.Error(), password) {
		t.Errorf("%s: the error holds the password", name)
	}
	if left := names(t, target); len(left) != 0 || len(opened()) != 0 {
		t.Errorf("%s: a file was written: %v, %v", name, left, opened())
	}
}

func oneOf(err error, want []error) bool {
	for _, one := range want {
		if errors.Is(err, one) {
			return true
		}
	}
	return false
}

func names(t *testing.T, folder string) (names []string) {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestTheSameBytesComeBack(t *testing.T) {
	for _, size := range []int{0, 1, part - 1, part, part + 1, 2 * part, 3*part + 7} {
		content := pattern(size)
		locked := lockedFile(t, content)
		if source := read(t, filepath.Join(filepath.Dir(locked), "a.endstate")); !bytes.Equal(source, content) {
			t.Errorf("%d bytes: the source changed", size)
		}
		out := filepath.Join(t.TempDir(), "out.endstate")
		if err := Unlock(locked, out, password, anySave, nil); err != nil || !bytes.Equal(read(t, out), content) {
			t.Errorf("%d bytes: %v, or another content", size, err)
		}
	}
}

func TestLockWritesTheFormatWithItsCost(t *testing.T) {
	folder := t.TempDir()
	from, out := filepath.Join(folder, "a"), filepath.Join(folder, "b.endstate")
	write(t, from, []byte("content"))
	var opened, ended runtime.MemStats
	stop := checkpoint.Observe(func(step, _ string) {
		if step == "opened" {
			runtime.ReadMemStats(&opened)
		}
	})
	defer stop()
	if err := Lock(from, out, password, anySave); err != nil {
		t.Fatal(err)
	}
	// A lack of memory in the work on the password would leave the file, should the work come after it.
	if runtime.ReadMemStats(&ended); opened.TotalAlloc < 512<<20 || ended.TotalAlloc-opened.TotalAlloc > 16<<20 {
		t.Errorf("%d bytes before the file was made, and %d after it", opened.TotalAlloc, ended.TotalAlloc-opened.TotalAlloc)
	}
	header := regexp.MustCompile(`^age-encryption\.org/v1\n-> scrypt [A-Za-z0-9+/]{22} 18\n[A-Za-z0-9+/]{43}\n--- [A-Za-z0-9+/]{43}\n`)
	if file := read(t, out); !header.Match(file) {
		t.Errorf("%q", file)
	}
	if content, err := open(read(t, out), password); err != nil || string(content) != "content" {
		t.Errorf("%q, %v", content, err)
	}
}

func TestALockedSaveIsKnownByItsFirstLine(t *testing.T) {
	const ordinary = "PK\x03\x04 an ordinary save, longer than the first line"
	for content, want := range map[string]bool{
		"":                                false,
		"age-encryption.org/v1":           false,
		"age-encryption.org/v1\n":         true,
		"age-encryption.org/v1\n-> x\n":   true,
		"age-encryption.org/v1\r\n-> x\n": false,
		"age-encryption.org/v2\n-> x\n":   false,
		ordinary:                          false,
	} {
		if locked, err := IsLocked(strings.NewReader(content)); err != nil || locked != want {
			t.Errorf("%q: %v, %v", content, locked, err)
		}
	}
	unlockFails(t, "an ordinary save", []byte(ordinary), password, ErrNotLocked)
}

// The files come from programs that share no code with the library here: rage in Rust, which chose
// 2^19 itself, and typage in TypeScript.
func TestFilesOfOtherPrograms(t *testing.T) {
	for _, name := range []string{"rage-0.13.0.age", "typage-0.4.0-cost-10.age", "typage-0.4.0-cost-20.age"} {
		content, err := open(read(t, filepath.Join("testdata", name)), password)
		if err != nil || string(content) != "written by another program\n" {
			t.Errorf("%s: %q, %v", name, content, err)
		}
	}
}

func TestPublicVectors(t *testing.T) {
	files, err := fs.Glob(agetest.Vectors, "*")
	if err != nil {
		t.Fatal(err)
	}
	tried := map[string]int{}
	for _, name := range files {
		vector, err := fs.ReadFile(agetest.Vectors, name)
		if err != nil {
			t.Fatal(err)
		}
		head, file, _ := bytes.Cut(vector, []byte("\n\n"))
		field := map[string]string{}
		for line := range strings.Lines(string(head)) {
			key, value, _ := strings.Cut(strings.TrimSpace(line), ": ")
			field[key] = value
		}
		if field["passphrase"] == "" || field["armored"] != "" || field["compressed"] != "" {
			continue // for a key, or not binary
		}
		tried[field["expect"]]++
		content, err := open(file, field["passphrase"])
		switch field["expect"] {
		case "success":
			if sum := sha256.Sum256(content); err != nil || hex.EncodeToString(sum[:]) != field["payload"] {
				t.Errorf("%s: %v", name, err)
			}
		case "no match":
			want := ErrPasswordWrong
			if name == "scrypt_uppercase" {
				want = ErrDamaged // it has no part for a password, so no other password helps
			}
			if !errors.Is(err, want) {
				t.Errorf("%s: %v", name, err)
			}
		default:
			if !oneOf(err, []error{ErrDamaged, ErrCostTooHigh, ErrNotLocked}) {
				t.Errorf("%s, %s: %v", name, field["expect"], err)
			}
		}
	}
	if tried["success"] == 0 || tried["no match"] == 0 || tried["header failure"] == 0 {
		t.Errorf("tried only %v", tried)
	}
}

func TestATooHighCostIsRefusedBeforeTheWork(t *testing.T) {
	file := read(t, lockedFile(t, []byte("content")))
	for _, cost := range []string{"21", "22", "30", "63", "99999999999999999999999"} {
		asks := bytes.Replace(file, []byte(" "+strconv.Itoa(lowCost)+"\n"), []byte(" "+cost+"\n"), 1)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		unlockFails(t, "2^"+cost, asks, password, ErrCostTooHigh)
		if runtime.ReadMemStats(&after); after.TotalAlloc-before.TotalAlloc > 16<<20 {
			t.Errorf("2^%s: it took %d bytes", cost, after.TotalAlloc-before.TotalAlloc)
		}
	}
}

func TestEachByteOfTheHeader(t *testing.T) {
	file := read(t, lockedFile(t, []byte("content")))
	var ends [4]int // of the first line, the salt and cost, the wrapped key, the mark of the header
	for i, end := 0, 0; i < len(ends); i++ {
		end += bytes.IndexByte(file[end:], '\n') + 1
		ends[i] = end
	}
	salt := ends[0] + len("-> scrypt ")
	for i := range ends[3] {
		changed := bytes.Clone(file)
		changed[i] ^= 1
		want := []error{ErrDamaged}
		if i < ends[0] {
			want = []error{ErrNotLocked}
		} else if i >= salt && i < ends[2] {
			// A changed letter can also be one that the format does not allow there.
			want = []error{ErrPasswordWrong, ErrDamaged}
		}
		unlockFails(t, "byte "+strconv.Itoa(i), changed, password, want...)
	}
	for name, i := range map[string]int{"salt": salt, "wrapped key": ends[1]} {
		changed := bytes.Clone(file)
		if changed[i] = 'A'; file[i] == 'A' {
			changed[i] = 'B'
		}
		unlockFails(t, name, changed, password, ErrPasswordWrong)
	}
}

func TestEachPartAndTheEnd(t *testing.T) {
	file := read(t, lockedFile(t, pattern(3*part+7)))
	start := len(file) - (3*sealed + 7 + 16)
	for _, at := range []int{start - keyNonce, start, start + sealed + 100, start + 3*sealed - 1, len(file) - 1} {
		changed := bytes.Clone(file)
		changed[at] ^= 1
		unlockFails(t, "changed byte "+strconv.Itoa(at), changed, password, ErrDamaged)
	}
	swapped := bytes.Clone(file)
	copy(swapped[start:], file[start+sealed:start+2*sealed])
	copy(swapped[start+sealed:], file[start:start+sealed])
	unlockFails(t, "two parts changed places", swapped, password, ErrDamaged)

	for _, border := range []int{start - keyNonce, start, start + sealed, start + 2*sealed, start + 3*sealed, len(file)} {
		for _, end := range []int{border - 1, border, border + 1} {
			if end < len(file) {
				unlockFails(t, "cut at "+strconv.Itoa(end), file[:end], password, ErrDamaged)
			}
		}
	}
	for _, end := range []int{0, 5, len(firstLine) - 1} {
		unlockFails(t, "cut at "+strconv.Itoa(end), file[:end], password, ErrDamaged)
	}
	unlockFails(t, "cut after the first line", file[:len(firstLine)], password, ErrDamaged)
	for _, more := range []int{1, 16, sealed} {
		unlockFails(t, strconv.Itoa(more)+" more bytes", append(bytes.Clone(file), make([]byte, more)...), password, ErrDamaged)
	}
	unlockFails(t, "the file twice", append(bytes.Clone(file), file...), password, ErrDamaged)
}

func TestThePassword(t *testing.T) {
	file := read(t, lockedFile(t, []byte("content")))
	if content, err := open(file, "Vier Wo\u0308rter ohne Bezug"); err != nil || string(content) != "content" {
		t.Errorf("the other form of the letter: %q, %v", content, err)
	}
	for _, wrong := range []string{"", "vier Wörter ohne Bezug", password + " ", password + "\n"} {
		unlockFails(t, strconv.Quote(wrong), file, wrong, ErrPasswordWrong)
	}
	unlockFails(t, "no text", file, "\xff\xfe", ErrPasswordText)

	folder := t.TempDir()
	from, out := filepath.Join(folder, "a"), filepath.Join(folder, "b.endstate")
	write(t, from, []byte("content"))
	for given, want := range map[string]error{
		"":                   ErrPasswordTooShort,
		"elf Zeichen":        ErrPasswordTooShort,
		"o\u0308lf Zeichen":  ErrPasswordTooShort, // one letter in two code points
		"Größe Ärger":        ErrPasswordTooShort, // 14 bytes
		"no text at all\xff": ErrPasswordText,
		"zwoelf Zeich\r":     ErrPasswordText,
		"zwoelf Zeich\r\n":   ErrPasswordText,
		"zwoelf\x00Zeich":    ErrPasswordText,
		"\ufeffzwoelf Zeich": ErrPasswordText,
		"zwoelf Zeich":       nil,
		" zwoelf Zeich ":     nil, // the spaces belong to it
		"öööö öööö öö":       nil,
	} {
		if err := lock(from, out, given, lowCost, anySave); !errors.Is(err, want) {
			t.Errorf("%q: %v", given, err)
		}
		if _, err := os.Lstat(out); (err == nil) != (want == nil) {
			t.Errorf("%q: a file, or none: %v", given, err)
		}
		_ = os.Remove(out)
	}
}

// Another age program can take an accented letter as two code points, or lock a file for a key.
func TestWhatAnotherProgramLocked(t *testing.T) {
	lockedFor := func(recipient age.Recipient) []byte {
		t.Helper()
		var file bytes.Buffer
		content, err := age.Encrypt(&file, recipient)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := content.Write([]byte("content")); err != nil {
			t.Fatal(err)
		}
		if err := content.Close(); err != nil {
			t.Fatal(err)
		}
		return file.Bytes()
	}
	typed := "Vier Wo\u0308rter ohne Bezug"
	byPassword, err := age.NewScryptRecipient(typed)
	if err != nil {
		t.Fatal(err)
	}
	byPassword.SetWorkFactor(lowCost)
	if content, err := open(lockedFor(byPassword), typed); err != nil || string(content) != "content" {
		t.Errorf("the letters as they were typed: %q, %v", content, err)
	}

	key, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	unlockFails(t, "a file for a key", lockedFor(key.Recipient()), password, ErrForKey)
	for _, name := range keyTypes {
		unlockFails(t, "a file for "+name, lockedFor(keyOfType(name)), password, ErrForKey)
	}
}

// keyOfType locks a file as for a key of this type. Nobody can open it.
type keyOfType string

func (name keyOfType) Wrap([]byte) ([]*age.Stanza, error) {
	return []*age.Stanza{{Type: string(name), Args: []string{"invented"}, Body: make([]byte, 32)}}, nil
}

// The text of an error can repeat a line of the file, and nobody prints the password by accident.
func TestTheTextOfAnError(t *testing.T) {
	file := append([]byte(firstLine+"-> "), bytes.Repeat([]byte{0xff}, 1<<20)...)
	if _, err := open(append(file, '\n'), password); !errors.Is(err, ErrDamaged) || len(err.Error()) > 1000 {
		t.Errorf("%d bytes: %.300s", len(err.Error()), err)
	}
	for _, format := range []string{"%v", "%+v", "%s", "%q"} {
		if text := fmt.Sprintf(format, passwordIdentity(password)); strings.Contains(text, "Bezug") {
			t.Errorf("%s: %s", format, text)
		}
	}
}

// A file that changes, or a disk that goes away, after Open gives the same errors as before it.
func TestAnErrorAfterTheOpening(t *testing.T) {
	file := read(t, lockedFile(t, pattern(3*part)))
	source := &faulty{bytes.NewReader(file), int64(len(file)), errors.New("pulled out")}
	content, size, err := Open(source, int64(len(file)), password)
	if err != nil {
		t.Fatal(err)
	}
	file[len(file)-1] ^= 1
	if _, err := content.ReadAt(make([]byte, 1), 0); err != nil { // so that the last part is not remembered
		t.Fatal(err)
	}
	if _, err := content.ReadAt(make([]byte, 1), size-1); !errors.Is(err, ErrDamaged) {
		t.Errorf("a change: %v", err)
	}
	source.from = 0
	if _, err := content.ReadAt(make([]byte, 1), part); !errors.Is(err, source.err) || errors.Is(err, ErrDamaged) {
		t.Errorf("a disk that is gone: %v", err)
	}
}

// A disk that is pulled out is no damaged file.
func TestAnErrorOfTheDisk(t *testing.T) {
	file := read(t, lockedFile(t, pattern(2*part)))
	pulled := errors.New("pulled out")
	for _, from := range []int64{0, 40, int64(len(file)) - 2*sealed, int64(len(file)) - 5} {
		_, _, err := Open(faulty{bytes.NewReader(file), from, pulled}, int64(len(file)), password)
		if !errors.Is(err, pulled) || errors.Is(err, ErrDamaged) {
			t.Errorf("from byte %d: %v", from, err)
		}
	}
}

type faulty struct {
	io.ReaderAt
	from int64
	err  error
}

func (f faulty) ReadAt(p []byte, offset int64) (int, error) {
	if offset+int64(len(p)) > f.from {
		return 0, f.err
	}
	return f.ReaderAt.ReadAt(p, offset)
}
