// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package driver

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

// A package manager writes what it likes. A version that a person cannot read must count as
// unknown, and an update without a known installed version must not be counted.
func TestOffer_OnlyKnownVersionsArePassedOn(t *testing.T) {
	for name, tc := range map[string]struct {
		version, available string
		want               UpdateList
	}{
		"both known":                  {"2.5.0 (x64)", " 2.6.0 ", UpdateList{Updates: []Update{{Ref: "Example.Notes", Version: "2.5.0 (x64)", Available: "2.6.0"}}}},
		"offered version not named":   {"2.5.0", "", UpdateList{Updates: []Update{{Ref: "Example.Notes", Version: "2.5.0"}}}},
		"new build of the version":    {"2.5.0", "2.5.0", UpdateList{Updates: []Update{{Ref: "Example.Notes", Version: "2.5.0"}}}},
		"offered version cut":         {"2.5.0", "2.6.0-pré"[:9], UpdateList{Updates: []Update{{Ref: "Example.Notes", Version: "2.5.0"}}}},
		"offered version too long":    {"2.5.0", strings.Repeat("9", 5000), UpdateList{Updates: []Update{{Ref: "Example.Notes", Version: "2.5.0"}}}},
		"installed version not known": {"", "2.6.0", UpdateList{NotChecked: []NotChecked{{Ref: "Example.Notes", Reason: UpdateNoVersion}}}},
		"installed version cut":       {"2.5…", "2.6.0", UpdateList{NotChecked: []NotChecked{{Ref: "Example.Notes", Reason: UpdateNoVersion}}}},
		"installed version controls":  {"2.5\x1b[31m", "2.6.0", UpdateList{NotChecked: []NotChecked{{Ref: "Example.Notes", Reason: UpdateNoVersion}}}},
	} {
		t.Run(name, func(t *testing.T) {
			var got UpdateList
			if err := got.Offer(Update{Ref: "Example.Notes", Version: tc.version, Available: tc.available}); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("list = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// A name is only for the eyes, so a broken one costs the name and not the row.
func TestOfferAndSkip_KeepOnlyANameThatAPersonCanRead(t *testing.T) {
	for name, want := range map[string]string{"Example Notes (x64)": "Example Notes (x64)", " Example Notes ": "Example Notes", "": "", "Example No…": "", "Example\x1b[31m": "", "Caf\xc3": ""} {
		var list UpdateList
		if err := errors.Join(
			list.Offer(Update{Ref: "Example.Notes", Name: name, Version: "1"}),
			list.Offer(Update{Ref: "Example.Paint", Name: name}),
			list.Skip(NotChecked{Ref: "Example.Mixer", Name: name, Reason: UpdateNotOffered}),
		); err != nil {
			t.Fatalf("%q: %v", name, err)
		}
		if got := []string{list.Updates[0].Name, list.NotChecked[0].Name, list.NotChecked[1].Name}; !reflect.DeepEqual(got, []string{want, want, want}) {
			t.Errorf("name %q became %q, want %q", name, got, want)
		}
	}
}

// A row under a cut or foreign name would point the person to the wrong package. The columns of
// that list have moved, so the rest of it is no answer either.
func TestOfferAndSkip_RefuseARowWithoutAUsableName(t *testing.T) {
	for _, ref := range []string{"", "Example.No…", "Example.Caf\xc3", "Example Notes", "Example\x1b.Notes", "Example\u202e.Notes", strings.Repeat("e", 256)} {
		var list UpdateList
		if err := list.Offer(Update{Ref: ref, Version: "1"}); !errors.Is(err, ErrUpdatesUnreadable) {
			t.Errorf("Offer(%q) = %v, want an unreadable list", ref, err)
		}
		if err := list.Skip(NotChecked{Ref: ref, Reason: UpdateNotOffered}); !errors.Is(err, ErrUpdatesUnreadable) {
			t.Errorf("Skip(%q) = %v, want an unreadable list", ref, err)
		}
		if len(list.Updates)+len(list.NotChecked) != 0 {
			t.Errorf("%q has a row: %+v", ref, list)
		}
	}
}

type slowLedger struct{}

func (slowLedger) EnumerateInstalled() ([]InstalledPackage, error) {
	return []InstalledPackage{{Ref: "notes"}, {Ref: "paint"}}, nil
}

func (slowLedger) EnumerateInstalledWithin(ctx context.Context) ([]InstalledPackage, error) {
	<-ctx.Done()
	return []InstalledPackage{{Ref: "notes"}}, nil
}

// A package manager that was stopped can leave a list that looks whole.
func TestEnumerateInstalled_AListThatTheTimeEndedIsNoList(t *testing.T) {
	ctx, stop := context.WithTimeout(context.Background(), time.Millisecond)
	defer stop()
	if got, err := EnumerateInstalled(ctx, slowLedger{}); got != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("list = %v, error %v", got, err)
	}
	if got, err := EnumerateInstalled(context.Background(), slowLedger{}); len(got) != 2 || err != nil {
		t.Errorf("without a limit: list = %v, error %v", got, err)
	}
}
