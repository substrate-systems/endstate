// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package winget

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
)

// ListUpdates asks Winget which updates it offers.
func (w *WingetDriver) ListUpdates(ctx context.Context) (driver.UpdateList, error) {
	return listUpdates(ctx, func(args ...string) (string, int, error) {
		return query.Run(ctx, w.ExecCommand("winget", args...))
	})
}

// listUpdates makes up to three calls. The first one includes the apps that the person pinned and the
// second one leaves them out, so the difference is what Winget holds back. The third one asks for the
// version that an update brings: with details, Winget names the newest version of the source, also for
// a pin that lets in only older ones. An older Winget already gives its plain table for the second.
//
// One answer that cannot be read costs only the apps with a pin:
//   - Without the first, the second has every app that Winget would update. The error says that the list
//     lacks the held ones.
//   - Without the second or the third, the list of pins says which apps have none, and for these the first
//     answer is the truth. An app with a pin has no offered version then, so no command starts its update.
func listUpdates(ctx context.Context, winget func(args ...string) (string, int, error)) (driver.UpdateList, error) {
	all, missing := upgrades(ctx, winget, "--include-pinned")
	if missing != nil && !isUnclear(missing) || missing == nil && len(all.apps)+len(all.cut) == 0 {
		return driver.UpdateList{}, missing
	}
	free, freeMissing := upgrades(ctx, winget)
	if freeMissing != nil && (missing != nil || !isUnclear(freeMissing)) {
		return driver.UpdateList{}, freeMissing
	}
	unclear := freeMissing
	if len(free.apps) > 0 && free.table == "" {
		if free.table, unclear = plainUpgrades(ctx, winget); errors.Is(unclear, driver.ErrUpdatesUnreachable) {
			return driver.UpdateList{}, unclear
		}
	}
	isPinned := func(string) bool { return false }
	if unclear != nil {
		var err error
		isPinned, err = pins(ctx, winget)
		switch {
		case ctx.Err() != nil:
			return driver.UpdateList{}, ctx.Err()
		case err != nil && freeMissing != nil:
			return driver.UpdateList{}, freeMissing
		case err != nil:
			isPinned = func(string) bool { return true }
		}
	}

	// The two tables can have other widths, so one can cut an ID that the other one has whole.
	apps := slices.Clone(all.apps)
	for _, app := range free.apps {
		if !slices.ContainsFunc(apps, func(known driver.Update) bool { return known.Ref == app.Ref }) {
			apps = append(apps, app)
		}
	}
	for _, row := range slices.Concat(all.cut, free.cut) {
		if missing == nil && !slices.ContainsFunc(apps, func(app driver.Update) bool { return isRef(row.Ref, app.Ref) }) {
			missing = unreadable("the ID of an app is cut")
		}
	}

	var list driver.UpdateList
	for _, app := range apps {
		isFree := slices.ContainsFunc(free.apps, func(row driver.Update) bool { return row.Ref == app.Ref })
		mayBeFree := slices.ContainsFunc(free.cut, func(row driver.Update) bool { return isRef(row.Ref, app.Ref) })
		switch {
		case freeMissing == nil && !isFree && !mayBeFree && free.pinsHidden:
			app.Held = true
		case unclear != nil:
			if isPinned(app.Ref) {
				app.Available = ""
			}
		case isFree:
			app.Available = offered(free.table, app)
		default: // the ID is cut, or something changed between the two calls
			app.Available = ""
		}
		if err := list.Offer(app); err != nil {
			return driver.UpdateList{}, err
		}
	}
	if missing != nil {
		return list, &driver.IncompleteUpdates{Err: missing}
	}
	return list, nil
}

// isUnclear says that Winget answered, and that nobody can read the answer.
func isUnclear(err error) bool {
	return errors.Is(err, driver.ErrUpdatesUnreadable) && !errors.Is(err, errNoInstalledApp)
}

