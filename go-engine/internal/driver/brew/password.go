// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew

import (
	"cmp"
	"context"
	"encoding/json"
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

// title is the name of a cask for a person, or its token when Homebrew does not say one. A cask gives its name itself,
// so one of another source has its whole name from there: it cannot ask for the password as somebody else. A token alone
// can also be a cask of another source, and only Homebrew says so.
func (b *BrewDriver) title(name string) string {
	token := lastPart(name)
	if token != name && !strings.EqualFold(name, "homebrew/cask/"+token) {
		return name
	}
	ctx, cancel := context.WithTimeout(context.Background(), lookTime)
	defer cancel()
	answer, err := b.ask(ctx, "info", "--json=v2", "--cask", name)
	if err != nil {
		return token
	}
	return titleIn(answer, token)
}

// titleIn is the title of the only cask in an answer of Homebrew, when that cask is in Homebrew's own list. One of
// another source gives its whole name, and an answer that does not say which cask it is gives the token.
func titleIn(answer, token string) string {
	var found struct {
		Casks []struct {
			FullToken string `json:"full_token"`
			Tap       string `json:"tap"`
		} `json:"casks"`
	}
	list, err := caskmatch.ReadInstalled(strings.NewReader(answer))
	if err != nil || json.Unmarshal([]byte(answer), &found) != nil || len(found.Casks) != 1 || found.Casks[0].FullToken == "" {
		return token
	}
	whole := found.Casks[0].FullToken
	own := lastPart(whole)
	if own != whole && !strings.EqualFold(whole, "homebrew/cask/"+own) {
		return whole
	}
	if !strings.EqualFold(found.Casks[0].Tap, "homebrew/cask") { // Homebrew does not know where it is from
		return own
	}
	return cmp.Or(list.Name(own), own)
}
