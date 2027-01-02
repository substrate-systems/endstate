// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/additions"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// additionLists are the lists that a person reads of the additions, in this order.
var additionLists = []struct{ status, preview, run string }{
	{additionInstalled, "", "Extensions and tools that are installed now"},
	{additionCanInstall, "Extensions and tools that --install-added installs", ""},
	{additionWaiting, "Extensions and tools that wait for their app", "Extensions and tools that wait for their app"},
	{additionNotInShop, "", "Extensions and tools that the shop does not have"},
	{additionFailed, "", "Extensions and tools that are not installed"},
	{additionByHand, "Extensions and tools that you install yourself", "Extensions and tools that you install yourself"},
	{additionRefused, "Extensions and tools that Endstate does not touch", "Extensions and tools that Endstate does not touch"},
}

func additionLabel(one manifest.Addition) string {
	return label(one.Kind+":"+one.Name, one.Version)
}

// additions lists what a plan or a run does with each addition, and returns whether another run can bring one more
// and whether this one brought one.
func (p *page) additions(rows []AdditionRow, preview bool) (again, brought bool) {
	for _, list := range additionLists {
		var texts []textRow
		for _, row := range rows {
			if row.Status != list.status {
				continue
			}
			text := textRow{additionLabel(row.Addition)}
			if row.Message != "" {
				text = append(text, row.Message)
			}
			if row.Command != "" {
				text = append(text, row.Command)
			}
			texts = append(texts, text)
			again = again || row.Status == additionFailed || row.Status == additionWaiting
			brought = brought || row.Status == additionInstalled
		}
		title := list.run
		if preview || title == "" {
			title = cmp.Or(list.preview, list.run)
		}
		p.list(title, texts)
	}
	named := func(status string) (names []string) {
		for _, row := range rows {
			if row.Status == status {
				names = append(names, row.Kind+":"+row.Name)
			}
		}
		return names
	}
	p.inline("Extensions and tools that are here already", named(additionPresent))
	p.inline("Extensions and tools that nobody asked for. --install-added installs them", named(additionNotAsked))
	return again, brought
}

// readyAdditions are the names for --install-added of what a plan can install: those whose source is known, or with
// shopNext those whose name then goes to a public shop.
func readyAdditions(rows []AdditionRow, shopNext bool) string {
	var names []string
	for _, row := range rows {
		if row.isReady() && (row.Reason == reasonShopNotAsked) == shopNext {
			names = append(names, row.Kind+":"+row.Name)
		}
	}
	return strings.Join(names, ",")
}

// savedAdditionsText names what a save has of each kind.
func (p *page) savedAdditionsText(list []manifest.Addition) {
	for _, kind := range additions.Kinds() {
		var names []string
		for _, one := range list {
			if one.Kind == kind {
				names = append(names, one.Name)
			}
		}
		slices.Sort(names)
		p.inline("In the save by name, "+additions.Shown(kind), names)
	}
}
