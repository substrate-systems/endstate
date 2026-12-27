// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// A warning travels in the save, and a save can go to another person. So it names settings by
// their app and by the place that the module writes for them, and never by a path that holds
// the name of the account.

// moduleError is err with the places of the settings as the module writes them.
type moduleError struct {
	text  string
	cause error
}

func (e *moduleError) Error() string { return e.text }
func (e *moduleError) Unwrap() error { return e.cause }

// inModule gives err with authored, the text of the module, in place of source.
func inModule(err error, source, authored string) error {
	if err == nil {
		return nil
	}
	// The end of source goes with it: what follows then begins with a separator of its own.
	replace := func(text string) string {
		return replacePlace(replacePlace(text, source, authored), filepath.Clean(source), authored)
	}
	var capture *ConfigCaptureError
	if errors.As(err, &capture) {
		return &ConfigCaptureError{Code: capture.Code, Detail: replace(capture.Detail)}
	}
	return &moduleError{text: replace(err.Error()), cause: err}
}

// replacePlace replaces place in text, also as %q writes it.
func replacePlace(text, place, by string) string {
	if place == "" || place == "." || place == string(filepath.Separator) {
		return text
	}
	quoted := func(s string) string { return strings.Trim(strconv.Quote(s), `"`) }
	return strings.ReplaceAll(strings.ReplaceAll(text, quoted(place), quoted(by)), place, by)
}

// withoutAccount takes the home folder and the folder for temporary files out of a text, which
// both hold the name of the account.
func withoutAccount(text string) string {
	if home, err := os.UserHomeDir(); err == nil {
		text = replacePlace(replacePlace(text, filepath.Clean(home), "~"), filepath.ToSlash(home), "~")
		if runtime.GOOS == "windows" {
			text = withoutHomeOfWindows(text, filepath.Clean(home))
		}
	}
	temporary := filepath.Clean(os.TempDir())
	if place, err := safepath.PlaceOf(temporary); err == nil {
		text = replaceWholePlace(text, place, "(temporary folder)")
	}
	return replaceWholePlace(text, temporary, "(temporary folder)")
}

// withoutHomeOfWindows takes home out in each other way that Windows writes it: in another letter case, and
// with the short name of the last folder, such as ANNALE~1.
func withoutHomeOfWindows(text, home string) string {
	at := strings.LastIndexAny(home, `\/`)
	if at < 0 || at == len(home)-1 {
		return text
	}
	var parent strings.Builder
	for _, part := range strings.FieldsFunc(home[:at], func(r rune) bool { return r == '\\' || r == '/' }) {
		parent.WriteString(regexp.QuoteMeta(part) + `(?:\\+|/)`)
	}
	return regexp.MustCompile(`(?i)`+parent.String()+`(?:`+regexp.QuoteMeta(home[at+1:])+`|[^\\/\s"'~:]{1,6}~[0-9]+)([\\/\s"':,;)]|$)`).ReplaceAllString(text, "~$1")
}

// replaceWholePlace is replacePlace where place is a path of its own or the start of one. The
// name of a temporary folder can be short, and then also stands inside other paths.
func replaceWholePlace(text, place, by string) string {
	if place == "" || place == "." || place == string(filepath.Separator) {
		return text
	}
	for _, written := range []string{strings.Trim(strconv.Quote(place), `"`), place} {
		var changed strings.Builder
		rest := text
		for before := ""; ; {
			at := strings.Index(rest, written)
			if at < 0 {
				break
			}
			before, rest = rest[:at], rest[at+len(written):]
			changed.WriteString(before)
			if startsPlace(changed.String()) && endsPlace(rest) {
				changed.WriteString(by)
			} else {
				changed.WriteString(written)
			}
		}
		text = changed.String() + rest
	}
	return text
}

// startsPlace reports whether a path can start where before ends: after a space, a quote or
// another sign, but not inside a longer path.
func startsPlace(before string) bool {
	last, _ := utf8.DecodeLastRuneInString(before)
	return before == "" || !unicode.IsLetter(last) && !unicode.IsDigit(last) && !strings.ContainsRune(`~/\._-})%`, last)
}

// endsPlace reports whether a path ends before after, or goes on with a name below it.
func endsPlace(after string) bool {
	next, _ := utf8.DecodeRuneInString(after)
	return after == "" || !unicode.IsLetter(next) && !unicode.IsDigit(next) && !strings.ContainsRune(`._-~`, next) ||
		next == '.' && (len(after) == 1 || after[1] == ' ')
}
