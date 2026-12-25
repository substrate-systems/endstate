// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package lockedsave

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

// noPause is said to a person who presses Ctrl-Z or another key for it.
const noPause = "You cannot suspend Endstate at this question. Ctrl-C ends it. Type the whole password again."

// hiddenTerminal shows nothing that a person types. It takes each key at once, so no half password waits
// in the terminal, where a shell would read and show it when the program is stopped. The key that suspends
// a program, normally Ctrl-Z, is one like the others. It would give the terminal back to the shell, which
// shows again what is typed, also for a moment after fg.
//
// SIGTSTP from another program stops this one as usual. A handler for it would have to stop the program
// itself, and that stop can come after fg, when no shell notices it.
type hiddenTerminal struct {
	fd             int
	say            io.Writer
	before, hidden unix.Termios
	lock           sync.Mutex     // held while the terminal changes
	goesOn         chan os.Signal // after a pause
}

// hideAt hides the terminal until shown runs. It is hidden between two questions too.
func hideAt(fd int, say io.Writer) (read reader, shown func(), err error) {
	h := &hiddenTerminal{fd: fd, say: say, goesOn: make(chan os.Signal, 1)}
	if err := h.waitForForeground(); err != nil { // before that, the terminal is as the shell needs it
		return nil, nil, err
	}
	before, err := unix.IoctlGetTermios(fd, getTerminal)
	if err != nil {
		return nil, nil, err
	}
	h.before, h.hidden = *before, *before
	h.hidden.Lflag &^= unix.ECHO | unix.ICANON | unix.IEXTEN
	h.hidden.Lflag |= unix.ISIG
	h.hidden.Iflag |= unix.ICRNL
	h.hidden.Cc[unix.VMIN], h.hidden.Cc[unix.VTIME] = 0, 0 // a read never waits
	for _, key := range suspendKeys {
		h.hidden.Cc[key] = noKey
	}

	released := holding(func(by os.Signal) {
		h.lock.Lock()
		h.show(setTerminalAndForget)
		endBy(by) // nothing was written yet
	})
	signal.Notify(h.goesOn, unix.SIGCONT)
	shown = func() {
		h.lock.Lock()
		h.show(setTerminal)
		h.lock.Unlock()
		signal.Stop(h.goesOn)
		released()
	}
	if err := unix.IoctlSetTermios(fd, setTerminalAndForget, &h.hidden); err != nil {
		shown()
		return nil, nil, err
	}
	return h.read, shown, nil
}

// show gives the terminal back as it was. In the background it belongs to the shell.
func (h *hiddenTerminal) show(how uint) {
	if h.inForeground() {
		_ = unix.IoctlSetTermios(h.fd, how, &h.before)
	}
}

func (h *hiddenTerminal) inForeground() bool {
	group, err := unix.IoctlGetInt(h.fd, unix.TIOCGPGRP)
	return err != nil || group == unix.Getpgrp() // an error: no shell shares this terminal, or it is closed
}

// waitForForeground stops the program as the system does with one that reads in the background, until
// the person gives it the terminal with fg. The system itself would stop it inside the call for the
// terminal, and again before it hears a signal that came in the meantime.
func (h *hiddenTerminal) waitForForeground() error {
	for range 50 {
		if h.inForeground() {
			return nil
		}
		_ = unix.Kill(0, unix.SIGTTIN)
		time.Sleep(20 * time.Millisecond)
	}
	return ErrNoPassword // no shell is there that could give the terminal
}

func (h *hiddenTerminal) read(question string) (string, error) {
	password, err := h.line(question)
	if err != nil {
		time.Sleep(200 * time.Millisecond) // a closed window also sends a signal, and that is the better end
	}
	return password, err
}

