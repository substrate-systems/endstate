// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package flatpak

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestConfigInstallationsKeepBranchesAndScopes(t *testing.T) {
	const inventory = "list --app --columns=application,ref,version,installation"
	var calls []string
	d := &Driver{ExecCommand: scripted(map[string]response{
		inventory: {stdout: "org.example.Paint\torg.example.Paint/x86_64/stable\t3.2.8\tuser\n" +
			"org.example.Paint\torg.example.Paint/x86_64/stable\t3.0.6\tsystem\n" +
			"org.example.Paint\torg.example.Paint/x86_64/beta\t\tuser\n" +
			"org.example.Other\torg.example.Other/x86_64/stable\t1.0\tuser\n"},
	}, &calls)}
	got, err := d.ConfigInstallations(context.Background(), "org.example.Paint")
	if err != nil {
		t.Fatal(err)
	}
	want := []ConfigInstallation{
		{Ref: "org.example.Paint/x86_64/stable", Version: "3.2.8", Scope: "user"},
		{Ref: "org.example.Paint/x86_64/stable", Version: "3.0.6", Scope: "system"},
		{Ref: "org.example.Paint/x86_64/beta", Scope: "user"},
	}
	if !slices.Equal(got, want) || !slices.Equal(calls, []string{inventory}) {
		t.Fatalf("installations %v, want %v; calls %v", got, want, calls)
	}
}

func TestConfigInstallationsRejectIncompleteMatchingRows(t *testing.T) {
	const inventory = "list --app --columns=application,ref,version,installation"
	var calls []string
	d := &Driver{ExecCommand: scripted(map[string]response{
		inventory: {stdout: "org.example.Paint\torg.example.Paint/x86_64/stable\t3.2.8\n"},
	}, &calls)}
	if _, err := d.ConfigInstallations(context.Background(), "org.example.Paint"); err == nil {
		t.Fatal("an app without an installation scope was treated as observable")
	}
}

func TestDefaultConfigAccessibleChecksTheSelectedInstallation(t *testing.T) {
	const permissions = "info --user --show-permissions -- org.example.Paint/x86_64/stable"
	const fileAccess = "info --user --file-access=/fixture/config -- org.example.Paint/x86_64/stable"
	const childAccess = "info --user --file-access=/fixture/config/palette.dat -- org.example.Paint/x86_64/stable"
	installed := ConfigInstallation{Ref: "org.example.Paint/x86_64/stable", Version: "3.2.8", Scope: "user"}
	for _, tc := range []struct {
		name, metadata, access, child string
		unstarted, want               bool
		calls                         []string
	}{
		{name: "default profile", metadata: "[Context]\nfilesystems=xdg-config/Example:create;\n", access: "read-write\n", child: "read-write\n", want: true, calls: []string{permissions, fileAccess, childAccess}},
		{name: "redirected profile", metadata: "[Context]\n[Environment]\nEXAMPLE_PROFILE=other\n", calls: []string{permissions}},
		{name: "empty redirect is still an override", metadata: "[Context]\n[Environment]\nEXAMPLE_PROFILE=\n", calls: []string{permissions}},
		{name: "profile hidden", metadata: "[Context]\n", access: "hidden\n", calls: []string{permissions, fileAccess}},
		{name: "file hidden inside profile", metadata: "[Context]\n", access: "read-write\n", child: "hidden\n", calls: []string{permissions, fileAccess, childAccess}},
		{name: "profile not yet created", metadata: "[Context]\n", unstarted: true, want: true, calls: []string{permissions}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			d := &Driver{ExecCommand: scripted(map[string]response{
				permissions: {stdout: tc.metadata},
				fileAccess:  {stdout: tc.access},
				childAccess: {stdout: tc.child},
			}, &calls)}
			paths := []string{"/fixture/config", "/fixture/config/palette.dat"}
			if tc.unstarted {
				paths = nil
			}
			got, err := d.DefaultConfigAccessible(context.Background(), installed, paths, []string{"EXAMPLE_PROFILE"})
			if err != nil || got != tc.want || !slices.Equal(calls, tc.calls) {
				t.Fatalf("default config = %v, %v with calls %v; want %v with %v", got, err, calls, tc.want, tc.calls)
			}
		})
	}
}

func TestConfigProfileLauncherIdentifiesTheFlathubDeployment(t *testing.T) {
	const appID = "org.example.Paint"
	const ref = appID + "/x86_64/stable"
	const origin = "info --user --show-origin -- " + ref
	const remotes = "remotes --user --columns=name,options,url"
	const location = "info --user --show-location -- " + ref
	// Scoped output from Flatpak 1.18.6, with and without remote options.
	const userRemote = "flathub\t\thttps://dl.flathub.org/repo/\n"
	const systemRemote = "flathub\tfiltered\thttps://dl.flathub.org/repo/\n"
	for _, test := range []struct {
		name, remoteRow string
		want            bool
		namedSystem     bool
	}{
		{name: "verified Flathub in the user installation", remoteRow: userRemote, want: true},
		{name: "verified Flathub in a named installation", remoteRow: systemRemote, want: true, namedSystem: true},
		{name: "forked package", remoteRow: strings.Replace(userRemote, "dl.flathub.org", "example.invalid", 1)},
		{name: "verification disabled", remoteRow: strings.Replace(userRemote, "\t\t", "\tno-gpg-verify\t", 1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			scope := "user"
			if test.namedSystem {
				scope = "system (example-apps)"
			}
			origin, remotes, location := origin, remotes, location
			if test.namedSystem {
				origin = "info --installation=example-apps --show-origin -- " + ref
				remotes = "remotes --installation=example-apps --columns=name,options,url"
				location = "info --installation=example-apps --show-location -- " + ref
			}
			var calls []string
			deployment := t.TempDir()
			d := &Driver{ExecCommand: scripted(map[string]response{
				origin:   {stdout: "flathub\n"},
				remotes:  {stdout: test.remoteRow},
				location: {stdout: deployment + "\n"},
			}, &calls)}
			got, err := d.ConfigProfileLauncher(context.Background(), ConfigInstallation{Ref: ref, Scope: scope})
			if !test.want {
				if !errors.Is(err, ErrProfileOriginUnsupported) || got != "" || !slices.Equal(calls, []string{origin, remotes}) {
					t.Fatalf("unqualified build returned %q, %v with calls %v", got, err, calls)
				}
				return
			}
			want := filepath.Join(deployment, "export", "share", "applications", appID+".desktop")
			if err != nil || got != want || !slices.Equal(calls, []string{origin, remotes, location}) {
				t.Fatalf("launcher = %q, %v, calls %v; want %q", got, err, calls, want)
			}
		})
	}
}
