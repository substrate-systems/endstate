// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/additions"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

// AdditionRow is what a setup does with one addition of the save.
type AdditionRow struct {
	manifest.Addition
	// Shop is the public shop that it would come from.
	Shop    string `json:"shop,omitempty"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
	// Command is a line for a terminal that brings it, when Endstate does not.
	Command string `json:"command,omitempty"`
	// Place is the folder whose list has it now.
	Place string `json:"place,omitempty"`
	// CommandsIn is the folder with the commands of the tool, when a terminal does not look there yet.
	CommandsIn string `json:"commandsIn,omitempty"`
	// AfterApp is the app that the same run installs first.
	AfterApp string `json:"afterApp,omitempty"`
}

// The status of an addition.
const (
	additionPresent    = "present"
	additionCanInstall = "can_install"
	additionNotAsked   = "not_asked"
	additionByHand     = "by_hand"
	additionRefused    = "refused"
	additionWaiting    = "waiting_for_app"
	additionInstalled  = "installed"
	additionNotInShop  = "not_in_shop"
	additionFailed     = "failed"
)

// Codes of the warnings of a preview.
const (
	WarningAdditionsShopAsked = "additions_shop_asked"
	WarningAdditionsPrograms  = "additions_are_programs"
)

// reasonShopNotAsked is why a preview does not know yet whether a tool can be installed.
const reasonShopNotAsked = "shop_not_asked"

// additionsBackend marks the record of what a run added to the apps.
const additionsBackend = "additions"

// installAll is the word of --install-added for all that can be installed.
const installAll = "all"

// askedAdditions is the value of --install-added.
type askedAdditions struct {
	given, all bool
	ids        map[string]bool
}

func (a askedAdditions) has(one manifest.Addition) bool {
	return a.all || a.ids[additions.Identity(one)]
}

// parseInstallAdded reads the value of --install-added. Every name has to be one of the save.
func parseInstallAdded(value string, list []manifest.Addition) (asked askedAdditions, failure *envelope.Error) {
	if value == "" {
		return asked, nil
	}
	refuse := func(text string) (askedAdditions, *envelope.Error) {
		return askedAdditions{}, envelope.NewError(envelope.ErrManifestValidationError, text).
			WithRemediation("Name them as plan does, such as --install-added npm:typescript,vscode:example.theme, or say --install-added all.")
	}
	if strings.EqualFold(strings.TrimSpace(value), installAll) {
		return askedAdditions{given: true, all: true}, nil
	}
	known := map[string]bool{}
	for _, one := range list {
		known[additions.Identity(one)] = true
	}
	asked = askedAdditions{given: true, ids: map[string]bool{}}
	for token := range strings.SplitSeq(value, ",") {
		if token = strings.TrimSpace(token); token == "" {
			continue
		}
		kind, name, _ := strings.Cut(token, ":")
		id := additions.Identity(manifest.Addition{Kind: strings.ToLower(kind), Name: name})
		if !known[id] {
			return refuse(fmt.Sprintf("--install-added names %q, and the setup does not have it. Nothing was changed.", token))
		}
		asked.ids[id] = true
	}
	if len(asked.ids) == 0 {
		return refuse("--install-added names nothing. Nothing was changed.")
	}
	return asked, nil
}

// additionSetup is what a plan or a run knows about the additions of a save.
type additionSetup struct {
	list   []manifest.Addition
	unread []string // kinds of which an older save has a list that nobody can read
	asked  askedAdditions
	// chosen says with --only whether the app of a module is one that --only names. Without it, every one is.
	chosen  func(module string) bool
	catalog map[string]*modules.Module
	whole   *manifest.Manifest // before --only
	limited bool               // with --only
	// rows are the apps of the whole save by the module that they belong to, and actions what the run does or did.
	rows    map[string][]string
	actions []ApplyAction
	preview bool
	// newComputer is the system of plan --target. Then nobody asks this computer or a shop.
	newComputer string
}

// wants says that the person asked for this addition.
func (s additionSetup) wants(one manifest.Addition, owner map[string]string) bool {
	if s.asked.all && s.chosen != nil {
		return s.chosen(owner[one.Kind])
	}
	return s.asked.has(one)
}

func (row *AdditionRow) isReady() bool { return row.Status == additionCanInstall }

func (row *AdditionRow) say(status, reason, format string, args ...any) {
	row.Status, row.Reason, row.Message = status, reason, fmt.Sprintf(format, args...)
}

// look says for each addition what a setup does with it. It changes nothing. tools are the programs that are there.
func (s additionSetup) look(host additions.Host) (rows []AdditionRow, tools map[string]*additions.Tool, warnings []CommandWarning) {
	owner, tools := modulesOfKinds(s.catalog), map[string]*additions.Tool{}
	rows = make([]AdditionRow, len(s.list))
	var reading additions.Reading
	var kinds []string
	for i, one := range s.list {
		if one.App == "" {
			one.App = owner[one.Kind]
		}
		rows[i] = AdditionRow{Addition: one, Shop: additions.Shop(one.Kind)}
		if additions.IsKind(one.Kind) && !slices.Contains(kinds, one.Kind) {
			kinds = append(kinds, one.Kind)
		}
	}
	problems := map[string]error{}
	if s.newComputer != "" {
		for _, kind := range kinds {
			problems[kind] = additions.ErrNoTool
		}
	} else if len(kinds) > 0 {
		reading = host.ReadKinds(kinds...)
		for _, kind := range kinds {
			if additions.Installs(kind) {
				if tools[kind], problems[kind] = host.FindTool(kind, ""); problems[kind] != nil {
					delete(tools, kind)
				}
			}
		}
	}
	editors := map[string]additions.Reading{}
	for kind, tool := range tools {
		if additions.IsEditor(kind) {
			editors[kind] = tool.Reads()
		}
	}
	here := func(one manifest.Addition) (string, bool) {
		in := reading
		if of, ok := editors[one.Kind]; ok {
			in = of // another copy of the editor does not count
		}
		i := slices.IndexFunc(in.Found, func(f additions.Found) bool { return additions.Identity(f.Addition) == additions.Identity(one) })
		if i < 0 {
			return "", false
		}
		return in.Found[i].Place, true
	}
	for i := range rows {
		row := &rows[i]
		kind, valid := row.Kind, additions.ValidName(row.Kind, row.Name)
		if !additions.IsKind(kind) {
			row.say(additionByHand, "unknown_kind", "This version of Endstate does not know what this is, so it does not install it.")
			continue
		}
		if !valid {
			row.say(additionRefused, "invalid_name", "This name has not the form that %s have, so Endstate does nothing with it.", additions.Shown(kind))
			continue
		}
		if place, ok := here(row.Addition); ok {
			row.Status, row.Place = additionPresent, place
			continue
		}
		if s.asked.given && !s.wants(row.Addition, owner) || !s.preview && !s.asked.given {
			row.say(additionNotAsked, "", "Nobody asked for it, so Endstate does not install it.")
			continue
		}
		switch {
		case slices.Contains(reading.Unread, kind):
			row.say(additionByHand, "list_unreadable", "The list of the %s on this computer could not be read, so Endstate adds nothing there.", additions.Shown(kind))
		case row.Source == additions.FromOther:
			row.Shop = ""
			row.say(additionByHand, "other_source", "It did not come from the public shop, or the settings of its tool leave that open. Install it again from where you had it.")
		case row.Source != additions.FromShop && (additions.IsEditor(kind) || row.Source != additions.FromUnknown):
			row.Shop = "" // another one in the shop can have its name
			row.say(additionByHand, "unknown_source", "Nothing says that it came from the shop, so Endstate does not take the one in the shop. Install it again from where you had it.")
		case !additions.Installs(kind):
			row.say(additionByHand, "not_installed_by_endstate", "Endstate does not install %s. Install it yourself.", additions.Shown(kind))
			if row.Source == additions.FromShop || kind == additions.Go { // its path is its address
				row.Command = host.Line(kind, row.Name)
			}
		case errors.Is(problems[kind], additions.ErrNoDesktop), s.newComputer == "" && host.NeedsDesktop(kind):
			row.say(additionByHand, "no_desktop_session", "%s needs a desktop to add it, and nobody is signed in to one. Run the setup again on the desktop.", additions.ToolName(kind))
			row.Command = host.Line(kind, row.Name)
		case problems[kind] != nil:
			s.withoutTool(row, owner[kind], host)
		default:
			row.Status = additionCanInstall
		}
	}
	return rows, tools, s.confirm(rows)
}

// withoutTool is for an addition whose program is not there. A run can bring it, a later one can, or none.
func (s additionSetup) withoutTool(row *AdditionRow, module string, host additions.Host) {
	name := additions.ToolName(row.Kind)
	waits := false
	for _, id := range s.rows[module] {
		i := slices.IndexFunc(s.actions, func(a ApplyAction) bool { return a.ID == id })
		if i < 0 {
			waits = true // --only leaves it out
			continue
		}
		switch a := s.actions[i]; {
		case s.preview && a.arrives(true):
			row.Status, row.AfterApp = additionCanInstall, id
			return
		case a.Reason == "manual_required":
			waits = true // the person installs it
		case a.isThere(s.preview), strings.HasPrefix(a.Reason, "unsupported_on_"), a.Reason == modules.ReasonNoPackageIdentity:
		default:
			waits = true
		}
	}
	if waits {
		row.say(additionWaiting, "", "%s is not there yet. Once it is, run the setup again and it gets this.", name)
		return
	}
	row.say(additionByHand, "no_tool", "Endstate found no %s on this computer that it can start, and this setup does not bring one.", name)
	if additions.IsEditor(row.Kind) { // the editor asks its own shop
		row.Command = host.Line(row.Kind, row.Name)
	}
}

// confirm asks the public shop about the rows whose list does not say where they came from. Such a tool can be a
// private one, so its name goes out only after --install-added took it, in a preview as in a run.
func (s additionSetup) confirm(rows []AdditionRow) (warnings []CommandWarning) {
	var ask []manifest.Addition
	var of []int
	shops := []string{}
	for i := range rows {
		row := &rows[i]
		if !row.isReady() || !additions.AsksShop(row.Kind) {
			continue
		}
		switch {
		case !additions.ValidVersion(row.Version):
			row.say(additionByHand, "no_version", "The save does not name its version, so the public shop cannot say whether it has this one.")
		case !s.asked.given:
			row.Reason = reasonShopNotAsked
			row.Message = "Endstate asks the public shop about it only when you install it, and installs it only when the shop has it in the saved version. Leave it out when its name is private."
		default:
			one := row.Addition
			one.Source = additions.FromUnknown // no list of this kind knows it, whatever the save says
			ask, of = append(ask, one), append(of, i)
			if !slices.Contains(shops, row.Shop) {
				shops = append(shops, row.Shop)
			}
		}
	}
	if len(ask) > 0 {
		for k, answer := range additionsShopsFn().Confirm(context.Background(), ask) {
			row := &rows[of[k]]
			switch answer {
			case additions.InShop:
			case additions.NotInShop:
				row.say(additionByHand, "not_confirmed", "%s does not have it in the saved version, so it can be something else there. Install it again from where you had it.", row.Shop)
			default:
				row.say(additionByHand, "shop_no_answer", "%s did not answer, so nobody knows whether it has this one. Run the setup again later.", row.Shop)
			}
		}
		if s.preview {
			warnings = append(warnings, CommandWarning{Code: WarningAdditionsShopAsked,
				Message: fmt.Sprintf("Endstate asked %s whether it has %d of the tools in this save. The question has the name and the version of each, also of a private one.", strings.Join(shops, " and "), len(ask))})
		}
	}
	if s.preview && slices.ContainsFunc(rows, func(row AdditionRow) bool { return row.isReady() }) {
		warnings = append(warnings, CommandWarning{Code: WarningAdditionsPrograms,
			Message: "An extension or a tool is a program of its maker, and it can do what you can do on this computer. Install only what you know. A setup gets the newest version of each."})
	}
	return warnings
}

// failureWords say why a tool did not add or remove something. What the tool wrote can hold an address, so it is not there.
func failureWords(tool string, err error) (reason, text string) {
	switch {
	case errors.Is(err, additions.ErrTooSlow):
		return "too_slow", fmt.Sprintf("%s did not end in time.", tool)
	case err == nil:
		return "not_found_after", fmt.Sprintf("%s said that it is done, and its list does not have it.", tool)
	}
	return "tool_failed", fmt.Sprintf("%s ended with an error.", tool)
}

// install installs what look found to be asked for and ready, and says what the list of each app has afterwards. It
// writes down each one before it starts, so that an undo knows it also when the run ends in the middle.
func (s additionSetup) install(host additions.Host, rows []AdditionRow, tools map[string]*additions.Tool, runID string, emitter *events.Emitter) {
	total := 0
	for i := range rows {
		if rows[i].isReady() {
			total++
		}
	}
	if total == 0 {
		return
	}
	emitter.EmitPhase(additionsPhase)
	journal := &provision.Generation{Backend: additionsBackend, RunID: runID, Timestamp: time.Now().UTC().Format(time.RFC3339Nano), Items: []provision.ProvItem{}}
	lists := map[string]additions.Reading{}
	for kind, tool := range tools {
		if slices.ContainsFunc(rows, func(row AdditionRow) bool { return row.Kind == kind && row.isReady() }) {
			lists[kind] = tool.Reads()
		}
	}
	done, failed := 0, 0
	for _, kind := range additions.Kinds() {
		for i := range rows {
			row := &rows[i]
			if row.Kind != kind || !row.isReady() {
				continue
			}
			id := additions.Key(row.Addition)
			if before := lists[kind]; before.Has(kind, row.Name) { // a pack brought it a moment ago
				row.found(before, tools[kind])
			} else {
				emitter.EmitItem(id, kind, "installing", "", "", row.Name)
				lists[kind] = row.install(tools[kind], before, journal)
			}
			switch row.Status {
			case additionInstalled:
				done++
				emitter.EmitItem(id, kind, driver.StatusInstalled, "", row.Message, row.Name)
			default:
				failed++
				emitter.EmitItem(id, kind, driver.StatusFailed, cmp.Or(row.Reason, row.Status), row.Message, row.Name)
			}
		}
	}
	for _, tool := range tools {
		if tool.Kind == additions.NPM && tool.Moved && slices.ContainsFunc(journal.Additions, func(a provision.AdditionRecord) bool { return a.Kind == additions.NPM }) {
			_ = host.KeepPlace(additions.NPM, tool.Place) // the usual places have it too
		}
	}
	if len(journal.Additions) == 0 {
		_ = provision.Forget(journal)
	} else if failed > 0 {
		journal.Partial = true
		_ = provision.Write(journal) // the earlier one has the same additions
	}
	emitter.EmitSummary(additionsPhase, total, done, 0, failed)
}

const additionsPhase = "additions"

// found fills in a row that the list of its app has now.
func (row *AdditionRow) found(in additions.Reading, tool *additions.Tool) {
	row.Status, row.Reason, row.Message = additionInstalled, "", ""
	for _, one := range in.Of(row.Kind) {
		if additions.Same(row.Kind, one.Name, row.Name) {
			row.Place = one.Place
			if one.Version != "" {
				row.Version = one.Version
			}
		}
	}
	var notes []string
	if tool.Moved {
		notes = append(notes, fmt.Sprintf("This account cannot write in the folder of npm, so it is in %s.", tool.Place))
	}
	if row.CommandsIn = tool.Commands(); row.CommandsIn != "" {
		notes = append(notes, fmt.Sprintf("A terminal does not look in %s yet. Add this folder to PATH to use the command.", row.CommandsIn))
	}
	row.Message = strings.Join(notes, " ")
}

// install installs one addition and returns the list after it.
func (row *AdditionRow) install(tool *additions.Tool, before additions.Reading, journal *provision.Generation) additions.Reading {
	name := additions.ToolName(row.Kind)
	if len(before.Unread) > 0 {
		row.say(additionFailed, "list_unreadable", "The list of %s can no longer be read, so Endstate adds nothing there.", name)
		return before
	}
	sure := journal.Additions
	record := func(list []provision.AdditionRecord) error {
		journal.Additions, journal.AddedRefs = list, []string{}
		for _, one := range list {
			journal.AddedRefs = append(journal.AddedRefs, one.Kind+":"+one.Name)
		}
		return provision.Write(journal)
	}
	if err := record(append(slices.Clone(sure), provision.AdditionRecord{Kind: row.Kind, Name: row.Name, Place: tool.Puts()})); err != nil {
		journal.Additions = sure
		row.say(additionFailed, "not_recorded", "Endstate could not write down what it does, and without that an undo would not know it. It was not installed.")
		return before
	}
	err := tool.Install(context.Background(), row.Name)
	after := tool.Reads()
	if len(after.Unread) > 0 { // nobody knows what is there, so the record keeps the one that was asked for
		row.say(additionFailed, "list_unreadable", "The list of %s could not be read after the installation, so nobody knows whether it is there.", name)
		return after
	}
	for _, one := range after.Of(row.Kind) {
		if !before.Has(one.Kind, one.Name) { // with the members of a pack
			sure = append(slices.Clone(sure), provision.AdditionRecord{Kind: one.Kind, Name: one.Name, Version: one.Version, Place: one.Place})
		}
	}
	_ = record(sure) // without it the first record stays, and it names this one
	switch {
	case after.Has(row.Kind, row.Name):
		row.found(after, tool)
	case errors.Is(err, additions.ErrNotInShop):
		row.say(additionNotInShop, "", "The shop does not have it, or not for this computer.")
	default:
		reason, text := failureWords(name, err)
		row.say(additionFailed, reason, "%s", text)
	}
	return after
}

// incomplete says that a run did not bring something that the person asked for. With all, what nobody can install
// with Endstate is no gap.
func (s additionSetup) incomplete(rows []AdditionRow) bool {
	return s.asked.given && slices.ContainsFunc(rows, func(row AdditionRow) bool {
		switch row.Status {
		case additionFailed, additionNotInShop, additionWaiting:
			return true
		case additionByHand, additionRefused:
			return !s.asked.all
		}
		return false
	})
}

// unreadWarnings names the lists of an older save that nobody can read.
func (s additionSetup) unreadWarnings() (warnings []CommandWarning) {
	for _, kind := range s.unread {
		warnings = append(warnings, CommandWarning{Code: WarningAdditionsUnread, ModuleID: modulesOfKinds(s.catalog)[kind],
			Message: fmt.Sprintf("The save has a list of the %s that could not be read, so they are not named here.", additions.Shown(kind))})
	}
	return warnings
}

// runOn is the last step of a run or a preview of one.
func (s additionSetup) runOn(v *ApplyResult, runID string, emitter *events.Emitter) (incomplete bool) {
	v.Warnings = append(v.Warnings, s.unreadWarnings()...)
	if len(s.list) == 0 {
		return false
	}
	s.actions = v.Actions
	s.takeRows(packagesOfRows(v.Actions))
	host := additionsHostFn()
	rows, tools, warnings := s.look(host)
	if !s.preview && s.asked.given {
		s.install(host, rows, tools, runID, emitter)
	}
	v.Additions, v.Warnings = rows, append(v.Warnings, warnings...)
	return s.incomplete(rows)
}

// plan puts the additions in a plan.
func (s additionSetup) plan(p *PlanResult) {
	s.actions = actionsOfPlan(p.Actions)
	s.takeRows(packagesOfRows(s.actions))
	host := additions.Host{GOOS: s.newComputer, Root: filepath.Join(os.DevNull, "none")} // no folder of this computer
	if s.newComputer == "" {
		host = additionsHostFn()
	}
	rows, _, warnings := s.look(host)
	p.Additions = rows
	appendCommandWarnings(p, append(s.unreadWarnings(), warnings...))
}

// takeRows finds the apps that belong to each kind, in the whole save and with --only in what it chose.
func (s *additionSetup) takeRows(packages map[string]string) {
	if s.catalog == nil || s.whole == nil {
		return
	}
	s.rows = modulesOfRows(s.whole, s.catalog, packages)
	if s.limited {
		s.chosen = func(module string) bool {
			return slices.ContainsFunc(s.rows[module], func(id string) bool {
				return slices.ContainsFunc(s.actions, func(a ApplyAction) bool { return a.ID == id })
			})
		}
	}
}

// actionsOfPlan gives the rows of a plan as a run would have them.
func actionsOfPlan(rows []planner.PlanAction) []ApplyAction {
	actions := make([]ApplyAction, 0, len(rows))
	for _, a := range rows {
		status := a.CurrentStatus
		if a.PlannedAction == "install" {
			status = "to_install"
		}
		actions = append(actions, ApplyAction{ID: a.ID, Ref: &a.Ref, Driver: a.Driver, Copy: a.Copy, Status: status, Reason: a.Reason, Mapping: a.Mapping})
	}
	return actions
}

// packagesOfRows gives the row of each distribution package that the catalogue placed.
func packagesOfRows(actions []ApplyAction) map[string]string {
	packages := map[string]string{}
	for _, a := range actions {
		if a.Mapping != nil && a.Mapping.SourceID != "" {
			packages[a.Mapping.SourceID] = a.ID
		}
	}
	return packages
}
