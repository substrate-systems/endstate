// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/driver/flatpak"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

var (
	errFlatpakProfileVersionUnsupported = errors.New("the installed Flatpak version has no supported profile")
	//lint:ignore ST1005 the sentence begins with a name
	errFlatpakProfileAmbiguous       = errors.New("Flatpak found more than one installed branch or copy")
	errFlatpakProfileLauncherChanged = errors.New("the effective desktop launcher differs from the packaged app launcher")
)

type flatpakProfileReader interface {
	ConfigInstallations(context.Context, string) ([]flatpak.ConfigInstallation, error)
	ConfigProfileLauncher(context.Context, flatpak.ConfigInstallation) (string, error)
	DefaultConfigAccessible(context.Context, flatpak.ConfigInstallation, []string, []string) (bool, error)
}

func profileDetector(module *modules.Module) (modules.InstanceDetectorDef, bool) {
	if module != nil && module.Config != nil && len(module.Config.InstanceDetectors) == 1 {
		detector := module.Config.InstanceDetectors[0]
		return detector, detector.ProfileMarker != ""
	}
	return modules.InstanceDetectorDef{}, false
}

// readFlatpakProfile keeps the package version even before the app creates a
// profile. The path detector checks for the app's marker and matching series.
func readFlatpakProfile(ctx context.Context, module *modules.Module, detector modules.InstanceDetectorDef, validation *validationmode.Context) ([]modules.PackageEvidence, error) {
	backend, err := newFlatpakDriverFn()
	if err != nil {
		return nil, err
	}
	reader, ok := backend.(flatpakProfileReader)
	if !ok {
		//lint:ignore ST1005 the sentence begins with a name
		return nil, fmt.Errorf("Flatpak could not inspect the installed configuration profile")
	}
	installed, err := reader.ConfigInstallations(ctx, module.FlatpakProfileRef)
	if err != nil || len(installed) == 0 {
		return nil, err
	}
	if len(installed) != 1 {
		return nil, errFlatpakProfileAmbiguous
	}
	current := installed[0]
	version := modules.NewVersionEvidence(current.Version)
	if !version.Numeric {
		//lint:ignore ST1005 the sentence begins with a name
		return nil, fmt.Errorf("Flatpak did not report the installed version")
	}
	var generations []*modules.GenerationDef
	for index := range module.Config.Sets {
		if generation, err := modules.SelectGeneration(&module.Config.Sets[index], version); err == nil {
			generations = append(generations, generation)
		}
	}
	if len(generations) == 0 {
		return nil, errFlatpakProfileVersionUnsupported
	}
	redirects := []string{"XDG_CONFIG_HOME", "HOST_XDG_CONFIG_HOME"}
	if name := detector.ProfileOverrideEnv; name != "" {
		if _, redirected := os.LookupEnv(name); redirected {
			return nil, fmt.Errorf("the app's profile location has been overridden")
		}
		redirects = append(redirects, name)
	}
	launcher, err := reader.ConfigProfileLauncher(ctx, current)
	if err != nil {
		return nil, err
	}
	sameLauncher, err := discovery.MatchesPackagedLauncher(module.FlatpakProfileRef, launcher)
	if err != nil {
		return nil, err
	}
	if !sameLauncher {
		return nil, errFlatpakProfileLauncherChanged
	}
	resolve := config.ResolveHostEnginePath
	if validation != nil {
		resolve = func(authored string) (string, error) {
			return validation.ResolveHostPattern(authored, validationmode.HostPathPolicy{AllowRoot: true})
		}
	}
	profileDir, err := resolve(detector.Glob)
	if err != nil {
		return nil, err
	}
	// Flatpak's read-only query cannot project missing parents created at
	// launch. Check the effective environment now and query file access when
	// the app has created its marker. Until then only the version is evidence.
	marker, err := os.Lstat(filepath.Join(profileDir, detector.ProfileMarker))
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("the installed app's profile could not be inspected")
	}
	if marker != nil && !marker.Mode().IsRegular() {
		return nil, fmt.Errorf("the installed app's profile marker is not a regular file")
	}
	var paths []string
	if marker != nil {
		paths, err = flatpakProfilePaths(resolve, profileDir, generations)
		if err != nil {
			return nil, err
		}
	}
	accessible, err := reader.DefaultConfigAccessible(ctx, current, paths, redirects)
	if err != nil {
		return nil, err
	}
	if !accessible {
		//lint:ignore ST1005 the sentence begins with a name
		return nil, fmt.Errorf("Flatpak does not use a writable default profile at the declared location")
	}
	return []modules.PackageEvidence{{
		Backend: "flatpak", Driver: "flatpak", Platform: modules.PlatformLinux, Ref: current.Ref,
		RawVersion: current.Version, DefaultProfile: marker != nil,
	}}, nil
}

// flatpakProfilePaths includes declared settings because an override can hide
// an individual file or folder while leaving its parent writable.
func flatpakProfilePaths(resolve func(string) (string, error), profileDir string, generations []*modules.GenerationDef) ([]string, error) {
	paths := map[string]bool{profileDir: true}
	for _, generation := range generations {
		var authored []string
		if generation.Capture != nil {
			for _, file := range generation.Capture.Files {
				authored = append(authored, file.Source)
			}
		}
		for _, action := range generation.Restore {
			authored = append(authored, action.Target)
		}
		for _, coordinate := range authored {
			path, err := resolve(coordinate)
			if err != nil {
				return nil, err
			}
			relative, err := filepath.Rel(profileDir, path)
			if err != nil || !filepath.IsLocal(relative) {
				return nil, fmt.Errorf("a settings path lies outside the declared profile")
			}
			paths[path] = true
		}
	}
	return slices.Sorted(maps.Keys(paths)), nil
}

// readConfigEvidence gives each qualified profile its own installation evidence
// even when the package was split into a side lane or restore installs nothing.
func readConfigEvidence(ctx context.Context, source configRestoreEvidenceSource, request configRestoreDetectionRequest) (configRestoreDetectionEvidence, error) {
	ordinary := maps.Clone(request.Modules)
	var profileIDs []string
	for id, module := range request.Modules {
		if _, qualified := profileDetector(module); qualified {
			profileIDs = append(profileIDs, id)
			delete(ordinary, id)
		}
	}
	if len(profileIDs) == 0 {
		return source.Snapshot(ctx, request)
	}
	current, err := source.Snapshot(ctx, configRestoreDetectionRequest{Pass: request.Pass, Modules: ordinary})
	if err != nil {
		return current, err
	}
	if current.PackagesByModule == nil {
		current.PackagesByModule = map[string][]modules.PackageEvidence{}
	}
	slices.Sort(profileIDs)
	for _, id := range profileIDs {
		module := request.Modules[id]
		detector, _ := profileDetector(module)
		packages, err := readFlatpakProfile(ctx, module, detector, currentValidationMode)
		current.PackagesByModule[id] = packages
		if err != nil {
			current.Failures = append(current.Failures, configRestoreDetectionFailure{
				ModuleID: id, Driver: "flatpak", Ref: module.FlatpakProfileRef, Detail: err.Error(),
			})
		}
	}
	return current, ctx.Err()
}
