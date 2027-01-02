// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func personFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCopyPersonFile(t *testing.T) {
	path := personFile(t, "content")
	date := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(path, date, date); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	var bytesRead int64
	got, err := CopyPersonFile(context.Background(), path, &out, func(n int64) { bytesRead += n })
	if err != nil || out.String() != "content" || got.SHA256 != sha256.Sum256([]byte("content")) || got.Size != 7 || bytesRead != 7 || !got.Modified.Equal(date) {
		t.Errorf("got %+v, %v, %q", got, err, out.String())
	}
}

func TestCopyPersonFileRefuses(t *testing.T) {
	path := personFile(t, "content")
	link := path + " link"
	if err := os.Symlink(path, link); err != nil {
		t.Skip("this account cannot make links")
	}
	if _, err := CopyPersonFile(context.Background(), link, io.Discard, nil); !errors.Is(err, ErrLinkUnsupported) {
		t.Errorf("a link: %v", err)
	}
	if _, err := CopyPersonFile(context.Background(), filepath.Dir(path), io.Discard, nil); !errors.Is(err, ErrNoFile) {
		t.Errorf("a folder: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := CopyPersonFile(ctx, path, io.Discard, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("a stop: %v", err)
	}
	// The callers from before still refuse every link.
	if err := AtomicCopyFile(link, path+" copy", 0o644); !errors.Is(err, ErrLinkUnsupported) {
		t.Errorf("AtomicCopyFile: %v", err)
	}
	info, err := os.Lstat(link)
	if err != nil || !IsLinkOrReparse(info) || !LeadsElsewhere(link, info) {
		t.Errorf("the link is not taken for one: %v", err)
	}
}

type writer func([]byte) (int, error)

func (w writer) Write(p []byte) (int, error) { return w(p) }

func TestCopyPersonFileThatChanges(t *testing.T) {
	for name, change := range map[string]func(path string) error{
		"grows": func(path string) error {
			file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				return err
			}
			_, err = file.WriteString("more")
			return errors.Join(err, file.Close())
		},
		"same size": func(path string) error {
			return errors.Join(os.WriteFile(path, []byte("CONTENT"), 0o644), os.Chtimes(path, time.Now(), time.Now().Add(time.Hour)))
		},
	} {
		path := personFile(t, "content")
		done := false
		_, err := CopyPersonFile(context.Background(), path, writer(func(p []byte) (int, error) {
			if !done {
				done = true
				if err := change(path); err != nil {
					t.Fatal(err)
				}
			}
			return len(p), nil
		}), nil)
		if !errors.Is(err, ErrSourceChanged) {
			t.Errorf("%s: %v", name, err)
		}
	}
	path := personFile(t, "content")
	full := errors.New("full")
	_, err := CopyPersonFile(context.Background(), path, writer(func([]byte) (int, error) { return 0, full }), nil)
	var failed *WriteError
	if !errors.As(err, &failed) || !errors.Is(err, full) {
		t.Errorf("a full disk: %v", err)
	}
}
