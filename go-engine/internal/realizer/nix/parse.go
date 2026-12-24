// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package nix

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/addresses"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// ActivityType subset (Nix src/libutil/logging.hh), confirmed against real
// Determinate Nix 3.21.0 internal-json output.
const (
	actFileTransfer = 101
	actRealise      = 102
	actBuilds       = 104
	actBuild        = 105
	actSubstitute   = 108
)

var ansiRE = regexp.MustCompile("\x1b\\[[0-9;]*m")

func stripANSI(s string) string { return ansiRE.ReplaceAllString(s, "") }

// nixEvent is one parsed `@nix {...}` internal-json line. The `msg` TEXT is NOT
// stable across Nix releases; only the locked anchor table consults it, and the
// structural signals (activity type, generation advance) carry the stage.
type nixEvent struct {
	Action string `json:"action"`
	Level  int    `json:"level"`
	Msg    string `json:"msg"`
	RawMsg string `json:"raw_msg"`
	Type   int    `json:"type"`
}

// parsedLog is the structured view of a nix invocation's internal-json stderr.
type parsedLog struct {
	errorMsgs   []string    // level<=1 text, ANSI-stripped (raw -> error.detail only)
	errors      string      // lowercased level 0 msgs: what ended the command
	startedActs map[int]int // ActivityType -> count
	blob        string      // lowercased concat of level<=1 msgs (for anchor matching)
}

func (p parsedLog) sawBuild() bool {
	return p.startedActs[actBuild] > 0 || p.startedActs[actBuilds] > 0 || p.startedActs[actRealise] > 0
}

func (p parsedLog) sawDownload() bool {
	return p.startedActs[actFileTransfer] > 0 || p.startedActs[actSubstitute] > 0
}

// parseInternalJSON extracts structured signals from `nix ... --log-format
// internal-json` stderr. Lines that are not `@nix {...}` are ignored.
func parseInternalJSON(stderr []byte) parsedLog {
	p := parsedLog{startedActs: map[int]int{}}
	var sb, errs strings.Builder
	sc := bufio.NewScanner(strings.NewReader(string(stderr)))
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "@nix ") {
			continue
		}
		var ev nixEvent
		if json.Unmarshal([]byte(line[5:]), &ev) != nil {
			continue
		}
		switch ev.Action {
		case "msg":
			if ev.Level <= 1 {
				txt := ev.Msg
				if txt == "" {
					txt = ev.RawMsg
				}
				txt = stripANSI(strings.TrimSpace(txt))
				if txt != "" {
					p.errorMsgs = append(p.errorMsgs, txt)
					line := strings.ToLower(withoutBuildLog(txt)) + "\n"
					sb.WriteString(line)
					if ev.Level == 0 {
						errs.WriteString(line)
					}
				}
			}
		case "start":
			p.startedActs[ev.Type]++
		}
	}
	p.blob, p.errors = sb.String(), errs.String()
	return p
}

// withoutBuildLog drops the builder's own output, which Nix quotes below its
// message with a leading ">". That text belongs to the package: a test log that
// says "permission denied" must not classify as a backend permission failure.
func withoutBuildLog(msg string) string {
	var kept []string
	for _, line := range strings.Split(msg, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "> ") && strings.TrimSpace(line) != ">" {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

// stageOf names the pipeline stage from structural signals (informational; feeds
// realizer.Error.Stage and a future progress UI).
func stageOf(p parsedLog, advanced bool) string {
	switch {
	case advanced:
		return "commit"
	case p.sawBuild():
		return "build"
	case p.sawDownload():
		return "fetch"
	default:
		return "eval"
	}
}

// profileElement is one entry of `nix profile list --json`.
type profileElement struct {
	StorePaths  []string `json:"storePaths"`
	AttrPath    string   `json:"attrPath"`
	OriginalURL string   `json:"originalUrl"`
	URL         string   `json:"url"`
	Active      *bool    `json:"active,omitempty"`
}

// ParseProfileList exposes the bounded structural parser to read-only discovery
// adapters. It performs no command execution and accepts both supported Nix
// profile JSON shapes.
func ParseProfileList(data []byte) (realizer.Set, error) { return parseProfileList(data) }

// parseProfileList parses `nix profile list --json`. The Nix 3.x shape is
// {version, elements: {<name>: {...}}} (a name-keyed OBJECT); older Nix used an
// array. An empty profile has no element in them. Without them it is no answer.
func parseProfileList(data []byte) (realizer.Set, error) {
	set := realizer.Set{Elements: map[string]realizer.Element{}}
	var probe struct {
		Version  int             `json:"version"`
		Elements json.RawMessage `json:"elements"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return set, err
	}
	switch elements := strings.TrimSpace(string(probe.Elements)); {
	case strings.HasPrefix(elements, "{"): // v3 name-keyed object
		var obj map[string]profileElement
		if err := json.Unmarshal(probe.Elements, &obj); err != nil {
			return set, err
		}
		for name, e := range obj {
			if e.Active != nil && !*e.Active {
				continue
			}
			set.Elements[name] = realizer.Element{Name: name, AttrPath: e.AttrPath, StorePaths: e.StorePaths, OriginalURL: e.OriginalURL, URL: e.URL}
		}
	case strings.HasPrefix(elements, "["): // legacy array
		var arr []profileElement
		if err := json.Unmarshal(probe.Elements, &arr); err != nil {
			return set, err
		}
		for i, e := range arr {
			if e.Active != nil && !*e.Active {
				continue
			}
			name := attrLeaf(e.AttrPath)
			if name == "" {
				name = attrLeaf(e.OriginalURL)
				if addresses.HoldsLogin(e.OriginalURL) {
					name = fmt.Sprintf("package-%d", i+1)
				}
			}
			if name == "" {
				continue
			}
			set.Elements[name] = realizer.Element{Name: name, AttrPath: e.AttrPath, StorePaths: e.StorePaths, OriginalURL: e.OriginalURL, URL: e.URL}
		}
	default:
		return set, errors.New("the profile list of Nix has no elements")
	}
	return set, nil
}

// attrLeaf returns the trailing attribute of an installable/attrPath: the part
// after the last '#', else after the last '.', else the input unchanged.
func attrLeaf(s string) string {
	if i := strings.LastIndex(s, "#"); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.LastIndex(s, "."); i >= 0 {
		s = s[i+1:]
	}
	return s
}
