// Package packagekit queries the Linux package manager through PackageKit.
package packagekit

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

var (
	ErrUnavailable = errors.New("PackageKit is unavailable")
	ErrUnsupported = errors.New("PackageKit operation is unsupported")
	ErrPartial     = errors.New("PackageKit returned incomplete evidence")
)

type Capabilities struct {
	Backend string
	Version string
	Resolve bool
	// The simulation fields report the advertised roles. Each preview also checks the backend's response.
	SimulateInstall bool
	SimulateRemove  bool
}

type Request struct {
	Name string
	// Architecture uses the backend's spelling in a PackageKit package ID.
	Architecture string
}

// Package identifies a package in the backend's local or repository data.
type Package struct {
	ID           string
	Name         string
	Version      string
	Architecture string
	Repository   string
}

type Status string

const (
	Installed Status = "installed"
	Available Status = "available"
	Missing   Status = "missing"
	Ambiguous Status = "ambiguous"
	Unknown   Status = "unknown"
)

type Resolution struct {
	Request    Request
	Status     Status
	Candidates []Package
}

var refreshCacheTransaction = transact

// Refresh asks PackageKit to refresh its repository lists without prompting.
func Refresh(ctx context.Context) error {
	_, err := refreshCacheTransaction(ctx, refreshCacheMethod, false)
	return err
}

// Resolve reports exact matches in request order. Installed matches establish presence.
// An available match can be selected only if it has a single repository package ID.
func Resolve(ctx context.Context, requests []Request) ([]Resolution, error) {
	results := make([]Resolution, len(requests))
	for i, request := range requests {
		results[i] = Resolution{Request: request, Status: Unknown}
	}
	var names []string
	seen := make(map[string]bool, len(requests))
	for i, request := range requests {
		if !validRequest(request) {
			return results, fmt.Errorf("invalid PackageKit name or architecture in request %d", i+1)
		}
		if !seen[request.Name] {
			names = append(names, request.Name)
			seen[request.Name] = true
		}
	}
	if len(names) == 0 {
		return results, nil
	}

	report, err := transact(ctx, "Resolve", filterNone, names)
	answers, err := resolveResults(results, report.packages, err)
	if err != nil {
		return answers, err
	}
	// Leave version ordering to the manager. A newest-only query on the
	// first pass could hide a locally installed, older package.
	var ambiguous []string
	for _, answer := range answers {
		if answer.Status == Ambiguous {
			ambiguous = append(ambiguous, answer.Request.Name)
		}
	}
	if len(ambiguous) == 0 {
		return answers, nil
	}
	newest, err := transact(ctx, "Resolve", filterNewest, ambiguous)
	if err != nil {
		return answers, nil
	}
	candidates := make([]Resolution, len(answers))
	copy(candidates, answers)
	latest, e := resolveResults(candidates, newest.packages, nil)
	if e == nil {
		for i, r := range latest {
			if answers[i].Status == Ambiguous && r.Status == Available && slices.Contains(answers[i].Candidates, r.Candidates[0]) {
				answers[i] = r
			}
		}
	}
	return answers, nil
}

func validRequest(request Request) bool {
	for _, field := range []string{request.Name, request.Architecture} {
		if field == "" || strings.HasPrefix(field, "@") || strings.ContainsRune(field, ';') ||
			strings.ContainsFunc(field, unicode.IsSpace) || strings.ContainsFunc(field, unicode.IsControl) {
			return false
		}
	}
	return true
}

func resolveResults(results []Resolution, packages []reportedPackage, err error) ([]Resolution, error) {
	type candidates struct {
		installed []Package
		available []Package
	}
	index := make(map[Request]*candidates, len(results))
	for _, result := range results {
		index[result.Request] = &candidates{}
	}
	for _, item := range packages {
		key := Request{Name: item.pkg.Name, Architecture: item.pkg.Architecture}
		matches := index[key]
		if matches == nil {
			continue
		}
		switch item.info {
		case infoInstalled:
			matches.installed = append(matches.installed, item.pkg)
		case infoAvailable:
			matches.available = append(matches.available, item.pkg)
		default:
			if err == nil {
				err = fmt.Errorf("%w: unexpected resolve package state %d", ErrPartial, item.info)
			}
		}
	}
	for _, value := range index {
		value.installed = sortPackages(value.installed)
		value.available = sortPackages(value.available)
	}
	for i := range results {
		result := &results[i]
		matches := index[result.Request]
		switch {
		case err != nil:
			result.Candidates = sortPackages(slices.Concat(matches.installed, matches.available))
		case len(matches.installed) > 0:
			result.Status, result.Candidates = Installed, matches.installed
		case len(matches.available) == 1:
			result.Status, result.Candidates = Available, matches.available
		case len(matches.available) > 1:
			result.Status, result.Candidates = Ambiguous, matches.available
		default:
			result.Status = Missing
		}
	}
	return results, err
}

