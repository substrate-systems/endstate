package dnf5

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/Artexis10/endstate/go-engine/internal/driver/native"
)

const (
	transactionFile = "transaction.json"
	maxPlanBytes    = 4 << 20
)

type storedPlan struct {
	Version string      `json:"version"`
	RPMs    []storedRPM `json:"rpms"`
}

type storedRPM struct {
	NEVRA      string `json:"nevra"`
	Action     string `json:"action"`
	Reason     string `json:"reason"`
	Repository string `json:"repo_id"`
	Path       string `json:"package_path"`
}

type plan struct {
	Version  string
	Remove   bool
	Requests []string
	Packages []Package
	Payloads map[string]string
}

func (p plan) digest() string {
	data, _ := json.Marshal(p)
	return digestBytes(data)
}

func validateRequests(names []string, remove bool) ([]string, error) {
	if len(names) == 0 {
		return nil, errors.New("DNF5 transaction requires at least one package")
	}
	for _, spec := range names {
		valid := packageName(spec)
		if remove {
			_, valid = nevraName(spec)
		}
		// DNF5 treats .rpm operands as local files, even without a directory.
		if !valid || strings.HasSuffix(spec, ".rpm") {
			return nil, errors.New("DNF5 requires literal catalogue names for install and full NEVRAs for removal")
		}
	}
	requests := slices.Clone(names)
	slices.Sort(requests)
	return slices.Compact(requests), nil
}

func packageName(name string) bool {
	return !strings.HasPrefix(name, "-") && rpmField(name, ".+_-")
}

// An RPM NEVRA has the form name-[epoch:]version-release.arch. Only the name can contain hyphens.
func nevraName(nevra string) (string, bool) {
	archSeparator := strings.LastIndexByte(nevra, '.')
	if archSeparator < 0 || !rpmField(nevra[archSeparator+1:], "_") {
		return "", false
	}
	nvr := nevra[:archSeparator]
	releaseSeparator := strings.LastIndexByte(nvr, '-')
	if releaseSeparator < 0 || !rpmField(nvr[releaseSeparator+1:], ".+_~^") {
		return "", false
	}
	nv := nvr[:releaseSeparator]
	versionSeparator := strings.LastIndexByte(nv, '-')
	if versionSeparator < 0 {
		return "", false
	}
	name, version := nv[:versionSeparator], nv[versionSeparator+1:]
	if epoch, rest, ok := strings.Cut(version, ":"); ok {
		if epoch == "" || strings.ContainsFunc(epoch, func(r rune) bool { return r < '0' || r > '9' }) {
			return "", false
		}
		version = rest
	}
	return name, packageName(name) && rpmField(version, ".+_~^")
}

// RPM and repository identifiers use a closed ASCII grammar.
func rpmField(value, punctuation string) bool {
	return value != "" && !strings.ContainsFunc(value, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			strings.ContainsRune(punctuation, r))
	})
}

func readPlan(ctx context.Context, dir string, requests []string, remove bool) (plan, string, error) {
	if err := ctx.Err(); err != nil {
		return plan{}, "", err
	}
	parent, err := os.Lstat(filepath.Dir(dir))
	if err != nil || !parent.IsDir() || parent.Mode().Perm() != 0o700 || !native.OwnedByCurrentUser(parent) {
		return plan{}, "", errors.New("DNF5 transaction directory lost private ownership")
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || !native.OwnedByCurrentUser(info) || info.Mode().Perm()&0o022 != 0 {
		return plan{}, "", errors.New("DNF5 stored transaction directory is unavailable or unsafe")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return plan{}, "", err
	}
	defer root.Close()
	file, err := openStoredFile(root, transactionFile)
	if err != nil {
		return plan{}, "", err
	}
	data, err := io.ReadAll(io.LimitReader(file, maxPlanBytes+1))
	_ = file.Close()
	if err != nil {
		return plan{}, "", err
	}
	if len(data) > maxPlanBytes {
		return plan{}, "", errors.New("DNF5 transaction JSON exceeds the supported size")
	}
	var stored storedPlan
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&stored); err != nil {
		return plan{}, "", fmt.Errorf("decode DNF5 transaction JSON: %w", err)
	}
	if !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) {
		return plan{}, "", errors.New("unexpected content after DNF5 transaction JSON")
	}
	if stored.Version != "1.0" {
		return plan{}, "", errors.New("unsupported DNF5 stored transaction version")
	}
	p, paths, err := buildPlan(stored, requests, remove)
	if err != nil {
		return plan{}, "", err
	}
	if err := hashPayloads(ctx, root, paths, p.Payloads); err != nil {
		return plan{}, "", err
	}
	return p, digestBytes(data), nil
}

