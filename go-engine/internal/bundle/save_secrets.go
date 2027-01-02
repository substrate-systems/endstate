// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"path"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// SaveSecrets answers for a save that a capture of today would leave out one of its files or values,
// because it can hold a login. An earlier version can have saved it. Like FileOfASave it asks by the text
// of the module, because a folder of the old computer has no value here.
type SaveSecrets struct{ rules *saveRules }

// SecretsOfASave gives the answers for module. Without a module nothing is known to be a login.
func SecretsOfASave(module *modules.Module) *SaveSecrets {
	r := &saveRules{module: module, at: func(authored string) string {
		return modules.TargetPlace(instanceWord.ReplaceAllString(authored, "*"))
	}}
	s := &SaveSecrets{rules: r}
	if module == nil {
		return s
	}
	r.scope, _ = modules.ResolveRegistrySecretScope(module)
	add := func(secrets *modules.SecretsDef, capture *modules.CaptureDef, restores []modules.RestoreDef, config *modules.ConfigDef) {
		for _, pattern := range filesystemSecretPatterns(r.read(secrets, config)) {
			r.secrets = append(r.secrets, modules.TargetPlace(pattern))
		}
		r.addAll(capture, restores, config)
	}
	add(module.Secrets, module.Capture, module.Restore, module.Config)
	for _, goos := range modules.PlatformOSes() {
		if form := module.SavedOn(goos); form != nil {
			add(form.Secrets, form.Capture, form.Restore, form.Config)
		}
		if platform := module.PlatformFor(goos); platform != nil {
			add(platform.Secrets, platform.Capture, platform.Restore, platform.Config)
		}
	}
	return s
}

// HoldsFile reports whether the file that was at place can hold a login. The module can have a rule by
// which a capture takes the login out of such a file, and a file that is as the rule makes it holds none.
func (s *SaveSecrets) HoldsFile(place string, read func() ([]byte, error)) bool {
	place = modules.TargetPlace(place)
	return s.rules.withholds(place) && !s.isCleaned(read, func(file string) bool {
		inside, is := rest(modules.TargetPlace(file), place)
		return is && inside == ""
	})
}

// HoldsName asks by the name of a file below the folder of its module, when neither the save nor the capture
// says where it was. Of a module with a folder in which only a named file is known to hold no login, every such
// file can hold one.
func (s *SaveSecrets) HoldsName(name string, read func() ([]byte, error)) bool {
	names := strings.Split(strings.ToLower(name), "/")
	is := func(pattern string) bool {
		parts := strings.Split(strings.ToLower(strings.ReplaceAll(pattern, `\`, "/")), "/")
		for len(parts) > 1 && strings.Trim(parts[len(parts)-1], "*") == "" {
			parts = parts[:len(parts)-1]
		}
		last := parts[len(parts)-1]
		return strings.Trim(last, "*") != "" && slices.ContainsFunc(names, func(name string) bool {
			matches, _ := path.Match(last, name)
			return matches || name == last
		})
	}
	return (len(s.rules.named) > 0 || slices.ContainsFunc(s.rules.secrets, is)) && !s.isCleaned(read, is)
}

func (s *SaveSecrets) isCleaned(read func() ([]byte, error), is func(file string) bool) bool {
	for i := range s.rules.cleaned {
		if is(s.rules.cleaned[i].File) {
			content, err := read()
			return err == nil && isSavedWithout(&s.rules.cleaned[i], content)
		}
	}
	return false
}

// HoldsKey reports whether the export of a registry key has something that a capture leaves out.
func (s *SaveSecrets) HoldsKey(key string, read func() ([]byte, error)) bool {
	if !s.rules.scope.Intersects(key) {
		return false
	}
	export, err := read()
	if err != nil {
		return true
	}
	_, whole := s.rules.withoutLogins(key, export)
	return !whole
}

// HoldsValue is HoldsKey for a single registry value.
func (s *SaveSecrets) HoldsValue(key, name string) bool {
	return s.rules.scope.ExcludesValue(key, name)
}