func sortPackages(packages []Package) []Package {
	slices.SortFunc(packages, comparePackages)
	return slices.Compact(packages)
}

func comparePackages(left, right Package) int {
	return strings.Compare(left.ID, right.ID)
}

func parseID(id string) (Package, error) {
	fields := strings.Split(id, ";")
	if len(fields) != 4 || fields[0] == "" || fields[1] == "" || fields[2] == "" || fields[3] == "" {
		return Package{}, fmt.Errorf("%w: malformed package ID", ErrPartial)
	}
	return Package{ID: id, Name: fields[0], Version: fields[1], Architecture: fields[2], Repository: fields[3]}, nil
}

type Action string

const (
	Install   Action = "install"
	Update    Action = "update"
	Remove    Action = "remove"
	Obsolete  Action = "obsolete"
	Reinstall Action = "reinstall"
	Downgrade Action = "downgrade"
	Untrusted Action = "untrusted"
)

type Effect struct {
	Action  Action
	Package Package
}

type Restart struct {
	Kind    string
	Package Package
}

// Preview describes a simulation. PackageKit resolves each transaction independently,
// so the effects of a later live operation can differ from this preview.
type Preview struct {
	Effects  []Effect
	Restarts []Restart
}

// SimulateInstall previews the effects of installing exact available packages in one transaction.
// A non-nil error means the returned effects cannot be treated as a complete preview.
func SimulateInstall(ctx context.Context, packages []Package) (Preview, error) {
	ids, err := packageIDs(packages, Available)
	if err != nil || len(ids) == 0 {
		return Preview{}, err
	}
	// PackageKit exposes simulation through InstallPackages. The flags never come from the caller.
	report, err := transact(ctx, "InstallPackages", onlyTrusted|simulate, ids)
	return previewEffects(report, ids, Install, err)
}

// SimulateRemove previews removal of exact installed packages. A non-nil error
// means the returned effects cannot be treated as a complete preview.
func SimulateRemove(ctx context.Context, packages []Package) (Preview, error) {
	ids, err := packageIDs(packages, Installed)
	if err != nil || len(ids) == 0 {
		return Preview{}, err
	}
	// RemovePackages takes allow_deps and autoremove after the package IDs.
	report, err := transact(ctx, "RemovePackages", simulate, ids, false, false)
	return previewEffects(report, ids, Remove, err)
}

func packageIDs(packages []Package, status Status) ([]string, error) {
	seen := make(map[string]bool, len(packages))
	var ids []string
	for i, pkg := range packages {
		parsed, err := parseID(pkg.ID)
		installed := strings.HasPrefix(pkg.Repository, "installed")
		if err != nil || parsed != pkg || pkg.Repository == "local" || pkg.Repository == "meta" ||
			installed != (status == Installed) {
			return nil, fmt.Errorf("invalid %s PackageKit package in request %d", status, i+1)
		}
		if !seen[pkg.ID] {
			ids = append(ids, pkg.ID)
			seen[pkg.ID] = true
		}
	}
	return ids, nil
}

func previewEffects(report transactionReport, ids []string, expected Action, err error) (Preview, error) {
	preview := Preview{Restarts: report.restarts}
	matched := make(map[string]bool, len(ids))
	for _, item := range report.packages {
		action := effectAction(item.info)
		if action == "" {
			if err == nil {
				err = fmt.Errorf("%w: unrecognized simulation package state %d", ErrPartial, item.info)
			}
			continue
		}
		preview.Effects = append(preview.Effects, Effect{Action: action, Package: item.pkg})
		if action == expected || (expected == Install && (action == Update || action == Reinstall || action == Downgrade)) {
			id := item.pkg.ID
			// APT adds the pending install mode to the origin only during simulation.
			mode, repo, ok := strings.Cut(item.pkg.Repository, ":")
			if action == Install && ok && (mode == "+manual" || mode == "+auto") {
				id = strings.TrimSuffix(id, item.pkg.Repository) + repo
			}
			matched[id] = true
		}
		if action == Untrusted && err == nil {
			err = fmt.Errorf("%w: simulation reported an untrusted package", ErrPartial)
		}
	}
	slices.SortFunc(preview.Effects, func(left, right Effect) int {
		if cmp := comparePackages(left.Package, right.Package); cmp != 0 {
			return cmp
		}
		return strings.Compare(string(left.Action), string(right.Action))
	})
	preview.Effects = slices.Compact(preview.Effects)
	if err == nil {
		for _, id := range ids {
			if !matched[id] {
				err = fmt.Errorf("%w: simulation omitted a requested package effect", ErrPartial)
				break
			}
		}
	}
	return preview, err
}
