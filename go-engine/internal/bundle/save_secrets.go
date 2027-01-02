// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
)

// SaveSecrets answers for a module of a save whether a capture of today would leave out one of its files or
// values, because it can hold a login. An earlier version can have saved it. Like FileOfASave it asks by the
// text of the modules, because a folder of the old computer has no value here. What it cannot tell counts as a
// login: a file leaves the save as an ordinary one only when the catalogue says that it is no known login.
type SaveSecrets struct {
	rules   []*saveRules // of the module itself
	all     []*saveRules // of each module with secrets: a file can be at the place of another program
	unknown bool         // the catalogue does not say which module it is
}

// CatalogSecrets has the rules of the modules, so that each is read once for all modules of a save.
type CatalogSecrets struct {
	catalog map[string]*modules.Module
	rules   map[*modules.Module]*saveRules
	all     []*saveRules
}

// SecretsOfCatalog reads the rules of catalog.
func SecretsOfCatalog(catalog map[string]*modules.Module) *CatalogSecrets {
	c := &CatalogSecrets{catalog: catalog, rules: map[*modules.Module]*saveRules{}}
	for _, module := range catalog {
		r := rulesOfASave(module)
		c.rules[module] = r
		if r.hasFiles() || !r.scope.Empty() {
			c.all = append(c.all, r)
		}
	}
	return c
}

// Of gives the answers for the module id of a save: those of the module that has the name today, together with
// those of each module that took over a target of it.
func (c *CatalogSecrets) Of(id string) *SaveSecrets {
	s := &SaveSecrets{all: c.all}
	for _, module := range modules.HoldersOf(c.catalog, id) {
		s.rules = append(s.rules, c.rules[module])
	}
	s.unknown = len(s.rules) == 0
	return s
}

func rulesOfASave(module *modules.Module) *saveRules {
	r := &saveRules{module: module, at: func(authored string) string {
		return modules.TargetPlace(instanceWord.ReplaceAllString(authored, "*"))
	}}
	if module == nil {
		return r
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
	return r
}

// hasFiles says that a file of the module can hold a login.
func (r *saveRules) hasFiles() bool { return len(r.secrets)+len(r.named)+len(r.cleaned) > 0 }

// any reports whether holds says so for one of the modules.
func (s *SaveSecrets) any(holds func(*saveRules) bool) bool {
	return slices.ContainsFunc(s.rules, holds)
}

// HoldsFile reports whether the file that was at place can hold a login, by the rules of its module and by
// those of every other one, when a capture of its own does not take it. A module can have a rule by which a
// capture takes the login out of such a file, and a file that is as the rule makes it holds none.
func (s *SaveSecrets) HoldsFile(place string, read func() ([]byte, error)) bool {
	place = modules.TargetPlace(place)
	holds := func(r *saveRules) bool { return r.withholds(place) && !r.isCleanedAt(place, read) }
	return s.any(holds) || slices.ContainsFunc(s.all, holds) && !s.any(func(r *saveRules) bool { return r.takes(place) })
}

// HoldsGuess is HoldsFile for a place that only the capture of today gives to the name of the file. An earlier
// version can have had another file under this name, so beside that a capture of today has to take this one.
func (s *SaveSecrets) HoldsGuess(place string, read func() ([]byte, error)) bool {
	if s.HoldsFile(place, read) {
		return true
	}
	place = modules.TargetPlace(place)
	return s.any((*saveRules).hasFiles) && !s.any(func(r *saveRules) bool { return r.takes(place) || r.isCleanedAt(place, read) })
}

// HoldsUnplaced is HoldsFile for a file when neither the save nor the capture says where it was. So it can be
// each of the files that the module holds back.
func (s *SaveSecrets) HoldsUnplaced() bool { return s.unknown || s.any((*saveRules).hasFiles) }

func (r *saveRules) isCleanedAt(place string, read func() ([]byte, error)) bool {
	for i := range r.cleaned {
		if inside, is := rest(modules.TargetPlace(r.cleaned[i].File), place); is && inside == "" {
			content, err := read()
			return err == nil && isSavedWithout(&r.cleaned[i], content)
		}
	}
	return false
}

// HoldsExport reports whether an export of registry keys has something that a capture leaves out. It asks by the
// keys in the file and the rules of every module, whatever the save says of its place.
func (s *SaveSecrets) HoldsExport(read func() ([]byte, error)) bool {
	export, err := read()
	found := false
	if err == nil {
		err = registryfile.EachWritten(export, func(key, name string, value bool) {
			found = found || slices.ContainsFunc(s.all, func(r *saveRules) bool {
				return r.scope.ExcludesKey(key) || value && r.scope.ExcludesValue(key, name)
			})
		})
	}
	return err != nil && (s.HoldsRegistry() || s.HoldsUnplaced()) || found // what cannot be read can be any file
}

// HoldsValue is HoldsExport for a single registry value.
func (s *SaveSecrets) HoldsValue(key, name string) bool {
	return slices.ContainsFunc(s.all, func(r *saveRules) bool { return r.scope.ExcludesValue(key, name) })
}

// HoldsRegistry reports whether the module can have any registry value with a login.
func (s *SaveSecrets) HoldsRegistry() bool {
	return s.unknown || s.any(func(r *saveRules) bool { return !r.scope.Empty() })
}
