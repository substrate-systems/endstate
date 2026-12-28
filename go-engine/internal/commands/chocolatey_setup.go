// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"fmt"

	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// errNoChocolatey is the error of the apps from Chocolatey while Endstate cannot use it.
//
//lint:ignore ST1005 the sentence begins with a name
var errNoChocolatey = errors.New("Chocolatey is not set up on this computer")

// laneSkipReason is the reason of an app whose lane gives err: it waits for the one-time setup, or
// its lane takes no part.
func laneSkipReason(err error) string {
	if errors.Is(err, errNoChocolatey) {
		return "backend_unavailable"
	}
	return driver.ReasonFiltered
}

// chocolateyConsent adds to consent what the warnings about the setup of Chocolatey need.
func chocolateyConsent(consent Consent, apps []manifest.App, warnings *[]CommandWarning) Consent {
	for _, app := range apps {
		if fromChocolatey(app) && !app.Installed {
			consent.Programs++
		}
	}
	consent.Warn = func(w CommandWarning) { *warnings = append(*warnings, w) }
	return consent
}

// chocolateyWaits says that apps wait for the setup of Chocolatey, or why this computer cannot start it.
func chocolateyWaits(apps int, setup bootstrap.Setup) CommandWarning {
	if setup.Failure != "" {
		return chocolateyMissing(apps, setup.Failure, setup)
	}
	come, these := "1 app here comes", "this app is"
	if apps > 1 {
		come, these = fmt.Sprintf("%d apps here come", apps), "these apps are"
	}
	return CommandWarning{Code: WarningBackendSetupRequired, Message: come +
		" from Chocolatey, a free service that installs apps on Windows. Endstate can set it up once. Windows then asks for an administrator's yes. Without it, " +
		these + " left out and everything else goes on."}
}

// chocolateyMissing says why there is no Chocolatey after the setup, or why the setup cannot start. Raw
// output of a tool stays in the error event.
func chocolateyMissing(apps int, failure bootstrap.SetupFailure, setup bootstrap.Setup) CommandWarning {
	out := "1 app is left out"
	if apps > 1 {
		out = fmt.Sprintf("%d apps are left out", apps)
	}
	switch failure {
	case bootstrap.SetupCancelled:
		return CommandWarning{Code: WarningBackendSetupCancelled,
			Message: "Windows did not get an administrator's yes, so Chocolatey is not set up and " + out + ". To set it up, apply again and agree when Windows asks."}
	case bootstrap.SetupNotAuthorized:
		return CommandWarning{Code: WarningBackendSetupNotAuthorized,
			Message: "A rule of this computer does not allow the setup of Chocolatey, so " + out + ". The person who manages this computer can change that."}
	case bootstrap.SetupNoWinget:
		return CommandWarning{Code: WarningBackendSetupBlocked,
			Message: "Endstate sets Chocolatey up through WinGet, and this computer has no WinGet, so " + out + ". Install “App Installer” from the Microsoft Store, then try again."}
	case bootstrap.SetupFoundBroken:
		return CommandWarning{Code: WarningBackendSetupBlocked,
			Message: "Chocolatey is on this computer but does not answer, and Endstate does not change it, so " + out + ". Repair Chocolatey, then try again."}
	default:
		return CommandWarning{Code: WarningBackendSetupFailed,
			Message: fmt.Sprintf("The setup of Chocolatey did not finish, so %s. To see the cause, run this command in a terminal: `%s`", out, setup.TerminalCommand)}
	}
}
