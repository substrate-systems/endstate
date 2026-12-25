// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"errors"
	"io"
	"os"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/term"
)

// hideAt hides the terminal until shown runs. It is hidden between two questions too. No key
// suspends a program on Windows. Ctrl-Z ends the line there, as Enter does.
func hideAt(fd int, say io.Writer) (read reader, shown func(), err error) {
	console := windows.Handle(fd)
	var before uint32
	if err := windows.GetConsoleMode(console, &before); err != nil {
		return nil, nil, err
	}
	show := func() { _ = windows.SetConsoleMode(console, before) }
	released := holding(func(by os.Signal) {
		show()
		endBy(by) // nothing was written yet
	})
	shown = func() { show(); released() }
	if err := windows.SetConsoleMode(console, before&^windows.ENABLE_ECHO_INPUT); err != nil {
		shown()
		return nil, nil, err
	}
	return func(question string) (string, error) {
		if _, err := io.WriteString(say, question); err != nil {
			return "", err
		}
		password, err := term.ReadPassword(fd)
		if err != nil {
			time.Sleep(200 * time.Millisecond) // Ctrl-C ends the read, and its signal comes a moment later
			if errors.Is(err, io.EOF) {
				err = ErrNoPassword
			}
			return "", err
		}
		return string(password), nil
	}, shown, nil
}
