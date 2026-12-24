// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package winget

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

func TestParseUpgradeTable(t *testing.T) {
	apps, _, err := parseUpgradeTable(realOutput(t, "table-winget-1.11.txt"))
	want := []driver.Update{{Ref: "ImageMagick.ImageMagick", Name: "ImageMagick 7.1.2-25 Q16-HDRI (64-bit) (2026-06…", Version: "7.1.2.25", Available: "7.1.2.38"}}
	if err != nil || !reflect.DeepEqual(apps, want) {
		t.Errorf("the real table = %+v, %v", apps, err)
	}

	const heading = "\r-\r                \rNom ID Version Disponible Source\r\n-----------------------\r\n"
	notes := driver.Update{Ref: "Example.Notes", Name: "Example Notes 2", Version: "2.5", Available: "2.6"}
	guessed, unknown := notes, notes
	guessed.Version, unknown.Version = "", ""
	other := driver.Update{Ref: "7example.7example", Name: "7-Example", Version: "24.08", Available: "25.01"}
	for name, tc := range map[string]struct {
		out    string
		want   []driver.Update
		hidden bool
	}{
		"two parts and pins": {
			heading + "Example Notes 2 Example.Notes 2.5 2.6 winget\r\n1 mise à niveau.\r\n\r\nLes paquets suivants :\r\n" + heading +
				"7-Example 7example.7example 24.08 25.01 winget\r\n1 paquet. L'argument --include-pinned.\r\n",
			[]driver.Update{notes, other}, true,
		},
		"a guessed version":      {heading + "Example Notes 2 Example.Notes < 2.5 2.6 winget\n", []driver.Update{guessed}, false},
		"an unknown version":     {heading + "Example Notes 2 Example.Notes Unknown 2.6 winget\n", []driver.Update{unknown}, false},
		"a shortened ref":        {heading + "Example Notes 2 Example.No… 2.5 2.6 winget\n", nil, false},
		"a version with a space": {heading + "Example Notes Example.Notes 2.5 SP1 2.6 winget\n", nil, false},
		"no offered version":     {heading + "Notes Example.Notes 2.5 winget\n", nil, false},
		"no table":               {"Something else.\nAnd more.\n", nil, false},
		"no output":              {"", nil, false},
		"no update":              {nothingFound, []driver.Update{}, false},
		"every update is pinned": {"\r-\r                \r" + nothingFound + pinsHidden, []driver.Update{}, true},
	} {
		apps, hidden, err := parseUpgradeTable(tc.out)
		if len(apps) != len(tc.want) || len(apps) > 0 && !reflect.DeepEqual(apps, tc.want) || hidden != tc.hidden || (err != nil) != (tc.want == nil) {
			t.Errorf("%s: %+v, %v, %v", name, apps, hidden, err)
		}
	}
	if _, _, err := parseUpgradeTable("Failed when searching source: winget\n" + nothingFound); !errors.Is(err, driver.ErrUpdatesUnreachable) {
		t.Errorf("a source that did not answer = %v", err)
	}
}

// Winget before 1.28 has no list with details. Its plain table gives everything but the entry in the
// uninstall list, so a third call has nothing to add.
func TestListUpdates_WithAnOlderWinget(t *testing.T) {
	defer func(was time.Duration) { retryDelay = was }(retryDelay)
	retryDelay = 0
	const (
		heading = "Name ID Version Available Source\n-----------------------\n"
		notes   = "Example Notes Example.Notes 2.5.0 "
		mixer   = "Example Mixer Example.Mixer 1.1 1.2 winget\n"
		paint   = "Example Paint Example.Paint Unknown 2.0 winget\n"
	)
	updates := func(apps ...driver.Update) driver.UpdateList { return driver.UpdateList{Updates: apps} }
	notesOffered := driver.Update{Ref: "Example.Notes", Name: "Example Notes", Version: "2.5.0", Available: "2.5.9"}
	mixerHeld := driver.Update{Ref: "Example.Mixer", Name: "Example Mixer", Version: "1.1", Available: "1.2", Held: true}
	some := updates(mixerHeld, notesOffered)
	some.NotChecked = []driver.NotChecked{{Ref: "Example.Paint", Name: "Example Paint", Reason: driver.UpdateNoVersion}}
	for name, tc := range map[string]struct {
		withPins, without string
		code, calls       int
		want              driver.UpdateList
		err               error
	}{
		// The pin of Example Notes lets in only 2.5.9.
		"some are pinned": {heading + mixer + notes + "2.6.0 winget\n" + paint, heading + notes + "2.5.9 winget\n" + paint + pinsHidden, 0, 4, some, nil},
		"all are pinned":  {heading + mixer, nothingFound + pinsHidden, 0, 4, updates(mixerHeld), nil},
		"no updates":      {nothingFound, "", 0, 2, updates(), nil},
		"a cut ID":        {heading + "Example Notes Example.No… 2.5.0 2.6.0 winget\n", "", 0, 2, updates(), driver.ErrUpdatesUnreadable},
		"no app at all":   {nothingFound, "", 0x8A150014, 4, updates(), driver.ErrUpdatesUnreadable},
	} {
		t.Run(name, func(t *testing.T) {
			var calls []string
			got, err := listUpdates(context.Background(), func(args ...string) (string, int, error) {
				calls = append(calls, "winget "+strings.Join(args, " "))
				switch {
				case slices.Contains(args, "--details"):
					return realOutput(t, "details-winget-1.11.txt"), unknownArgument, nil
				case slices.Contains(args, "--include-pinned"):
					return tc.withPins, tc.code, nil
				}
				return tc.without, tc.code, nil
			})
			if !errors.Is(err, tc.err) || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("list = %+v, %v; want %+v, %v", got, err, tc.want, tc.err)
			}
			if len(calls) != tc.calls || calls[0] != withPinsArgs || calls[1] != tableArgs+" --include-pinned" {
				t.Errorf("calls = %q", calls)
			}
		})
	}
}