func pins(ctx context.Context, winget func(args ...string) (string, int, error)) (isPinned func(ref string) bool, err error) {
	out, code, err := winget("pin", "list", "--source", "winget", "--disable-interactivity")
	if err == nil {
		err = exitError(code)
	}
	if err != nil {
		return nil, err
	}
	return parsePins(out)
}

var listUpgrades = []string{"--upgrade-available", "--include-unknown", "--source", "winget", "--disable-interactivity"}

// upgradeList is one answer of Winget. table is its text when it was the plain table, and cut has the rows
// whose ID was too long for it.
type upgradeList struct {
	apps, cut  []driver.Update
	pinsHidden bool
	table      string
}

func upgrades(ctx context.Context, winget func(args ...string) (string, int, error), more ...string) (list upgradeList, err error) {
	isTable := false
	out, err := askAgain(ctx, func() (out string, err error) {
		out, isTable, err = listDetails(winget, slices.Concat(listUpgrades, more)...)
		return out, err
	})
	switch {
	case err != nil:
	case isTable:
		list.table = out
		list.apps, list.cut, list.pinsHidden, err = parseUpgradeTable(out)
	default:
		list.apps, list.pinsHidden, err = parseUpgrades(out)
	}
	return list, err
}

func plainUpgrades(ctx context.Context, winget func(args ...string) (string, int, error)) (string, error) {
	return askAgain(ctx, func() (string, error) {
		out, code, err := winget(slices.Concat([]string{"list"}, listUpgrades)...)
		if err == nil {
			err = exitError(code)
		}
		return out, err
	})
}

// errNoInstalledApp means that no installed app fits the call. For a list of all apps, Winget then could
// not read them, for example because another program uses its data.
var errNoInstalledApp = unreadable("no installed app was found")

// retryDelay is the pause before the second try, as long as the one of `capture`.
var retryDelay = 2 * time.Second

// askAgain runs winget, and once more when it found no installed app.
func askAgain(ctx context.Context, winget func() (string, error)) (string, error) {
	for first := true; ; first = false {
		out, err := winget()
		if err == nil {
			return out, nil
		}
		if !first || !errors.Is(err, errNoInstalledApp) {
			return "", err
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(retryDelay):
		}
	}
}

// exitError maps the exit codes of Winget (AppInstallerErrors.h) to a reason.
func exitError(code int) error {
	switch uint32(code) {
	case 0:
		return nil
	case 0x8A150014:
		return errNoInstalledApp
	case 0x8A150019:
		return driver.ErrUpdatesNeedAdministrator
	case 0x8A150046: // the person has not accepted the agreements of the source
		return driver.ErrUpdatesNeedPersonalAnswer
	case 0x8A150045, 0x8A15004B, 0x8A15000F, 0x80072EE7: // a source cannot be opened, or its name is not found
		return driver.ErrUpdatesUnreachable
	}
	return fmt.Errorf("winget ended with exit code %#x", uint32(code))
}

var (
	// upgradeHeading is "Name [Id]", with "(2/7) " before it when a part of the list has several apps.
	upgradeHeading = regexp.MustCompile(`^(?:\((\d+)/(\d+)\) )?(.*) \[(.*)\]$`)
	// offeredVersion is "  winget [1.2.3]". The name of the source is the same in every language.
	offeredVersion = regexp.MustCompile(`^\s+winget \[(.*)\]$`)
	// listedEntry is "Local Identifier: ARP\Machine\X64\Key". The part after the label is the same in
	// every language, and the Korean label has no colon. Winget writes "Arm64" and "X64".
	listedEntry = regexp.MustCompile(`[: ] *(ARP\\(?:Machine|User)\\(?i:X64|X86|ARM64)\\.+)$`)
)

