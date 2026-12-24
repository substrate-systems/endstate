// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package durable

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
)

func TestWhileHeld(t *testing.T) {
	held, refused, other := errors.New("held"), errors.New("refused"), errors.New("other")
	patience := func(err error) time.Duration {
		return map[error]time.Duration{held: waitForHeld, refused: waitForRefused}[err]
	}
	for name, test := range map[string]struct {
		errs []error // one for each attempt; the last one stays
		want error
		max  time.Duration
	}{
		"let go after a moment": {[]error{held, held, nil}, nil, waitForHeld},
		"held for ever":         {[]error{held}, held, 2 * waitForHeld},
		"no right":              {[]error{refused}, refused, 2 * waitForRefused},
		"another error":         {[]error{other}, other, 0},
		"held, then refused":    {[]error{held, held, held, held, refused}, refused, waitForHeld},
	} {
		attempts, slept := 0, time.Duration(0)
		err := whileHeld(func() error {
			err := test.errs[min(attempts, len(test.errs)-1)]
			attempts++
			return err
		}, patience, func(d time.Duration) { slept += d })
		if err != test.want || slept > test.max {
			t.Errorf("%s: %v after %v", name, err, slept)
		}
	}
}

func TestAfterError(t *testing.T) {
	failed := errors.New("failed")
	if state, err := afterError(true, failed); state != NotDurable || err != failed || FlushFailed(err) {
		t.Errorf("the unfinished file is there: %v, %v", state, err)
	}
	if state, err := afterError(false, failed); state != Ambiguous || !errors.Is(err, ErrAmbiguous) || !errors.Is(err, failed) || !FlushFailed(err) {
		t.Errorf("the unfinished file is gone: %v, %v", state, err)
	}
}

func TestSyncNameFlushesTheParent(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "new")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	refused := false
	var flushed []string
	defer checkpoint.FlushInstead(func(path string, volume bool) error {
		flushed = append(flushed, path)
		if refused && path != folder {
			return os.ErrPermission
		}
		return nil
	})()
	if err := SyncName(folder); err != nil || len(flushed) != 1 || flushed[0] != filepath.Dir(folder) {
		t.Errorf("flushed %v, %v", flushed, err)
	}
	refused, flushed = true, nil
	if err := SyncName(folder); err != nil || len(flushed) != 2 || flushed[1] != folder {
		t.Errorf("without the right for the parent: flushed %v, %v", flushed, err)
	}
}
