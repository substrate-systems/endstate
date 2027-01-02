// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"errors"
	"io"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// hideAt hides the terminal until shown runs. It is hidden between two questions too. No key
// suspends a program on Windows. Ctrl-Z ends the line there, as Enter does.
//
// The mode changes only here and in shown. A change around each read could come after the one of Ctrl-C,
// and the shell would show nothing that is typed from then on.
func hideAt(stdin *os.File, say io.Writer) (read reader, shown func(), err error) {
	console := windows.Handle(stdin.Fd())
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
	hidden := before&^(windows.ENABLE_ECHO_INPUT|windows.ENABLE_LINE_INPUT|windows.ENABLE_VIRTUAL_TERMINAL_INPUT) | windows.ENABLE_PROCESSED_INPUT
	if err := windows.SetConsoleMode(console, hidden); err != nil {
		shown()
		return nil, nil, err
	}
	return func(question string) (string, error) {
		if _, err := io.WriteString(say, question); err != nil {
			return "", err
		}
		password, err := readTyped(stdin)
		if err != nil {
			time.Sleep(200 * time.Millisecond) // Ctrl-C can end the read, and its signal comes a moment later
		}
		if errors.Is(err, io.EOF) { // Ctrl-Z
			err = nil
			if password == "" {
				err = ErrNoPassword
			}
		}
		return password, err
	}, shown, nil
}
