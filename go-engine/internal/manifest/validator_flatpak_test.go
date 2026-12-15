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