func (h *hiddenTerminal) line(question string) (string, error) {
	if _, err := io.WriteString(h.say, question); err != nil {
		return "", err
	}
	var line []byte
	for nothing := 0; ; {
		if err := h.waitForForeground(); err != nil {
			return "", err
		}
		again, err := h.hideAgain()
		if err != nil {
			return "", err
		}
		if again {
			line, nothing = nil, 0
			if _, err := io.WriteString(h.say, "\n"+question); err != nil {
				return "", err
			}
		}
		// Waiting here and not in the read lets the program look at the terminal, and hear a signal while
		// it is in the background.
		var ready unix.FdSet
		ready.Set(h.fd)
		if n, err := unix.Select(h.fd+1, &ready, nil, nil, &unix.Timeval{Usec: 20_000}); err == unix.EINTR || err == nil && n == 0 {
			continue
		} else if err != nil {
			return "", err
		}
		key, came, err := h.key()
		if err != nil {
			return "", ErrNoPassword
		}
		if !came {
			if nothing++; nothing > 50 {
				return "", ErrNoPassword // a closed terminal is always ready and has no key
			}
			time.Sleep(20 * time.Millisecond)
			continue
		}
		nothing = 0
		switch {
		case key == '\n':
			if len(line) > maxPasswordBytes {
				return "", ErrPasswordText
			}
			return string(line), nil
		case h.means(key, unix.VEOF):
			if len(line) == 0 {
				return "", ErrNoPassword
			}
		case h.means(key, suspendKeys...):
			line = nil
			if _, err := fmt.Fprintf(h.say, "\n%s\n%s", noPause, question); err != nil {
				return "", err
			}
		case key == '\b', key == 0x7f, h.means(key, unix.VERASE): // a terminal can send either for Backspace
			line = withoutLastLetter(line)
		case h.means(key, unix.VWERASE):
			line = line[:bytes.LastIndexByte(bytes.TrimRight(line, " "), ' ')+1]
		case h.means(key, unix.VKILL):
			line = nil
		case h.means(key, unix.VLNEXT): // Ctrl-V, which many press to paste
		case len(line) <= maxPasswordBytes: // what is too long is still read, so that no shell gets it
			line = append(line, key)
		}
	}
}

// key takes one key, unless the terminal is not hidden or not ours now.
func (h *hiddenTerminal) key() (key byte, came bool, err error) {
	if changed, err := h.changed(); changed || err != nil || !h.inForeground() {
		return 0, false, err
	}
	var one [1]byte
	n, err := unix.Read(h.fd, one[:])
	if err == unix.EINTR {
		return 0, false, nil
	}
	return one[0], n == 1, err
}

// means reports whether the person's terminal has key for one of these.
func (h *hiddenTerminal) means(key byte, names ...int) bool {
	return slices.ContainsFunc(names, func(name int) bool { return h.before.Cc[name] == key && key != noKey })
}

// withoutLastLetter takes the last letter away, with the accents that are characters of their own.
func withoutLastLetter(line []byte) []byte {
	for len(line) > 0 {
		last, size := utf8.DecodeLastRune(line)
		line = line[:len(line)-size]
		if !unicode.Is(unicode.M, last) {
			break
		}
	}
	return line
}

// changed reports whether the terminal shows what is typed, or keeps it for another program.
func (h *hiddenTerminal) changed() (bool, error) {
	now, err := unix.IoctlGetTermios(h.fd, getTerminal)
	return err == nil && now.Lflag&(unix.ECHO|unix.ICANON) != 0, err
}

// hideAgain reports whether the run was paused, or a shell changed the terminal. The person then types
// the whole password again, and what the terminal has until now is forgotten, because it can have stood
// on the screen.
func (h *hiddenTerminal) hideAgain() (bool, error) {
	paused := false
	select {
	case <-h.goesOn:
		paused = true
	default:
	}
	h.lock.Lock()
	defer h.lock.Unlock()
	changed, err := h.changed()
	if err != nil || !changed && !paused {
		return false, err
	}
	if err := unix.IoctlSetTermios(h.fd, setTerminalAndForget, &h.hidden); err != nil {
		return false, err
	}
	if !paused { // the signal of the same pause can come a moment later, and must not ask once more
		select {
		case <-h.goesOn:
		case <-time.After(100 * time.Millisecond):
		}
	}
	return true, nil
}