// parseUpgrades reads the output of `winget list --details`. Winget translates every label, so the
// reader uses only the order of the lines, the brackets, the name of the source and the names of
// options. Apps come in up to three parts: ordinary ones, those that update only by name, and those
// with a blocking pin. The result says whether Winget reports pins that it left out.
func parseUpgrades(out string) ([]driver.Update, bool, error) {
	var (
		apps                      []driver.Update
		pinsHidden                bool
		inApp, hasVersion, isDone bool // where the reader is in the lines of one app
		at, of                    int  // the last "(at/of)" of the current part
		texts                     int  // lines that belong to no app
	)
	for _, line := range strings.Split(out, "\n") {
		line = withoutProgress(line)
		blank := strings.TrimSpace(line) == ""
		indented := !blank && (line[0] == ' ' || line[0] == '\t')
		heading := upgradeHeading.FindStringSubmatch(line)

		switch {
		case inApp && !hasVersion:
			_, version, isField := strings.Cut(line, ":")
			if indented || !isField {
				return nil, false, unreadable("an app without a version")
			}
			// Winget writes "Unknown" in every language, and "< 2.0" for a version that it only
			// derives from the sources.
			if version = strings.TrimSpace(version); version != "Unknown" && !strings.HasPrefix(version, "<") && !strings.HasPrefix(version, ">") {
				apps[len(apps)-1].Version = version
			}
			hasVersion = true
		case blank:
			inApp = false
		case indented:
			if m := offeredVersion.FindStringSubmatch(line); m != nil && inApp {
				apps[len(apps)-1].Available, isDone = m[1], true
			}
		case heading != nil && (heading[1] != "" || !inApp || isDone):
			next, last := 1, 1
			if heading[1] != "" {
				next, _ = strconv.Atoi(heading[1])
				last, _ = strconv.Atoi(heading[2])
			}
			if starts := next == 1 && at == of; !starts && (next != at+1 || last != of) {
				return nil, false, unreadable("an app is missing")
			}
			at, of = next, last
			apps = append(apps, driver.Update{Name: heading[3], Ref: heading[4]})
			inApp, hasVersion, isDone = true, false, false
		case inApp && !isDone:
			if entry := listedEntry.FindStringSubmatch(line); entry != nil {
				apps[len(apps)-1].Listed = strings.TrimSpace(entry[1])
			}
		case strings.Contains(line, "--include-pinned"):
			inApp, pinsHidden = false, true
		case len(apps) == 0 && strings.Contains(line, "winget"):
			// Winget names the source that failed, goes on with what it has, and ends with 0.
			return nil, false, driver.ErrUpdatesUnreachable
		default:
			inApp = false
			texts++
		}
	}
	if at != of || inApp && !hasVersion {
		return nil, false, unreadable("the end is missing")
	}
	// Without updates, Winget says so in one line. After version 1.30.320 it does not when a pin holds one.
	if len(apps) == 0 && texts != 1 && !(pinsHidden && texts == 0) {
		return nil, false, unreadable("no app and no message")
	}
	return apps, pinsHidden, nil
}

// offered finds the version that the update of an app brings in the plain `winget list`. In a narrow
// window Winget cuts the ID. The result is empty when the table does not name one version for certain.
func offered(table string, app driver.Update) string {
	offer := ""
	for _, line := range strings.Split(table, "\n") {
		words := strings.Fields(withoutProgress(line))
		for i, word := range words {
			start, isCut := strings.CutSuffix(word, "…")
			if word != app.Ref && !(isCut && strings.HasPrefix(app.Ref, start)) {
				continue
			}
			version, isRow := strings.CutPrefix(strings.Join(words[i+1:], " "), app.Version+" ")
			version = strings.TrimSpace(strings.TrimSuffix(" "+version, " winget")) // the column of the source
			if !isRow || version == offer {
				continue
			}
			if offer != "" || strings.HasSuffix(version, "…") { // Winget cuts a version too
				return ""
			}
			offer = version
		}
	}
	return offer
}

// withoutProgress removes what a progress bar leaves in front of a line, and the end of the line.
func withoutProgress(line string) string {
	line = strings.TrimRight(line, "\r")
	return line[strings.LastIndexByte(line, '\r')+1:]
}

func unreadable(why string) error { return fmt.Errorf("%w: %s", driver.ErrUpdatesUnreadable, why) }
