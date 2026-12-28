// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// PackageEvidence is runtime evidence supplied by an engine package backend.
// Discovery never queries a backend itself, which keeps module declarations
// declarative and makes the evidence used for a run explicit.
type PackageEvidence struct {
	AppID      string `json:"appId,omitempty"`
	Backend    string `json:"backend"`
	Platform   string `json:"platform,omitempty"`
	Ref        string `json:"ref"`
	Driver     string `json:"driver,omitempty"`
	RawVersion string `json:"rawVersion,omitempty"`
	// DefaultProfile proves the selected installation can use its standard profile.
	DefaultProfile bool `json:"-"`
}

// InstanceEvidence records how a concrete config instance was found.
type InstanceEvidence struct {
	Type     string `json:"type"`
	AppID    string `json:"appId,omitempty"`
	Backend  string `json:"backend,omitempty"`
	Platform string `json:"platform,omitempty"`
	Ref      string `json:"ref,omitempty"`
	Driver   string `json:"driver,omitempty"`
	Path     string `json:"-"`
}

// ConfigInstance is one detected application/config root. Side-by-side roots
// remain separate instances even when their versions can be numerically
// compared.
type ConfigInstance struct {
	ID               string           `json:"id"`
	ModuleID         string           `json:"moduleId"`
	DetectorID       string           `json:"detectorId"`
	Root             string           `json:"-"`
	Version          VersionEvidence  `json:"version"`
	Evidence         InstanceEvidence `json:"evidence"`
	CanonicalLocator string           `json:"-"`
}

// DiscoveryOptions contains replaceable operating-system boundaries. A zero
// value uses filepath.Glob.
type DiscoveryOptions struct {
	Desktop         desktopsettings.Reader
	Glob            func(pattern string) ([]string, error)
	ResolveHostPath func(authored string) (string, error)
}

// InstancePathRole distinguishes host paths from portable bundle-relative
// paths. Portable paths are held to the stricter containment contract.
type InstancePathRole string

const (
	HostPath             InstancePathRole = "host"
	PortableRelativePath InstancePathRole = "portable-relative"
)

// StableInstanceID derives an opaque stable identifier from non-secret,
// canonical discovery coordinates.
func StableInstanceID(moduleID, detectorID, canonicalLocator string) string {
	hash := sha256.New()
	_, _ = hash.Write([]byte(moduleID))
	_, _ = hash.Write([]byte{0})
	_, _ = hash.Write([]byte(detectorID))
	_, _ = hash.Write([]byte{0})
	_, _ = hash.Write([]byte(canonicalLocator))
	return "instance-" + hex.EncodeToString(hash.Sum(nil))
}

type instanceAccumulator struct {
	instance    ConfigInstance
	rawVersions map[string]struct{}
}

