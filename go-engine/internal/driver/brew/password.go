// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew

import (
	"cmp"
	"context"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/caskmatch"
	"github.com/Artexis10/endstate/go-engine/internal/macpassword"
)

const (
	passwordNotGiven = "The password of this Mac was asked for and not given."
	passwordNotRight = "This needs the password of an administrator of this Mac, and the right one did not come."
)

// passwordWindow prepares the window for one run of Homebrew. It is nil when none can help, and for a formula, which
// never needs the password. detached says that the run gets no terminal.
func (b *BrewDriver) passwordWindow(action, name string, cask, detached bool) *macpassword.Window {
	if !cask || b.CanAsk == nil || !b.CanAsk(detached) {
		return nil
	}
	window, err := macpassword.Open(action, b.title(name))
	if err != nil {
		return nil // sudo then says that it cannot ask
	}
	return window
}

// title is the name of a cask for a person, or its token when Homebrew does not say one.
func (b *BrewDriver) title(name string) string {
	token := lastPart(name)
	answer, err := b.ask(context.Background(), "info", "--json=v2", "--cask", name)
	if err != nil {
		return token
	}
	list, err := caskmatch.ReadInstalled(strings.NewReader(answer))
	if err != nil {
		return token
	}
	return cmp.Or(list.Name(token), token)
}
