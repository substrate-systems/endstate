// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package additions

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// The addresses that the engine asks and that it gives to the tool. They are the same shop.
const (
	NPMRegistry = "https://" + shopNPM + "/"
	PyPIIndex   = "https://" + shopPyPI + "/simple"
)

// Answer is what the public shop says about one addition.
type Answer int

// The answers. NoAnswer is also the answer to a question that was not asked.
const (
	NoAnswer Answer = iota
	InShop          // it has the name in the saved version
	NotInShop
)

// Shops asks the public shops of npm and of Python. Each question holds a name and a version, and nothing
// about the person or the computer.
type Shops struct {
	Client    *http.Client
	NPM, PyPI string // the addresses; a test has its own
}

const (
	askTimeout  = 15 * time.Second
	askAllTime  = 2 * time.Minute
	asksAtOnce  = 8
	maxShopText = 64 << 10 // enough to keep a connection for the next question
)

// PublicShops are the real ones.
func PublicShops() Shops {
	return Shops{NPM: "https://" + shopNPM, PyPI: "https://" + shopPyPI, Client: &http.Client{
		Timeout: askTimeout,
		// PyPI sends a name with "_" to the one with "-". Another computer is never asked.
		CheckRedirect: func(next *http.Request, before []*http.Request) error {
			if len(before) > 3 || next.URL.Host != before[0].URL.Host || next.URL.Scheme != before[0].URL.Scheme {
				return errors.New("the shop sends the question to another computer")
			}
			return nil
		},
	}}
}

// Confirm asks for each addition whether the public shop has its name in its version. The answers are in the
// order of the list. An addition of another kind, of another source or without a version gets NoAnswer and no question.
func (s Shops) Confirm(ctx context.Context, all []manifest.Addition) []Answer {
	answers := make([]Answer, len(all))
	ctx, cancel := context.WithTimeout(ctx, askAllTime)
	defer cancel()
	safepath.SideBySide(asksAtOnce, len(all), func(i int) bool {
		if address := s.question(all[i]); address != "" {
			answers[i] = s.ask(ctx, address)
		}
		return ctx.Err() == nil
	})
	return answers
}

// question is the address for one addition, or "".
func (s Shops) question(a manifest.Addition) string {
	if a.Source != FromUnknown || !AsksShop(a.Kind) || !ValidName(a.Kind, a.Name) || !ValidVersion(a.Version) {
		return ""
	}
	if a.Kind == NPM {
		return s.NPM + "/" + strings.ReplaceAll(a.Name, "/", "%2F") + "/" + url.PathEscape(a.Version)
	}
	return s.PyPI + "/pypi/" + url.PathEscape(a.Name) + "/" + url.PathEscape(a.Version) + "/json"
}

func (s Shops) ask(ctx context.Context, address string) Answer {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return NoAnswer
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "endstate")
	response, err := s.Client.Do(request)
	if err != nil {
		return NoAnswer
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxShopText))
	switch response.StatusCode {
	case http.StatusOK:
		return InShop
	case http.StatusNotFound, http.StatusGone:
		return NotInShop
	}
	return NoAnswer
}
