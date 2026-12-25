// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package lockedsave

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
)

// noPause is said to a person who presses Ctrl-Z or another key for it.
const noPause = "You cannot suspend Endstate at this question. Ctrl-C ends it. Type the whole password again."

// hiddenTerminal shows nothing that a person types, and ends a line at the key that suspends a program,
// normally Ctrl-Z. That key would give the terminal back to the shell, which shows again what is typed,
// also for a moment after fg. No other program between here and the shell stops either.
type hiddenTerminal struct {
	fd             int
	say            io.Writer
	before, hidden unix.Termios
	lock           sync.Mutex // held while the terminal changes
	answered       bool       // shown has run
}

// hideAt hides the terminal until shown runs. It is hidden between two questions too.
func hideAt(fd int, say io.Writer) (read reader, shown func(), err error) {
	h := &hiddenTerminal{fd: fd, say: say}
	if err := h.waitForForeground(); err != nil { // before that, the terminal is as the shell needs it
		return nil, nil, err
	}
	before, err := unix.IoctlGetTermios(fd, getTerminal)
	if err != nil {
		return nil, nil, err
	}
	h.before, h.hidden = *before, *before
	h.hidden.Lflag &^= unix.ECHO
	h.hidden.Lflag |= unix.ICANON | unix.ISIG | unix.IEXTEN
	h.hidden.Iflag |= unix.ICRNL
	for _, key := range suspendKeys {
		h.hidden.Cc[key] = noKey
	}
	if h.suspend() != noKey {
		h.hidden.Cc[unix.VEOL2] = h.suspend()
	}

	released := holding(func(by os.Signal) {
		h.lock.Lock()
		h.show(setTerminalAndForget)
		endBy(by) // nothing was written yet
	})
	asking.terminal.Store(h)
	asking.watch.Do(watchPause)
	shown = func() {
		h.lock.Lock()
		h.show(setTerminal)
		h.answered = true
		h.lock.Unlock()
		released()
	}
	if err := unix.IoctlSetTermios(fd, setTerminalAndForget, &h.hidden); err != nil {
		shown()
		return nil, nil, err
	}
	return h.read, shown, nil
}

func (h *hiddenTerminal) suspend() byte { return h.before.Cc[unix.VSUSP] }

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

// asking is the terminal that is hidden, or was the last one.
var asking struct {
	watch    sync.Once
	terminal atomic.Pointer[hiddenTerminal]
}

// watchPause is for a SIGTSTP that another program sends to stop this one. The shell would show the half
// password that was typed until then, so it is forgotten first. The watch does not end with the question:
// Go cannot give this signal back to the system, and Ctrl-Z would do nothing for the rest of the run.
func watchPause() {
	if signal.Ignored(unix.SIGTSTP) {
		return
	}
	came := make(chan os.Signal, 1)
	signal.Notify(came, unix.SIGTSTP)
	go func() {
		for range came {
			h := asking.terminal.Load()
			h.lock.Lock()
			if !h.answered {
				h.show(setTerminalAndForget)
			}
			// SIGTTIN stops as SIGTSTP does, and also not where no shell could let the program go on.
			_ = unix.Kill(os.Getpid(), unix.SIGTTIN)
			time.Sleep(20 * time.Millisecond) // the stop can come a moment later
			h.lock.Unlock()                   // line hides the terminal again
		}
	}()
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
	for part := make([]byte, maxPasswordBytes); ; {
		if err := h.waitForForeground(); err != nil {
			return "", err
		}
		again, err := h.hideAgain()
		if err != nil {
			return "", err
		}
		if again {
			line = nil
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
		if shows, err := h.shows(); shows || err != nil || !h.inForeground() {
			continue
		}
		n, err := unix.Read(h.fd, part)
		if err == unix.EINTR {
			continue
		}
		if err != nil || n == 0 {
			if err == nil && len(line) > 0 {
				return string(line), nil
			}
			return "", ErrNoPassword
		}
		line = append(line, part[:n]...)
		switch last := line[len(line)-1]; {
		case last == '\n':
			return string(line[:len(line)-1]), nil
		case last == h.suspend() && last != noKey:
			line = nil
			if _, err := fmt.Fprintf(h.say, "\n%s\n%s", noPause, question); err != nil {
				return "", err
			}
		}
	}
}

func (h *hiddenTerminal) shows() (bool, error) {
	now, err := unix.IoctlGetTermios(h.fd, getTerminal)
	return err == nil && now.Lflag&unix.ECHO != 0, err
}

// hideAgain looks whether the terminal shows what is typed: a shell sets it so when the program was
// stopped. What was typed since then is forgotten, because it stood on the screen.
func (h *hiddenTerminal) hideAgain() (bool, error) {
	h.lock.Lock()
	defer h.lock.Unlock()
	if shows, err := h.shows(); err != nil || !shows {
		return false, err
	}
	return true, unix.IoctlSetTermios(h.fd, setTerminalAndForget, &h.hidden)
}
