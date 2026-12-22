// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"os"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/dconf"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig"
)

// desktopSettingsBackend reads and writes desktop values. It connects to nothing
// until a module names a desktop target. Tests inject a hermetic backend here.
var desktopSettingsBackend desktopsettings.Mutator = desktopBackends{gsettings: dconf.NewSystem(), kconfig: kconfig.NewSystem()}

func desktopSettingsContext(ctx context.Context) context.Context {
	return desktopsettings.WithBackend(ctx, desktopSettingsBackend)
}

// desktopBackends serves each target through the backend of its family.
type desktopBackends struct{ gsettings, kconfig desktopsettings.Mutator }

var (
	_ desktopsettings.PlanChecker = desktopBackends{}
	_ desktopsettings.Releaser    = desktopBackends{}
	_ desktopsettings.Undoer      = desktopBackends{}
)

func (b desktopBackends) of(target desktopsettings.Target) desktopsettings.Mutator {
	if target.Backend() == "kconfig" {
		return b.kconfig
	}
	return b.gsettings
}

func (b desktopBackends) Read(ctx context.Context, target desktopsettings.Target) (desktopsettings.Observation, error) {
	return b.of(target).Read(ctx, target)
}

func (b desktopBackends) Write(ctx context.Context, target desktopsettings.Target, scope string, value desktopsettings.Value) error {
	return b.of(target).Write(ctx, target, scope, value)
}

// Undo serves each target through the undo form of its family's backend.
func (b desktopBackends) Undo() desktopsettings.Mutator {
	return desktopBackends{gsettings: desktopsettings.Undo(b.gsettings), kconfig: desktopsettings.Undo(b.kconfig)}
}

// Release forwards the question, so the version range decides before a read.
func (b desktopBackends) Release(ctx context.Context, target desktopsettings.Target) (string, error) {
	return desktopsettings.Release(ctx, b.of(target), target)
}

// CheckPlan forwards the check to a backend that has one. A router that hid it
// would let a preview promise a change that only the write refuses.
func (b desktopBackends) CheckPlan(ctx context.Context, target desktopsettings.Target, prior, desired desktopsettings.Value) error {
	if checker, ok := b.of(target).(desktopsettings.PlanChecker); ok {
		return checker.CheckPlan(ctx, target, prior, desired)
	}
	return nil
}

// WarningDesktopSettingsNotRead says that a capture outside the desktop left its settings out.
const WarningDesktopSettingsNotRead = "desktop_settings_not_read"

// desktopNotReadWarnings warns once when a desktop is installed and the capture runs in
// no graphical session, as over ssh. In a graphical session it says nothing: an installed
// shell does not show which desktop the person uses, and a login manager can bring one.
func desktopNotReadWarnings(planning captureConfigPlanning) []CommandWarning {
	if os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != "" {
		return nil
	}
	if !planning.DesktopAbsent || !desktopShellInstalledFn("gnome-shell") && !desktopShellInstalledFn("plasmashell") {
		return nil
	}
	return []CommandWarning{{
		Code:    WarningDesktopSettingsNotRead,
		Message: "The desktop settings of this computer were not read, because this capture runs outside a graphical session. To include the settings of GNOME or Plasma, run the capture from that desktop.",
	}}
}

// desktopShellInstalledFn reports whether the program of a desktop shell is installed.
var desktopShellInstalledFn = func(name string) bool {
	_, err := desktopsettings.LookTool(name)
	return err == nil
}
