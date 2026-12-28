// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package flatpak

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
)

// ErrProfileOriginUnsupported means the lookup found a build outside verified Flathub.
var ErrProfileOriginUnsupported = errors.New("the installed build does not use a verified Flathub remote")

// ConfigInstallation identifies one installed build whose profile can be checked.
// Ref includes the application ID, architecture, and branch.
type ConfigInstallation struct {
	Ref, Version, Scope string
}

// ConfigInstallations preserves every copy of the named app. An ordinary
// installation check can choose a preferred copy; profile discovery needs to
// see competing branches and scopes before it can name a write destination.
func (d *Driver) ConfigInstallations(ctx context.Context, appID string) ([]ConfigInstallation, error) {
	limited := *d
	limited.ExecCommand = query.Within(ctx, d.ExecCommand)
	exitCode, output, err := limited.run("list", "--app", "--columns=application,ref,version,installation")
	if err != nil {
		return nil, err
	}
	if exitCode != 0 {
		return nil, fmt.Errorf("flatpak list could not read installed applications (exit code %d)", exitCode)
	}
	var installed []ConfigInstallation
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Split(strings.TrimSuffix(line, "\r"), "\t")
		if strings.TrimSpace(fields[0]) != appID {
			continue
		}
		if len(fields) != 4 {
			return nil, fmt.Errorf("flatpak list did not return a complete record for %q", appID)
		}
		ref, scope := strings.TrimSpace(fields[1]), strings.TrimSpace(fields[3])
		parts := strings.Split(ref, "/")
		if len(parts) != 3 || parts[0] != appID || parts[1] == "" || parts[2] == "" || scope == "" {
			return nil, fmt.Errorf("flatpak list did not identify one installation for %q", appID)
		}
		installed = append(installed, ConfigInstallation{Ref: ref, Version: strings.TrimSpace(fields[2]), Scope: scope})
	}
	return installed, nil
}

func (install ConfigInstallation) cliScope() string {
	switch install.Scope {
	case "user":
		return "--user"
	case "system":
		return "--system"
	default:
		name := install.Scope
		if inner, ok := strings.CutPrefix(name, "system ("); ok {
			if parsed, ok := strings.CutSuffix(inner, ")"); ok {
				name = parsed
			}
		}
		return "--installation=" + name
	}
}

// ConfigProfileLauncher locates the desktop entry exported by the selected
// deployment. The documented layout belongs to the build from Flathub.
func (d *Driver) ConfigProfileLauncher(ctx context.Context, installation ConfigInstallation) (string, error) {
	limited := *d
	limited.ExecCommand = query.Within(ctx, d.ExecCommand)
	scope := installation.cliScope()
	origin, err := limited.configInfo(scope, "--show-origin", installation.Ref)
	if err != nil {
		return "", err
	}
	// Flatpak strips trailing whitespace from each row. Keep the optional
	// flags between the two populated columns.
	code, output, err := limited.run("remotes", scope, "--columns=name,options,url")
	if err != nil || code != 0 {
		//lint:ignore ST1005 the sentence begins with a name
		return "", fmt.Errorf("Flatpak could not identify the origin of the installed build")
	}
	supported := false
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Split(strings.TrimSuffix(line, "\r"), "\t")
		if len(fields) != 3 || strings.TrimSpace(fields[0]) != origin {
			continue
		}
		options := strings.FieldsFunc(fields[1], func(r rune) bool { return r == ',' || r == ' ' })
		url := strings.TrimRight(strings.TrimSpace(fields[2]), "/")
		supported = (url == "https://dl.flathub.org/repo" || url == "https://flathub.org/repo") &&
			!slices.Contains(options, "no-gpg-verify")
	}
	if !supported {
		return "", ErrProfileOriginUnsupported
	}
	deployment, err := limited.configInfo(scope, "--show-location", installation.Ref)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(deployment) {
		//lint:ignore ST1005 the sentence begins with a name
		return "", fmt.Errorf("Flatpak did not identify an installed launcher directory")
	}
	appID, _, _ := strings.Cut(installation.Ref, "/")
	return filepath.Join(deployment, "export", "share", "applications", appID+".desktop"), nil
}

// DefaultConfigAccessible checks the selected build's effective Flatpak context.
// A configured redirect or a hidden/read-only path cannot back the profile.
func (d *Driver) DefaultConfigAccessible(ctx context.Context, installation ConfigInstallation, paths, redirects []string) (bool, error) {
	limited := *d
	limited.ExecCommand = query.Within(ctx, d.ExecCommand)
	scope := installation.cliScope()
	permissions, err := limited.configInfo(scope, "--show-permissions", installation.Ref)
	if err != nil {
		return false, err
	}
	for _, name := range redirects {
		entry, err := configdoc.ReadINIEntry([]byte(permissions), "Environment", name)
		if err != nil {
			return false, fmt.Errorf("flatpak returned unreadable profile permissions")
		}
		if entry.Found {
			return false, nil
		}
	}
	for _, path := range paths {
		access, err := limited.configInfo(scope, "--file-access="+path, installation.Ref)
		if err != nil {
			return false, err
		}
		switch access {
		case "read-write":
		case "read-only", "hidden":
			return false, nil
		default:
			return false, fmt.Errorf("flatpak did not report profile access")
		}
	}
	return true, nil
}

func (d *Driver) configInfo(scope, query, ref string) (string, error) {
	exitCode, output, err := d.run("info", scope, query, "--", ref)
	if err != nil {
		return "", err
	}
	if exitCode != 0 {
		return "", fmt.Errorf("flatpak info could not read profile metadata (exit code %d)", exitCode)
	}
	return strings.TrimSpace(output), nil
}
