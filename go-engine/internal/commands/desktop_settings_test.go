// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
)

// plainBackend answers with its own name; checkedBackend also checks a plan.
type plainBackend struct{ name string }

func (b plainBackend) Read(context.Context, desktopsettings.Target) (desktopsettings.Observation, error) {
	return desktopsettings.Observation{Scope: b.name}, nil
}

func (b plainBackend) Write(context.Context, desktopsettings.Target, string, desktopsettings.Value) error {
	return errors.New(b.name)
}

type checkedBackend struct{ plainBackend }

func (b checkedBackend) CheckPlan(context.Context, desktopsettings.Target, desktopsettings.Value, desktopsettings.Value) error {
	return errors.New("plan " + b.name)
}

func TestDesktopBackendsRouteEachTargetToItsOwnBackend(t *testing.T) {
	ctx, value := context.Background(), desktopsettings.Value{Type: "boolean"}
	router := desktopBackends{gsettings: plainBackend{"gsettings"}, kconfig: checkedBackend{plainBackend{"kconfig"}}}
	for name, target := range map[string]desktopsettings.Target{
		"gsettings": {Schema: "org.example.interface", Path: "/org/example/interface/", Key: "show", Type: "boolean"},
		"kconfig":   {File: "kwinrc", Group: "Windows", Key: "Show", Type: "boolean"},
	} {
		if observed, err := router.Read(ctx, target); err != nil || observed.Scope != name {
			t.Errorf("read of %s went to %q: %v", name, observed.Scope, err)
		}
		if err := router.Write(ctx, target, "", value); err == nil || err.Error() != name {
			t.Errorf("write of %s went to %v", name, err)
		}
		// Only the KConfig backend refuses a plan. A router that hid that would let a
		// preview promise a change that the write refuses.
		err := router.CheckPlan(ctx, target, value, value)
		if want := name == "kconfig"; (err != nil) != want || want && err.Error() != "plan kconfig" {
			t.Errorf("plan check of %s = %v", name, err)
		}
	}
}

func TestDesktopSettingsCapabilityNamesTheBackendsOfThisHost(t *testing.T) {
	linux := desktopSettingsFeatureFor("linux")
	if !linux.Supported || len(linux.Backends) != 2 || linux.Backends[0] != "gsettings" || linux.Backends[1] != "kconfig" {
		t.Fatalf("Linux desktop settings = %+v", linux)
	}
	for _, goos := range []string{"windows", "darwin"} {
		if other := desktopSettingsFeatureFor(goos); other.Supported || other.Backends == nil || len(other.Backends) != 0 {
			t.Fatalf("%s advertised desktop settings: %+v", goos, other)
		}
	}
}
