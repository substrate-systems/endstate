// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package checkpoint names the moments between the steps that a restore must do in a
// fixed order. The engine does nothing with them. A test uses them to look at the disk
// as a stop at that moment would leave it, and to compare the order of the steps, which
// the disk cannot show.
package checkpoint

var observer func(step, path string)

// Reached says that the engine has just finished step for path.
func Reached(step, path string) {
	if observer != nil {
		observer(step, path)
	}
}

// Observe calls fn at every step until the returned function runs. It is for tests.
func Observe(fn func(step, path string)) (stop func()) {
	previous := observer
	observer = fn
	return func() { observer = previous }
}

var skipsFlush bool

// Flush runs flush, which brings a file or a folder to the disk. The engine always does.
func Flush(flush func() error) error {
	if skipsFlush {
		return nil
	}
	return flush()
}

// WithoutFlush lets Flush do nothing until the returned function runs. It is for tests: they look at
// the files, which are the same without a flush, and a test that stops at each step flushes thousands
// of times.
func WithoutFlush() (stop func()) {
	previous := skipsFlush
	skipsFlush = true
	return func() { skipsFlush = previous }
}
