// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// secretsRead has what this test does with each field of `secrets`. A new list needs its own line here and
// in SaveSecrets.
var secretsRead = map[string]bool{"Files": true, "RegistryKeys": true, "RegistryValues": true, "UnnamedFilesIn": true, "WithoutLogin": true, "Warning": false, "Restorer": false}

func TestEachListOfSecretsIsRead(t *testing.T) {
	for _, field := range reflect.VisibleFields(reflect.TypeOf(modules.SecretsDef{})) {
		if _, known := secretsRead[field.Name]; !known {
			t.Errorf("`secrets` has the field %s, and nothing says whether a save is read by it", field.Name)
		}
	}
	catalog, err := modules.GetCatalog(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	none := func() ([]byte, error) { return nil, os.ErrNotExist }
	all, seen := SecretsOfCatalog(catalog), map[string]int{}
	for id, module := range catalog {
		secrets := all.Of(id)
		check := func(declared *modules.SecretsDef, config *modules.ConfigDef) {
			if declared == nil {
				return
			}
			held := func(list, item string, is bool) {
				if seen[list]++; !is {
					t.Errorf("%s: %s of secrets.%s is not held back", id, item, list)
				}
			}
			for _, pattern := range declared.Files {
				if kind, _ := modules.ClassifySecretCoordinate(pattern); kind != modules.SecretCoordinateFilesystem {
					held("Files", pattern, secrets.HoldsValue(pattern, "any"))
					continue
				}
				var detectors []modules.InstanceDetectorDef
				if config != nil {
					detectors = config.InstanceDetectors
				}
				for _, one := range inAnyInstance(pattern, detectors) {
					held("Files", pattern, secrets.HoldsFile(strings.NewReplacer("**", "x", "*", "x", "?", "x").Replace(one), none))
				}
			}
			for _, key := range declared.RegistryKeys {
				held("RegistryKeys", key, secrets.HoldsValue(key, "any"))
			}
			for _, value := range declared.RegistryValues {
				held("RegistryValues", value.Key, secrets.HoldsValue(value.Key, value.ValueName))
			}
			for _, folder := range declared.UnnamedFilesIn {
				held("UnnamedFilesIn", folder, secrets.HoldsFile(folder+`\an-unnamed-file.txt`, none) && secrets.HoldsUnplaced())
			}
			for _, rule := range declared.WithoutLogin {
				held("WithoutLogin", rule.File, slices.ContainsFunc(secrets.rules[0].cleaned, func(known modules.FileWithoutLogin) bool { return known.File == rule.File }))
			}
		}
		check(module.Secrets, module.Config)
		for _, platform := range module.Platforms {
			check(platform.Secrets, platform.Config)
		}
		if module.Capture == nil || module.Secrets == nil || len(module.Secrets.UnnamedFilesIn) == 0 {
			continue
		}
		for _, file := range module.Capture.Files {
			if len(file.IncludeGlobs) == 0 && filepath.Ext(file.Source) != "" && !secrets.rules[0].holdsBack(modules.TargetPlace(file.Source)) {
				seen["captured"]++
				if secrets.HoldsFile(file.Source, none) {
					t.Errorf("%s: a capture takes %s, and a save of it holds it back", id, file.Source)
				}
			}
		}
	}
	for list, read := range secretsRead {
		if read && seen[list] == 0 {
			t.Errorf("the catalogue has nothing in secrets.%s, so this test proves nothing of it", list)
		}
	}
	if seen["captured"] == 0 {
		t.Error("no captured file was asked for")
	}
}
