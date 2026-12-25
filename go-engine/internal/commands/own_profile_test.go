// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver/packagekit"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/realizer/nix"
)

// profileRealizer keeps a Nix profile with its generations, and the programs of it as files.
type profileRealizer struct {
	*fakeRealizer
	store       string // has a folder for each package
	generations []map[string]realizer.Element
	active      int
	removed     []string
}

func (p *profileRealizer) Capabilities() provision.Capabilities {
	return provision.Capabilities{AtomicSet: true, NativeRollback: true}
}

func (p *profileRealizer) Current() (realizer.Set, error) {
	return realizer.Set{Generation: p.active, Elements: maps.Clone(p.generations[p.active])}, nil
}

func (p *profileRealizer) Plan(wanted []realizer.Installable) (diff realizer.Diff, _ error) {
	set, _ := p.Current()
	for _, one := range wanted {
		if presentInSet(set, one.Ref) {
			diff.Present = append(diff.Present, one)
		} else {
			diff.ToAdd = append(diff.ToAdd, one)
		}
	}
	return diff, nil
}

func (p *profileRealizer) activate(generation int) {
	p.active = generation
	program := filepath.Join(nix.DefaultProfile(), "bin", "g++")
	_ = os.Remove(program)
	for name := range p.generations[generation] {
		if strings.HasPrefix(name, "gcc") {
			_ = os.MkdirAll(filepath.Dir(program), 0o755)
			_ = os.WriteFile(program, nil, 0o755)
		}
	}
}

func (p *profileRealizer) change(edit func(map[string]realizer.Element)) realizer.Result {
	from, next := p.active, maps.Clone(p.generations[p.active])
	edit(next)
	p.generations = append(p.generations, next)
	p.activate(len(p.generations) - 1)
	after, _ := p.Current()
	return realizer.Result{Advanced: true, FromGeneration: from, ToGeneration: p.active, After: after}
}

func (p *profileRealizer) Realize(wanted []realizer.Installable) (realizer.Result, error) {
	return p.change(func(set map[string]realizer.Element) {
		for _, one := range wanted {
			name := leafAttr(one.Ref)
			folder := filepath.Join(p.store, "example-"+name)
			if strings.HasPrefix(name, "gcc") {
				has := folder
				if name == "gcc-set" { // Nix also puts the packages into a profile that this file names
					has = filepath.Join(p.store, "example-inner")
					_ = os.MkdirAll(filepath.Join(folder, "nix-support"), 0o755)
					_ = os.WriteFile(filepath.Join(folder, "nix-support", "propagated-user-env-packages"), []byte(has+" "+folder+"\n"), 0o644)
				}
				_ = os.MkdirAll(filepath.Join(has, "bin"), 0o755)
				_ = os.WriteFile(filepath.Join(has, "bin", "g++"), nil, 0o755)
			}
			set[name] = realizer.Element{Name: name, AttrPath: name, StorePaths: []string{folder}}
		}
	}), nil
}

func (p *profileRealizer) Remove(names []string) (realizer.Result, error) {
	p.removed = append(p.removed, names...)
	return p.change(func(set map[string]realizer.Element) {
		for _, name := range names {
			delete(set, name)
		}
	}), nil
}

func (p *profileRealizer) Rollback(to int) error {
	if to < 0 || to >= len(p.generations) {
		return errors.New("no such generation")
	}
	p.activate(to)
	return nil
}

