// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"maps"
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// packageLook has what a package manager already said in this run about the apps of one lane. Steps that
// ask about the same moment share it, because each question can make the package manager list every app.
// Whoever changes the installed apps forgets it. An answer that was an error is not kept.
type packageLook struct {
	known map[string]driver.DetectResult
}

// detectBatch asks drv in one question about the refs that look does not know. used is false when drv has no
// such question. A nil look knows nothing and keeps nothing.
func (look *packageLook) detectBatch(drv driver.Driver, source string, refs []string) (results map[string]driver.DetectResult, used bool, err error) {
	var ask func([]string) (map[string]driver.DetectResult, error)
	if detector, ok := drv.(driver.SourceBatchDetector); ok && source != "" {
		ask = func(refs []string) (map[string]driver.DetectResult, error) {
			return detector.DetectBatchSource(refs, source)
		}
	} else if detector, ok := drv.(driver.BatchDetector); ok {
		ask = detector.DetectBatch
	}
	results = map[string]driver.DetectResult{}
	var open []string
	for _, ref := range refs {
		if ref == "" || slices.Contains(open, ref) {
			continue
		}
		if known, ok := look.answer(ref); ok {
			results[ref] = known
		} else {
			open = append(open, ref)
		}
	}
	if ask == nil || len(open) == 0 {
		return results, ask != nil && len(results) > 0, nil
	}
	answers, err := ask(open)
	if err != nil {
		return nil, true, err
	}
	maps.Copy(results, answers)
	if look != nil {
		for ref, answer := range answers {
			if answer.Err == nil {
				look.known[ref] = answer
			}
		}
	}
	return results, true, nil
}

func (look *packageLook) answer(ref string) (driver.DetectResult, bool) {
	if look == nil {
		return driver.DetectResult{}, false
	}
	known, ok := look.known[ref]
	return known, ok
}

// packageLooks has the look of each lane by its key.
type packageLooks map[string]*packageLook

// join gives each lane its look. A lane whose source is not asked has none: its answers say nothing about
// the computer.
func (looks packageLooks) join(lanes []packageDriverLane) {
	for i := range lanes {
		if _, notAsked := lanes[i].drv.(notAskedDriver); notAsked {
			continue
		}
		look := looks[lanes[i].key]
		if look == nil {
			look = &packageLook{known: map[string]driver.DetectResult{}}
			looks[lanes[i].key] = look
		}
		lanes[i].look = look
	}
}

func (looks packageLooks) forget() {
	for _, look := range looks {
		clear(look.known)
	}
}
