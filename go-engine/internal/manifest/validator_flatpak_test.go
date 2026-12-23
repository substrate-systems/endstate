// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import "testing"

func TestValidateManifestApps_CrossOSFields(t *testing.T) {
	cases := []struct {
		name     string
		manifest Manifest
		wantCode string
	}{
		{"flatpak app with a linux ref", Manifest{Apps: []App{{ID: "code", Driver: "flatpak", Refs: map[string]string{"linux": "com.visualstudio.code"}}}}, ""},
		{"flatpak app without a linux ref", Manifest{Apps: []App{{ID: "code", Driver: "flatpak", Refs: map[string]string{"windows": "Microsoft.VisualStudioCode"}}}}, "FLATPAK_DRIVER_REQUIRES_LINUX_REF"},
		{"equivalents with an unknown manager", Manifest{Apps: []App{{ID: "rg", Refs: map[string]string{"linux": "ripgrep"}, Equivalents: map[string][]string{"yum": {"ripgrep"}}}}}, "UNSUPPORTED_PACKAGE_MANAGER"},
		{"a dash inside a ref", Manifest{Apps: []App{{ID: "demo", Refs: map[string]string{"linux": "demo-app", "windows": "Example.Demo-App"}}}}, ""},
		{"a ref that starts with a dash", Manifest{Apps: []App{{ID: "demo", Refs: map[string]string{"windows": "--demo"}}}}, "INVALID_PACKAGE_REF"},
		{"such a ref after a space", Manifest{Apps: []App{{ID: "demo", Driver: "chocolatey", Refs: map[string]string{"windows": " -demo"}}}}, "INVALID_PACKAGE_REF"},
		{"such a cask", Manifest{Apps: []App{{ID: "demo", Driver: "brew", Refs: map[string]string{"darwin": "Cask: -demo"}}}}, "INVALID_PACKAGE_REF"},
		{"such a ref of another system", Manifest{Apps: []App{{ID: "demo", Refs: map[string]string{"linux": "demo", "darwin": "-demo"}}}}, "INVALID_PACKAGE_REF"},
		{"every Chocolatey package", Manifest{Apps: []App{{ID: "demo", Driver: "chocolatey", Refs: map[string]string{"windows": " All"}}}}, "INVALID_PACKAGE_REF"},
		{"every Chocolatey package in a list", Manifest{Apps: []App{{ID: "demo", Driver: "chocolatey", Refs: map[string]string{"windows": "git;all"}}}}, "INVALID_PACKAGE_REF"},
		{"a Chocolatey package with such a part", Manifest{Apps: []App{{ID: "demo", Driver: "chocolatey", Refs: map[string]string{"windows": "all-demo"}}}}, ""},
		{"the word in another lane", Manifest{Apps: []App{{ID: "demo", Refs: map[string]string{"windows": "all", "linux": "all"}}}}, ""},
		{"sourceInventory with an unknown manager", Manifest{SourceInventory: map[string][]string{"unknown": {"vim"}}}, "UNSUPPORTED_PACKAGE_MANAGER"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateManifestApps(&tc.manifest)
			if tc.wantCode == "" {
				if len(errs) != 0 {
					t.Fatalf("errors = %+v, want none", errs)
				}
				return
			}
			if len(errs) != 1 || errs[0].Code != tc.wantCode {
				t.Fatalf("errors = %+v, want one %s", errs, tc.wantCode)
			}
		})
	}
}