// newProfileComputer is a computer with DNF, the real catalogue and an empty profile of Endstate.
func newProfileComputer(t *testing.T) (*profileRealizer, *fakeHostPackages) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the packages of a Linux distribution")
	}
	source, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	newComputer(t, "linux")
	root := t.TempDir()
	for _, folder := range []string{"catalog", "modules"} {
		if err := os.Symlink(filepath.Join(source, folder), filepath.Join(root, folder)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("ENDSTATE_ROOT", root)
	t.Setenv("ENDSTATE_NIX_PROFILE", "")
	t.Setenv("XDG_STATE_HOME", "")
	profile := &profileRealizer{fakeRealizer: &fakeRealizer{}, store: t.TempDir(), generations: []map[string]realizer.Element{{}}}
	newRealizerFn = func() (realizer.Realizer, error) { return profile, nil }
	host := &fakeHostPackages{manager: distro.DNF, installed: map[string]bool{}}
	newHostPackagesFn = func() hostPackages { return *host }
	packagekitResolveFn = func(_ context.Context, asked []packagekit.Request) (out []packagekit.Resolution, _ error) {
		for _, r := range asked {
			status := packagekit.Available
			if host.installed[r.Name] {
				status = packagekit.Installed
			}
			out = append(out, packagekit.Resolution{Request: r, Status: status})
		}
		return out, nil
	}
	return profile, host
}

// What Endstate put into its own profile stays wanted, whatever else provides the program now.
// The compiler came from Nix, and later the distribution, or the person's own profile, has one.
func TestTheOwnProfileStaysWanted(t *testing.T) {
	type run struct {
		profile  *profileRealizer
		manifest string
		choices  string
	}
	installed := func(t *testing.T, r run) []string {
		t.Helper()
		set, _ := r.profile.Current()
		return slices.Sorted(maps.Keys(set.Elements))
	}
	kept := func(t *testing.T, r run) {
		t.Helper()
		if got := installed(t, r); !slices.Contains(got, "gcc") || !slices.Contains(got, "fd") {
			t.Errorf("the profile has %q", got)
		}
	}
	apply := func(t *testing.T, r run, flags ApplyFlags) *ApplyResult {
		t.Helper()
		flags.Manifest, flags.Choices = r.manifest, r.choices
		raw, err := RunApply(flags)
		if err != nil {
			t.Fatalf("apply: %+v", err)
		}
		return raw.(*ApplyResult)
	}
	verified := func(t *testing.T, raw interface{}) {
		t.Helper()
		seen := 0
		for _, item := range raw.(*VerifyResult).Results {
			if item.ID == "gcc" || item.ID == "fd" {
				seen++
				if item.Status != "pass" {
					t.Errorf("%+v", item)
				}
			}
		}
		if seen != 2 {
			t.Errorf("%d of the two programs are verified: %+v", seen, raw)
		}
	}
	paths := map[string]func(*testing.T, run){
		"plan": func(t *testing.T, r run) {
			plan := runTargetPlan(t, PlanFlags{Manifest: r.manifest, Choices: r.choices})
			if row := plan.row("gcc"); row.CurrentStatus != "present" || row.Driver != "nix" || row.Ref != "gcc" {
				t.Errorf("%+v", row)
			}
		},
		"verify": func(t *testing.T, r run) {
			raw, err := RunVerify(VerifyFlags{Manifest: r.manifest, Choices: r.choices})
			if err != nil {
				t.Fatal(err)
			}
			verified(t, raw)
		},
		"apply": func(t *testing.T, r run) {
			before := r.profile.active
			apply(t, r, ApplyFlags{})
			if r.profile.active != before {
				t.Error("an apply with nothing to do changed the profile")
			}
		},
		"apply --prune --dry-run": func(t *testing.T, r run) {
			if pruned := apply(t, r, ApplyFlags{Prune: true, DryRun: true}).Pruned; !slices.Equal(pruned, []string{"ripgrep"}) {
				t.Errorf("would remove %q", pruned)
			}
		},
		"apply --prune --confirm": func(t *testing.T, r run) {
			if pruned := apply(t, r, ApplyFlags{Prune: true, Confirm: true}).Pruned; !slices.Equal(pruned, []string{"ripgrep"}) || !slices.Equal(r.profile.removed, pruned) {
				t.Errorf("removed %q, %q", pruned, r.profile.removed)
			}
		},
		"rebuild": func(t *testing.T, r run) {
			raw, err := RunRebuild(RebuildFlags{From: r.manifest, Choices: r.choices, Confirm: true})
			if err != nil {
				t.Fatal(err)
			}
			verified(t, raw.(*RebuildResult).Verify)
		},
		"revert": func(t *testing.T, r run) {
			if _, err := RunRevert(RevertFlags{}); err != nil {
				t.Fatal(err)
			}
		},
		// An undo returns to what was there before the run, and no answer changes that.
		"rollback of the run": func(t *testing.T, r run) {
			if _, err := RunRollback(RollbackFlags{To: "1", Confirm: true}); err != nil {
				t.Fatal(err)
			}
			if got := installed(t, r); !slices.Equal(got, []string{"fd", "jq", "ripgrep"}) {
				t.Errorf("after the rollback: %q", got)
			}
			apply(t, r, ApplyFlags{DryRun: true})
			if err := r.profile.Rollback(2); err != nil {
				t.Fatal(err)
			}
		},
		"rollback of a later run": func(t *testing.T, r run) {
			apply(t, r, ApplyFlags{Prune: true, Confirm: true})
			if _, err := RunRollback(RollbackFlags{To: "2", Confirm: true}); err != nil {
				t.Fatal(err)
			}
			if got := installed(t, r); !slices.Equal(got, []string{"fd", "gcc", "jq", "ripgrep"}) {
				t.Errorf("after the rollback: %q", got)
			}
		},
	}
	answers := map[string]func(t *testing.T, host *fakeHostPackages){
		"the distribution offers a compiler": func(*testing.T, *fakeHostPackages) {},
		"the distribution has a compiler": func(_ *testing.T, host *fakeHostPackages) {
			for _, name := range []string{"gcc", "gcc-c++", "make"} {
				host.installed[name] = true
			}
		},
		"the person has a compiler from Nix": func(t *testing.T, _ *fakeHostPackages) {
			home, _ := os.UserHomeDir()
			writeRepoFile(t, home, ".nix-profile/bin/g++", "")
		},
	}
	for answer, change := range answers {
		for path, check := range paths {
			t.Run(answer+"/"+path, func(t *testing.T) {
				profile, host := newProfileComputer(t)
				known := hostReleaseFn
				hostReleaseFn = func() (distro.Release, error) { return distro.Release{}, distro.ErrUnavailable }
				apply(t, run{profile: profile, manifest: writeTempManifest(t, `{"version":1,"name":"first","apps":[
					{"id":"fd","refs":{"linux":"fd"}},{"id":"jq","refs":{"linux":"jq"}},{"id":"ripgrep","refs":{"linux":"ripgrep"}}]}`)}, ApplyFlags{})
				r := run{profile: profile,
					manifest: writeTempManifest(t, `{"version":1,"name":"fixture","apps":[{"id":"jq","refs":{"linux":"jq"}},{"id":"fd","refs":{"linux":"fd"},"equivalents":{"dnf":["fd-find"]}}],"sourceInventory":{"apt":["build-essential"]}}`),
					choices:  writeTempManifest(t, `{"version":1,"target":"linux","apps":{"apt:build-essential":{"alternative":"gcc"}}}`)}
				apply(t, r, ApplyFlags{})
				if got := installed(t, r); !slices.Equal(got, []string{"fd", "gcc", "jq", "ripgrep"}) {
					t.Fatalf("the first run installed %q", got)
				}
				hostReleaseFn = known
				host.installed["fd-find"] = true // the distribution provides this one too
				change(t, host)
				check(t, r)
				kept(t, r)
			})
		}
	}
}

// A package of the own profile that has the compiler is the build tools, whatever its name is.
// Nobody gets a second one, and a prune keeps the one that is there.
func TestAnyCompilerOfTheOwnProfileIsTheBuildTools(t *testing.T) {
	for name, tc := range map[string]struct {
		first, declared string // the packages of the first setup, and of the one that chooses the build tools
		compiler        string
	}{
		"the same package":               {"jq gcc ripgrep", "jq", "gcc"},
		"another package":                {"jq gcc13 ripgrep", "jq gcc13", "gcc13"},
		"another package, not named now": {"jq gcc13 ripgrep", "jq", "gcc13"},
		"a package that brings it":       {"jq gcc-set ripgrep", "jq", "gcc-set"},
		"none":                           {"jq ripgrep", "jq", ""},
	} {
		t.Run(name, func(t *testing.T) {
			profile, _ := newProfileComputer(t)
			setup := func(names, more string) string {
				var apps []string
				for _, name := range strings.Fields(names) {
					apps = append(apps, `{"id":"`+name+`","refs":{"linux":"`+name+`"}}`)
				}
				return writeTempManifest(t, `{"version":1,"name":"fixture","apps":[`+strings.Join(apps, ",")+`]`+more+`}`)
			}
			if _, err := RunApply(ApplyFlags{Manifest: setup(tc.first, "")}); err != nil {
				t.Fatal(err)
			}
			manifest := setup(tc.declared, `,"sourceInventory":{"apt":["build-essential"]}`)
			choices := writeTempManifest(t, `{"version":1,"target":"linux","apps":{"apt:build-essential":{"alternative":"gcc"}}}`)
			want := map[bool]string{true: "present", false: "skipped"}[tc.compiler != ""]
			if row := runTargetPlan(t, PlanFlags{Manifest: manifest, Choices: choices}).row("gcc"); row.CurrentStatus != want || tc.compiler != "" && (row.Ref != tc.compiler || row.Driver != "nix") {
				t.Errorf("plan: %+v", row)
			}
			raw, err := RunVerify(VerifyFlags{Manifest: manifest, Choices: choices})
			if err != nil {
				t.Fatal(err)
			}
			for _, item := range raw.(*VerifyResult).Results {
				if item.ID == "gcc" && (item.Status == "pass") != (tc.compiler != "") {
					t.Errorf("verify: %+v", item)
				}
			}
			for _, step := range []struct {
				flags ApplyFlags
				left  string // of the first setup
			}{
				{ApplyFlags{}, tc.first},
				{ApplyFlags{Prune: true, DryRun: true}, tc.first},
				{ApplyFlags{Prune: true, Confirm: true}, strings.TrimSuffix(tc.first, " ripgrep")},
			} {
				step.flags.Manifest, step.flags.Choices = manifest, choices
				raw, err := RunApply(step.flags)
				if err != nil {
					t.Fatal(err)
				}
				if step.flags.Prune && !slices.Equal(raw.(*ApplyResult).Pruned, []string{"ripgrep"}) {
					t.Errorf("%+v: pruned %q", step.flags, raw.(*ApplyResult).Pruned)
				}
				set, _ := profile.Current()
				left := strings.Fields(step.left)
				slices.Sort(left)
				if got := slices.Sorted(maps.Keys(set.Elements)); !slices.Equal(got, left) {
					t.Errorf("%+v: the profile has %q, want %q", step.flags, got, left)
				}
			}
		})
	}
}

// The name of an app of another package manager says nothing about the profile of Endstate.
func TestAPruneIgnoresTheNamesOfOtherPackageManagers(t *testing.T) {
	_, host := newProfileComputer(t)
	host.installed["ripgrep"] = true
	first := writeTempManifest(t, `{"version":1,"name":"first","apps":[{"id":"jq","refs":{"linux":"jq"}},{"id":"old","refs":{"linux":"ripgrep"}}]}`)
	hostReleaseFn = func() (distro.Release, error) { return distro.Release{}, distro.ErrUnavailable }
	if _, err := RunApply(ApplyFlags{Manifest: first}); err != nil {
		t.Fatal(err)
	}
	second := writeTempManifest(t, `{"version":1,"name":"second","apps":[{"id":"jq","refs":{"linux":"jq"}},
		{"id":"search","driver":"flatpak","refs":{"linux":"org.example.ripgrep"},"equivalents":{"dnf":["ripgrep"]}}]}`)
	raw, err := RunApply(ApplyFlags{Manifest: second, Prune: true, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	result := raw.(*ApplyResult)
	if len(result.Actions) != 2 || !slices.ContainsFunc(result.Actions, func(a ApplyAction) bool { return a.ID == "search" && a.Reason == ReasonHostProvided }) {
		t.Fatalf("the distribution provides the app: %+v", result.Actions)
	}
	if !slices.Equal(result.Pruned, []string{"ripgrep"}) {
		t.Errorf("pruned %q", result.Pruned)
	}
}