// DiscoverInstances executes a schema-v2 module's declarative instance
// detectors. Package detectors consume only supplied evidence; path detectors
// expand and glob through the engine-owned boundary in DiscoveryOptions.
func DiscoverInstances(mod *Module, packages []PackageEvidence, options DiscoveryOptions) ([]ConfigInstance, error) {
	if mod == nil {
		return nil, fmt.Errorf("module is nil")
	}
	if mod.Config == nil || len(mod.Config.InstanceDetectors) == 0 {
		return []ConfigInstance{}, nil
	}

	glob := options.Glob
	if glob == nil {
		glob = filepath.Glob
	}

	accumulators := make(map[string]*instanceAccumulator)
	for _, detector := range mod.Config.InstanceDetectors {
		switch detector.Type {
		case "desktop":
			if detector.Desktop == nil {
				return nil, fmt.Errorf("desktop detector requires target")
			}
			// The range decides on the release first. A desktop outside it is not served,
			// whatever else it lacks, so nothing more is asked of it.
			version, err := desktopsettings.Release(context.Background(), options.Desktop, *detector.Desktop)
			if err != nil {
				return nil, err
			}
			if version == "" || mod.servesVersion(NewVersionEvidence(version)) {
				observed, err := desktopsettings.Read(context.Background(), options.Desktop, *detector.Desktop)
				if err != nil {
					return nil, err
				}
				version = observed.Version
			}
			locator := detector.Desktop.Identity()
			accumulateInstance(accumulators, ConfigInstance{ID: StableInstanceID(mod.ID, detector.ID, locator), ModuleID: mod.ID, DetectorID: detector.ID, CanonicalLocator: locator, Evidence: InstanceEvidence{Type: "desktop", Backend: detector.Desktop.Backend(), Platform: mod.Platform}, Version: NewVersionEvidence(version)})
		case "package":
			for _, evidence := range packages {
				instance, err := packageInstance(mod.ID, detector.ID, evidence)
				if err != nil {
					return nil, err
				}
				accumulateInstance(accumulators, instance)
			}
		case "path":
			installedVersion := ""
			if detector.ProfileMarker != "" {
				if len(packages) != 1 || !packages[0].DefaultProfile {
					continue
				}
				installedVersion = packages[0].RawVersion
				if !NewVersionEvidence(installedVersion).Numeric {
					continue
				}
			}
			written := ""
			if mod.SourceSchemaVersion == 3 {
				if err := config.ValidateEnginePath(detector.Glob, mod.Platform); err != nil {
					return nil, err
				}
				coordinate, suffix, _ := config.SplitEnginePath(detector.Glob)
				suffix = filepath.FromSlash(strings.ReplaceAll(suffix, `\`, "/"))
				if err := validateDiscoveryGlob("." + suffix); err != nil {
					return nil, fmt.Errorf("module %q detector %q: %w", mod.ID, detector.ID, err)
				}
				resolve := options.ResolveHostPath
				if resolve == nil {
					resolve = config.ResolveHostEnginePath
				}
				root, err := resolve(coordinate)
				if err != nil {
					return nil, err
				}
				detector.Glob = filepath.Join(config.QuoteGlobLiteral(filepath.Clean(root)), strings.TrimLeft(suffix, `/\`))
			} else {
				detector.Glob = config.ExpandEnvVars(detector.Glob)
				if err := validateDiscoveryGlob(detector.Glob); err != nil {
					return nil, fmt.Errorf("module %q detector %q: %w", mod.ID, detector.ID, err)
				}
				var err error
				if detector.Glob, written, err = followParent(detector.Glob); err != nil {
					return nil, fmt.Errorf("module %q detector %q: %w", mod.ID, detector.ID, err)
				}
			}
			instances, err := discoverPathInstances(mod.ID, detector, written, glob)
			if err != nil {
				return nil, err
			}
			for _, instance := range instances {
				if detector.ProfileMarker != "" {
					if !matchesProfileVersion(installedVersion, instance.Version.Raw) {
						continue
					}
					marker, err := os.Lstat(filepath.Join(instance.Root, detector.ProfileMarker))
					if os.IsNotExist(err) {
						continue
					}
					if err != nil {
						return nil, fmt.Errorf("read profile marker for detector %q: %w", detector.ID, err)
					}
					if !marker.Mode().IsRegular() {
						continue
					}
				}
				if mod.SourceSchemaVersion == 3 {
					instance.Evidence.Platform = mod.Platform
				}
				accumulateInstance(accumulators, instance)
			}
		default:
			return nil, fmt.Errorf("module %q detector %q has unsupported type %q", mod.ID, detector.ID, detector.Type)
		}
	}

	instances := make([]ConfigInstance, 0, len(accumulators))
	for _, accumulator := range accumulators {
		instance := accumulator.instance
		if len(accumulator.rawVersions) == 1 {
			for rawVersion := range accumulator.rawVersions {
				instance.Version = NewVersionEvidence(rawVersion)
			}
		} else if len(accumulator.rawVersions) > 1 {
			// Conflicting duplicate evidence is not a license to choose a newer
			// or lexicographically preferred version. Preserve the instance and
			// leave its version unknown.
			instance.Version = NewVersionEvidence("")
		}
		instance.ID = StableInstanceID(instance.ModuleID, instance.DetectorID, instance.CanonicalLocator)
		instances = append(instances, instance)
	}
	sort.Slice(instances, func(left, right int) bool {
		if instances[left].DetectorID != instances[right].DetectorID {
			return instances[left].DetectorID < instances[right].DetectorID
		}
		return instances[left].CanonicalLocator < instances[right].CanonicalLocator
	})
	return instances, nil
}

// matchesProfileVersion compares the number of components the app names in its
// profile. Normalizing first would erase the zero in 3.0 and match every 3.x.
func matchesProfileVersion(installed, profile string) bool {
	parts := strings.Split(strings.TrimSpace(installed), ".")
	count := strings.Count(profile, ".") + 1
	if len(parts) < count {
		return false
	}
	matched, err := CompareNumericVersions(strings.Join(parts[:count], "."), profile)
	return err == nil && matched == 0
}

// servesVersion reports whether a config set of the module has a generation for the
// version. A module without sets, or a selector that cannot be evaluated, decides
// nothing here, so the caller goes on and reports what it finds.
func (mod *Module) servesVersion(version VersionEvidence) bool {
	for index := range mod.Config.Sets {
		if _, err := SelectGeneration(&mod.Config.Sets[index], version); GenerationMatchCode(err) != GenerationUnknown {
			return true
		}
	}
	return len(mod.Config.Sets) == 0
}

func packageInstance(moduleID, detectorID string, evidence PackageEvidence) (ConfigInstance, error) {
	backend := strings.ToLower(strings.TrimSpace(evidence.Backend))
	ref := strings.TrimSpace(evidence.Ref)
	if backend == "" {
		return ConfigInstance{}, fmt.Errorf("module %q detector %q received package evidence without a backend", moduleID, detectorID)
	}
	if ref == "" {
		return ConfigInstance{}, fmt.Errorf("module %q detector %q received package evidence without a ref", moduleID, detectorID)
	}
	locator := "package:" + backend + ":" + canonicalPackageRef(backend, ref)
	return ConfigInstance{
		ModuleID:         moduleID,
		DetectorID:       detectorID,
		Version:          NewVersionEvidence(evidence.RawVersion),
		CanonicalLocator: locator,
		Evidence: InstanceEvidence{
			Type:     "package",
			AppID:    evidence.AppID,
			Backend:  backend,
			Platform: evidence.Platform,
			Ref:      ref,
			Driver:   evidence.Driver,
		},
	}, nil
}

func canonicalPackageRef(backend, ref string) string {
	switch backend {
	case "winget", "chocolatey":
		return strings.ToLower(ref)
	default:
		return ref
	}
}

// maxPathInstances is the number of folders that one path detector may match. An app
// has a few versions side by side. More is no list of versions, and each one costs a
// look at every file that the module names.
const maxPathInstances = 64

// followParent gives glob with its folder replaced by the real one, when that folder lies
// behind a link that a capture refuses. Some people move the folder above the folders of an
// app to another drive. A link at a matched folder or below it stays refused. written is the
// folder of glob when it was replaced. A link to a network share is not opened.
func followParent(glob string) (real, written string, err error) {
	dir := filepath.Dir(glob)
	if strings.ContainsAny(dir, `*?[`) || safepath.NetworkShare(dir) != "" {
		return glob, "", nil // no one folder, or a share that the person's own settings name
	}
	place, _, err := safepath.FollowLinks("", dir)
	if err != nil {
		return "", "", err
	}
	if safepath.NetworkShare(place) != "" {
		return "", "", fmt.Errorf("%s leads to a network share, which Endstate does not open", dir)
	}
	canonical, err := safepath.CanonicalizePlatformRootAlias(dir)
	if err != nil {
		return "", "", err
	}
	for current := canonical; current != filepath.Dir(current); current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err == nil && safepath.IsLinkOrReparse(info) && !safepath.IsHomeAncestorLink(current) {
			return filepath.Join(config.QuoteGlobLiteral(place), filepath.Base(glob)), dir, nil
		}
	}
	return glob, "", nil
}

// discoverPathInstances looks for the folders of detector. written is the folder that the
// module names, when a link leads from it to the one of the glob.
func discoverPathInstances(moduleID string, detector InstanceDetectorDef, written string, glob func(string) ([]string, error)) ([]ConfigInstance, error) {
	expandedGlob := detector.Glob

	var versionPattern *regexp.Regexp
	if detector.VersionPattern != "" {
		if err := validateVersionExtractionPattern(detector.VersionPattern); err != nil {
			return nil, fmt.Errorf("module %q detector %q: %w", moduleID, detector.ID, err)
		}
		versionPattern = regexp.MustCompile(detector.VersionPattern)
	}

	matches, err := glob(expandedGlob)
	if err != nil {
		return nil, fmt.Errorf("module %q detector %q glob %q: %w", moduleID, detector.ID, expandedGlob, err)
	}
	instances := make([]ConfigInstance, 0, len(matches))
	for _, match := range matches {
		root, err := filepath.Abs(filepath.Clean(match))
		if err != nil {
			return nil, fmt.Errorf("module %q detector %q canonicalize %q: %w", moduleID, detector.ID, match, err)
		}
		rawVersion := ""
		if versionPattern != nil {
			parts := versionPattern.FindStringSubmatch(filepath.Base(root))
			if parts == nil {
				continue
			}
			rawVersion = parts[versionPattern.SubexpIndex("version")]
		}
		named := root
		if written != "" {
			named = filepath.Join(written, filepath.Base(root))
		}
		locator := "path:" + canonicalPath(named)
		instances = append(instances, ConfigInstance{
			ModuleID:         moduleID,
			DetectorID:       detector.ID,
			Root:             root,
			Version:          NewVersionEvidence(rawVersion),
			Evidence:         InstanceEvidence{Type: "path", Path: root},
			CanonicalLocator: locator,
		})
		if len(instances) > maxPathInstances {
			return nil, fmt.Errorf("module %q detector %q: too many folders match, and Endstate reads %d at most", moduleID, detector.ID, maxPathInstances)
		}
	}
	return instances, nil
}

func validateDiscoveryGlob(pattern string) error {
	if strings.TrimSpace(pattern) == "" {
		return fmt.Errorf("path glob is empty")
	}
	if strings.Contains(pattern, "**") {
		return fmt.Errorf("recursive glob ** is not supported")
	}
	if strings.ContainsAny(pattern, "{}") {
		return fmt.Errorf("brace glob expansion is not supported")
	}
	if _, err := filepath.Match(pattern, pattern); err != nil {
		return fmt.Errorf("malformed path glob %q: %w", pattern, err)
	}
	return nil
}

func canonicalPath(path string) string {
	canonical := filepath.ToSlash(filepath.Clean(path))
	if runtime.GOOS == "windows" {
		canonical = strings.ToLower(canonical)
	}
	return canonical
}

func accumulateInstance(accumulators map[string]*instanceAccumulator, candidate ConfigInstance) {
	key := candidate.DetectorID + "\x00" + candidate.CanonicalLocator
	accumulator, exists := accumulators[key]
	if !exists {
		accumulator = &instanceAccumulator{
			instance:    candidate,
			rawVersions: make(map[string]struct{}),
		}
		accumulators[key] = accumulator
	} else {
		accumulator.instance.Evidence = mergeInstanceEvidence(accumulator.instance.Evidence, candidate.Evidence)
		accumulator.instance.Root = deterministicNonEmpty(accumulator.instance.Root, candidate.Root)
	}
	if candidate.Version.Raw != "" {
		accumulator.rawVersions[candidate.Version.Raw] = struct{}{}
	}
}

func mergeInstanceEvidence(left, right InstanceEvidence) InstanceEvidence {
	return InstanceEvidence{
		Type:     deterministicNonEmpty(left.Type, right.Type),
		AppID:    deterministicNonEmpty(left.AppID, right.AppID),
		Backend:  deterministicNonEmpty(left.Backend, right.Backend),
		Platform: deterministicNonEmpty(left.Platform, right.Platform),
		Ref:      deterministicNonEmpty(left.Ref, right.Ref),
		Driver:   deterministicNonEmpty(left.Driver, right.Driver),
		Path:     deterministicNonEmpty(left.Path, right.Path),
	}
}

func deterministicNonEmpty(left, right string) string {
	if left == "" {
		return right
	}
	if right == "" || left <= right {
		return left
	}
	return right
}

// IsGenerationCaptureEligible reports whether a module has schema-v2
// generation capture declarations. It intentionally does not depend on an app
// match so path-only discovery can run with no package evidence.
func IsGenerationCaptureEligible(mod *Module) bool {
	if mod == nil || mod.EffectiveSchemaVersion() != 2 || mod.Config == nil || len(mod.Config.InstanceDetectors) == 0 {
		return false
	}
	for _, set := range mod.Config.Sets {
		for _, generation := range set.Generations {
			if generation.Capture != nil {
				return true
			}
		}
	}
	return false
}

// ReadsDesktop reports whether the module takes its instances from the running
// desktop session, so no application or file on the machine reveals it.
func (m *Module) ReadsDesktop() bool {
	return m.Config != nil && slices.ContainsFunc(m.Config.InstanceDetectors, func(detector InstanceDetectorDef) bool { return detector.Type == "desktop" })
}

// FoundByPackageOnly reports whether nothing but its installed package shows that the app
// of the module is there.
func (m *Module) FoundByPackageOnly() bool {
	return m != nil && m.Config != nil && len(m.Config.InstanceDetectors) > 0 &&
		!slices.ContainsFunc(m.Config.InstanceDetectors, func(detector InstanceDetectorDef) bool { return detector.Type != "package" })
}

// ExpandInstancePath expands the allowlisted instance placeholders and
// enforces the containment contract for the requested path role.
func ExpandInstancePath(template string, instance ConfigInstance, role InstancePathRole) (string, error) {
	if strings.TrimSpace(template) == "" {
		return "", fmt.Errorf("instance path is empty")
	}

	switch role {
	case PortableRelativePath:
		expanded, err := expandInstancePlaceholders(template, instance)
		if err != nil {
			return "", err
		}
		if containsPortableHostExpansion(expanded) {
			return "", fmt.Errorf("portable path %q contains a host expansion", template)
		}
		if isPortableAbsoluteOrVolume(expanded) {
			return "", fmt.Errorf("portable path %q is absolute or volume-qualified", template)
		}
		if hasTraversal(expanded) {
			return "", fmt.Errorf("portable path %q contains parent traversal", template)
		}
		return filepath.Clean(expanded), nil
	case HostPath:
		if config.IsEngineCoordinatePath(template) {
			return config.ResolveHostEnginePath(template)
		}
		expanded, err := expandHostInstancePathTemplate(template, instance)
		if err != nil {
			return "", err
		}
		if hasTraversal(template) {
			return "", fmt.Errorf("host path %q contains parent traversal", template)
		}
		if hasTraversal(expanded) {
			return "", fmt.Errorf("expanded host path %q contains parent traversal", expanded)
		}
		expanded = filepath.Clean(expanded)
		if strings.Contains(template, "${instance.root}") {
			if err := requireContainedPath(instance.Root, expanded); err != nil {
				return "", err
			}
		}
		return expanded, nil
	default:
		return "", fmt.Errorf("unsupported instance path role %q", role)
	}
}

// expandHostInstancePathTemplate expands environment variables only in the
// module-authored portions of a host path. Instance values are inserted as
// opaque evidence so placeholder- or environment-shaped text inside them is
// never interpreted a second time.
func expandHostInstancePathTemplate(template string, instance ConfigInstance) (string, error) {
	if err := validateTemplatePlaceholders(template); err != nil {
		return "", err
	}
	values := []struct {
		token string
		value string
	}{
		{token: "${instance.root}", value: instance.Root},
		{token: "${instance.version}", value: instance.Version.Raw},
		{token: "${instance.id}", value: instance.ID},
	}

	var expanded strings.Builder
	remaining := template
	for remaining != "" {
		nextIndex := len(remaining)
		nextValue := -1
		for index, replacement := range values {
			candidate := strings.Index(remaining, replacement.token)
			if candidate >= 0 && candidate < nextIndex {
				nextIndex = candidate
				nextValue = index
			}
		}
		if nextValue < 0 {
			expanded.WriteString(config.ExpandEnvVars(remaining))
			break
		}

		expanded.WriteString(config.ExpandEnvVars(remaining[:nextIndex]))
		replacement := values[nextValue]
		if replacement.value == "" {
			return "", fmt.Errorf("placeholder %s has no value", replacement.token)
		}
		expanded.WriteString(replacement.value)
		remaining = remaining[nextIndex+len(replacement.token):]
	}
	return expanded.String(), nil
}

func containsPortableHostExpansion(path string) bool {
	trimmed := strings.TrimSpace(path)
	return strings.HasPrefix(trimmed, "~") || strings.Contains(trimmed, "%") || strings.Contains(trimmed, "$")
}

func isPortableAbsoluteOrVolume(path string) bool {
	trimmed := strings.TrimSpace(path)
	normalized := strings.ReplaceAll(trimmed, `\`, "/")
	if strings.HasPrefix(normalized, "/") || filepath.IsAbs(trimmed) || filepath.VolumeName(trimmed) != "" {
		return true
	}
	return len(normalized) >= 2 && ((normalized[0] >= 'A' && normalized[0] <= 'Z') || (normalized[0] >= 'a' && normalized[0] <= 'z')) && normalized[1] == ':'
}

func requireContainedPath(root, candidate string) error {
	rootAbs, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return fmt.Errorf("canonicalize instance root %q: %w", root, err)
	}
	candidateAbs, err := filepath.Abs(filepath.Clean(candidate))
	if err != nil {
		return fmt.Errorf("canonicalize expanded instance path %q: %w", candidate, err)
	}
	relative, err := filepath.Rel(rootAbs, candidateAbs)
	if err != nil {
		return fmt.Errorf("expanded instance path %q is not within root %q: %w", candidate, root, err)
	}
	if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
		return fmt.Errorf("expanded instance path %q escapes root %q", candidate, root)
	}
	return nil
}