func buildPlan(stored storedPlan, requests []string, remove bool) (plan, map[string]string, error) {
	remaining := make(map[string]bool, len(requests))
	for _, request := range requests {
		remaining[request] = true
	}
	requested := make(map[string]bool, len(requests))
	for _, request := range requests {
		requested[request] = true
	}
	p := plan{Version: stored.Version, Remove: remove, Requests: requests, Payloads: make(map[string]string)}
	paths := make(map[string]string)
	seen := make(map[string]bool, len(stored.RPMs))
	if updated := onlyUpdates(stored.RPMs); !remove && updated != nil {
		return plan{}, nil, &native.UpdateFirst{Packages: updated}
	}
	for _, entry := range stored.RPMs {
		name, valid := nevraName(entry.NEVRA)
		if !valid || seen[entry.NEVRA] || entry.Reason == "" || strings.ContainsFunc(entry.Reason, unicode.IsControl) {
			return plan{}, nil, errors.New("invalid or duplicate RPM in DNF5 stored transaction")
		}
		seen[entry.NEVRA] = true
		repo := entry.Repository
		if remove {
			if entry.Action != "Remove" || !remaining[entry.NEVRA] || repo != "@System" || entry.Path != "" {
				return plan{}, nil, errors.New("DNF5 removal contains an effect outside the requested installed NEVRAs")
			}
			delete(remaining, entry.NEVRA)
		} else {
			if entry.Action != "Install" {
				return plan{}, nil, errors.New("DNF5 installation contains an effect other than a new install")
			}
			if requested[name] && !remaining[name] {
				return plan{}, nil, errors.New("DNF5 installation selected more than one RPM for a requested name")
			}
			if !requested[name] && entry.Reason != "Dependency" && entry.Reason != "Weak Dependency" {
				return plan{}, nil, errors.New("DNF5 installation contains an unrequested RPM without a dependency reason")
			}
			delete(remaining, name)
			var ok bool
			repo, ok = storedRepository(entry.Repository)
			file := strings.TrimPrefix(entry.Path, "./")
			filename := path.Base(file)
			if !ok || path.Dir(file) != "packages" || !rpmField(filename, ".+_-~^:") || !strings.HasSuffix(filename, ".rpm") {
				return plan{}, nil, errors.New("DNF5 installation requires a staged RPM from a configured repository")
			}
			if _, duplicate := paths[file]; duplicate {
				return plan{}, nil, errors.New("DNF5 transaction repeats a staged RPM file")
			}
			paths[file] = entry.NEVRA
		}
		p.Packages = append(p.Packages, Package{NEVRA: entry.NEVRA, Action: entry.Action, Reason: entry.Reason, Repository: repo})
	}
	if len(remaining) != 0 {
		if !remove {
			return plan{}, nil, fmt.Errorf("DNF5 would not install %s. A package that is installed already must not be in the request", strings.Join(slices.Sorted(maps.Keys(remaining)), ", "))
		}
		return plan{}, nil, errors.New("DNF5 stored transaction omitted a requested package")
	}
	slices.SortFunc(p.Packages, func(a, b Package) int { return strings.Compare(a.NEVRA, b.NEVRA) })
	return p, paths, nil
}

// onlyUpdates are the installed packages that a newer version replaces. It is empty when an
// update of the system does not help, because something would also go away or be downgraded.
func onlyUpdates(rpms []storedRPM) (updated []string) {
	var replaced []string
	for _, entry := range rpms {
		name, valid := nevraName(entry.NEVRA)
		switch {
		case !valid:
			return nil
		case entry.Action == "Upgrade":
			updated = append(updated, name)
		case entry.Action == "Replaced":
			replaced = append(replaced, name)
		case entry.Action != "Install":
			return nil
		}
	}
	// A package can also replace one with another name. Then that one goes away.
	if slices.ContainsFunc(replaced, func(name string) bool { return !slices.Contains(updated, name) }) {
		return nil
	}
	slices.Sort(updated)
	return slices.Compact(updated)
}

func storedRepository(id string) (string, bool) {
	repo, ok := strings.CutPrefix(id, "@stored_transaction(")
	if !ok {
		return "", false
	}
	repo, ok = strings.CutSuffix(repo, ")")
	return repo, ok && rpmField(repo, "-_.:")
}

func openStoredFile(root *os.Root, path string) (*os.File, error) {
	info, err := root.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || !native.OwnedByCurrentUser(info) || info.Mode().Perm()&0o022 != 0 {
		return nil, errors.New("DNF5 transaction contains an unsafe stored file")
	}
	return root.Open(path)
}

func hashPayloads(ctx context.Context, root *os.Root, paths, payloads map[string]string) error {
	err := fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		switch name {
		case ".":
			return nil
		case "packages":
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if !info.IsDir() || !native.OwnedByCurrentUser(info) || info.Mode().Perm()&0o022 != 0 {
				return errors.New("DNF5 staged package directory is unsafe")
			}
			return nil
		case transactionFile:
			return nil
		}
		id, expected := paths[name]
		if !expected {
			return errors.New("DNF5 transaction contains an unexpected stored file")
		}
		file, err := openStoredFile(root, name)
		if err != nil {
			return err
		}
		defer file.Close()
		hash := sha256.New()
		if _, err := io.Copy(hash, contextReader{ctx: ctx, Reader: file}); err != nil {
			return err
		}
		payloads[id] = hex.EncodeToString(hash.Sum(nil))
		return nil
	})
	if err != nil {
		return err
	}
	if len(payloads) != len(paths) {
		return errors.New("DNF5 transaction is missing a staged RPM")
	}
	return nil
}

type contextReader struct {
	ctx context.Context
	io.Reader
}

func (r contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(buffer)
}

func digestBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
