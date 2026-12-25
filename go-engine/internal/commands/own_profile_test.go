// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver/packagekit"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/realizer/nix"
)

// profileRealizer keeps a Nix profile with its generations, and the programs of it as files.
type profileRealizer struct {
	*fakeRealizer
	store       string // has a folder for each package
	next        int
	numbered    bool // elements have the names and the records of the real backend
	unreadable  error
	generations []map[string]realizer.Element
	active      int
	removed     []string
}

func (p *profileRealizer) Capabilities() provision.Capabilities {
	return provision.Capabilities{AtomicSet: true, NativeRollback: true}
}

func (p *profileRealizer) Current() (realizer.Set, error) {
	return realizer.Set{Generation: p.active, Elements: maps.Clone(p.generations[p.active])}, p.unreadable
}

func (p *profileRealizer) Plan(wanted []realizer.Installable) (diff realizer.Diff, _ error) {
	set, err := p.Current()
	if err != nil {
		return diff, err
	}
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
	for _, element := range p.generations[generation] {
		if hasProgram(element.StorePaths, "g++") {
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

// Realize refuses a second package with the compiler, as Nix does: the one in the profile
// stays, and so does the first one of the request.
func (p *profileRealizer) Realize(wanted []realizer.Installable) (realizer.Result, error) {
	failed := map[int]realizer.ItemFailure{}
	added := map[string]realizer.Element{}
	collision := &realizer.Error{Code: envelope.ErrInstallFailed, Subcode: "collision"}
	before, _ := p.Current()
	for i, one := range wanted {
		name := leafAttr(one.Ref)
		element := realizer.Element{Name: name, AttrPath: name, StorePaths: []string{p.download(name)}}
		if hasProgram(element.StorePaths, "g++") {
			for _, there := range before.Elements {
				if hasProgram(there.StorePaths, "g++") {
					failed[i] = realizer.ItemFailure{Err: collision, ConflictsWithInstalled: strings.TrimPrefix(filepath.Base(there.StorePaths[0]), "example-")}
				}
			}
			for _, there := range added {
				if _, stays := failed[i]; !stays && hasProgram(there.StorePaths, "g++") {
					failed[i] = realizer.ItemFailure{Err: collision, ConflictsWith: there.RequestedRef}
				}
			}
			if _, out := failed[i]; out {
				continue
			}
		}
		element.RequestedRef, element.Resolution = one.Ref, &realizer.InputResolution{ExpandedRef: one.Ref}
		if p.numbered {
			p.next++
			name = fmt.Sprintf("p%d", p.next)
			element.Name, element.AttrPath, element.ID = name, "packages.x86_64-linux."+name, one.ID
		}
		added[name] = element
	}
	if len(added) == 0 {
		return realizer.Result{Failed: failed, Err: collision, After: before}, nil
	}
	result := p.change(func(set map[string]realizer.Element) { maps.Copy(set, added) })
	result.Failed = failed
	return result, nil
}

// download puts a package into the store. The names with gcc have the compiler.
func (p *profileRealizer) download(name string) string {
	folder := filepath.Join(p.store, "example-"+name)
	if !strings.HasPrefix(name, "gcc") {
		return folder
	}
	has := folder
	if name == "gcc-set" { // Nix also puts the packages into a profile that this file names
		has = filepath.Join(p.store, "example-inner")
		_ = os.MkdirAll(filepath.Join(folder, "nix-support"), 0o755)
		_ = os.WriteFile(filepath.Join(folder, "nix-support", "propagated-user-env-packages"), []byte(has+" "+folder+"\n"), 0o644)
	}
	_ = os.MkdirAll(filepath.Join(has, "bin"), 0o755)
	_ = os.WriteFile(filepath.Join(has, "bin", "g++"), nil, 0o755)
	return folder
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

// chooseTools is a setup with these packages, and with the build tools when tools says so.
func chooseTools(t *testing.T, tools bool, refs ...string) (setup, choices string) {
	t.Helper()
	var apps []string
	for i, ref := range refs {
		if ref != "" {
			apps = append(apps, fmt.Sprintf(`{"id":"app-%d","refs":{"linux":%q}}`, i, ref))
		}
	}
	more := ""
	if tools {
		more = `,"sourceInventory":{"apt":["build-essential"]}`
	}
	return writeTempManifest(t, `{"version":1,"name":"fixture","apps":[`+strings.Join(apps, ",")+`]`+more+`}`),
		writeTempManifest(t, `{"version":1,"target":"linux","apps":{"apt:build-essential":{"alternative":"gcc"}}}`)
}

func (p *profileRealizer) refs() []string {
	set, _ := p.Current()
	var refs []string
	for _, element := range set.Elements {
		refs = append(refs, element.RequestedRef)
	}
	slices.Sort(refs)
	return refs
}

// A setup that chooses the build tools always ends with what it names and at most one compiler.
// A compiler that it names is the build tools. One that it does not name counts only while no
// named one needs its place.
func TestTheProfileConvergesToOneCompiler(t *testing.T) {
	all := []string{"gcc", "gcc13", "example#gcc14", "gcc-set", ""}
	for _, distribution := range []string{"has a line", "has them", "has no line"} { // for the build tools
		for _, old := range all {
			for _, named := range all {
				t.Run(fmt.Sprintf("%s, %q then %q", distribution, old, named), func(t *testing.T) {
					profile, host := newProfileComputer(t)
					profile.numbered = true
					line := distribution != "has no line"
					for _, name := range []string{"gcc", "gcc-c++", "make"} {
						host.installed[name] = distribution == "has them"
					}
					if !line {
						hostReleaseFn = func() (distro.Release, error) { return distro.Release{}, distro.ErrUnavailable }
					}
					first, _ := chooseTools(t, false, "jq", old, "ripgrep")
					if _, err := RunApply(ApplyFlags{Manifest: first}); err != nil {
						t.Fatal(err)
					}
					setup, choices := chooseTools(t, true, "jq", named)
					want := cmp.Or(named, old)
					if want == "" && !line {
						want = "gcc"
					}
					swaps := old != "" && named != "" && old != named
					unknown := named == "gcc-set" && old != named // no name says what is in it

					row := runTargetPlan(t, PlanFlags{Manifest: setup, Choices: choices}).row("gcc")
					switch {
					case want == "" && distribution == "has them":
						if row.CurrentStatus != "present" || row.Driver != "packagekit" {
							t.Errorf("plan: %+v", row)
						}
					case want == "":
						if row.CurrentStatus != "skipped" || row.Reason != "native_preview_required" {
							t.Errorf("plan: %+v", row)
						}
					case !unknown:
						if status := map[bool]string{true: "present", false: "missing"}[want == old]; row.Ref != want || row.Driver != "nix" || row.CurrentStatus != status {
							t.Errorf("plan: %+v, want %s %s", row, want, status)
						}
					}

					before := profile.active
					raw, err := RunApply(ApplyFlags{Manifest: setup, Choices: choices, Prune: true, DryRun: true})
					if err != nil || profile.active != before {
						t.Fatalf("a preview: %v", err)
					}
					gone := 1 // ripgrep
					if swaps && !unknown {
						gone = 2
					}
					if pruned := raw.(*ApplyResult).Pruned; len(pruned) != gone {
						t.Errorf("a preview would remove %q", pruned)
					}

					// Without a prune nothing goes away, and nothing comes beside the old compiler.
					if _, err := RunApply(ApplyFlags{Manifest: setup, Choices: choices}); err != nil {
						t.Fatal(err)
					}
					if swaps && !slices.Contains(profile.refs(), old) || swaps && slices.Contains(profile.refs(), named) {
						t.Errorf("apply: %q", profile.refs())
					}

					runs := 1
					if swaps {
						runs = 2 // the first one makes the place
					}
					for range runs {
						raw, err = RunApply(ApplyFlags{Manifest: setup, Choices: choices, Prune: true, Confirm: true})
						if err != nil {
							t.Fatal(err)
						}
					}
					expect := slices.DeleteFunc([]string{want, "jq"}, func(ref string) bool { return ref == "" })
					slices.Sort(expect)
					if got := profile.refs(); !slices.Equal(got, expect) {
						t.Fatalf("after %d runs: %q, want %q", runs, got, expect)
					}
					if result := raw.(*ApplyResult); result.Summary.Failed != 0 {
						t.Errorf("the last run: %+v", result.Actions)
					}

					settled := profile.active
					raw, err = RunApply(ApplyFlags{Manifest: setup, Choices: choices, Prune: true, Confirm: true})
					if err != nil || profile.active != settled || raw.(*ApplyResult).Summary.Failed != 0 {
						t.Errorf("one more run changes something: %q, %v", profile.refs(), err)
					}
					if want == "" {
						return
					}
					if row := runTargetPlan(t, PlanFlags{Manifest: setup, Choices: choices}).row("gcc"); row.Ref != want || row.CurrentStatus != "present" {
						t.Errorf("the last plan: %+v", row)
					}
					verified, verr := RunVerify(VerifyFlags{Manifest: setup, Choices: choices})
					if verr != nil || verified.(*VerifyResult).Summary.Fail != 0 {
						t.Errorf("verify: %+v, %v", verified, verr)
					}
				})
			}
		}
	}
}

// The run that takes the old compiler away says that the build tools are gone with it.
func TestTheRunThatMakesPlaceReportsNoBuildTools(t *testing.T) {
	profile, _ := newProfileComputer(t)
	profile.numbered = true
	first, _ := chooseTools(t, false, "gcc13")
	if _, err := RunApply(ApplyFlags{Manifest: first}); err != nil {
		t.Fatal(err)
	}
	for _, named := range []string{"gcc14", "gcc-set"} {
		setup, choices := chooseTools(t, true, named)
		raw, err := RunApply(ApplyFlags{Manifest: setup, Choices: choices, Prune: true, Confirm: true})
		if err != nil {
			t.Fatal(err)
		}
		result := raw.(*ApplyResult)
		if len(result.Pruned) != 1 || result.Summary.Failed != 2 || result.Summary.Skipped != 0 {
			t.Errorf("%s: %+v, pruned %q", named, result.Summary, result.Pruned)
		}
		for _, action := range result.Actions {
			if action.Status != "failed" || action.Reason != "file_conflict" || !strings.HasSuffix(action.Message, "Run the same command again.") {
				t.Errorf("%s: %+v", named, action)
			}
		}
		if err := profile.Rollback(1); err != nil {
			t.Fatal(err)
		}
	}
}

// A setup that names two compilers keeps the one that is there, and no run changes that.
func TestTwoNamedCompilersStayAsTheyAre(t *testing.T) {
	profile, _ := newProfileComputer(t)
	profile.numbered = true
	first, _ := chooseTools(t, false, "gcc-set")
	if _, err := RunApply(ApplyFlags{Manifest: first}); err != nil {
		t.Fatal(err)
	}
	setup, choices := chooseTools(t, true, "gcc14", "gcc-set")
	if row := runTargetPlan(t, PlanFlags{Manifest: setup, Choices: choices}).row("gcc"); row.Ref != "gcc-set" || row.CurrentStatus != "present" {
		t.Errorf("plan: %+v", row)
	}
	for range 2 {
		raw, err := RunApply(ApplyFlags{Manifest: setup, Choices: choices, Prune: true, Confirm: true})
		if err != nil || !slices.Equal(profile.refs(), []string{"gcc-set"}) || raw.(*ApplyResult).Summary.Failed != 1 {
			t.Errorf("%q, %+v, %v", profile.refs(), raw, err)
		}
	}
}

// A cross compiler has the name of the compiler and none of its programs.
func TestANamedPackageBesideACompilerThatTheSetupDoesNotName(t *testing.T) {
	_, host := newProfileComputer(t)
	for _, name := range []string{"gcc", "gcc-c++", "make"} {
		host.installed[name] = true
	}
	setup, choices := chooseTools(t, true, "jq", "pkgsCross.example.buildPackages.gcc")
	row := runTargetPlan(t, PlanFlags{Manifest: setup, Choices: choices}).row("gcc")
	if row.CurrentStatus != "present" || row.Driver != "packagekit" {
		t.Errorf("a cross compiler is not the build tools: %+v", row)
	}
}

// The profile entry counts by what it has, not by its name. Entries of an older version have no
// record of their request.
func TestACrossCompilerIsNotTheBuildTools(t *testing.T) {
	profile, _ := newProfileComputer(t)
	cross := filepath.Join(profile.store, "example-cross")
	writeRepoFile(t, cross, "bin/example-g++", "")
	profile.generations[0]["p1"] = realizer.Element{Name: "p1", AttrPath: "legacyPackages.x86_64-linux.pkgsCross.example.buildPackages.gcc", StorePaths: []string{cross}}
	profile.generations[0]["p2"] = realizer.Element{Name: "p2", AttrPath: "legacyPackages.x86_64-linux.gcc13", StorePaths: []string{profile.download("gcc13")}}
	profile.activate(0)
	setup, choices := chooseTools(t, true)
	if row := runTargetPlan(t, PlanFlags{Manifest: setup, Choices: choices}).row("gcc"); row.Ref != "gcc13" || row.CurrentStatus != "present" {
		t.Errorf("plan: %+v", row)
	}
	raw, err := RunApply(ApplyFlags{Manifest: setup, Choices: choices, Prune: true, Confirm: true})
	if err != nil || !slices.Equal(raw.(*ApplyResult).Pruned, []string{"p1"}) {
		t.Errorf("pruned %+v, %v", raw, err)
	}
}

// Nobody gets a line for a second compiler because the profile could not be read.
func TestAProfileThatCannotBeReadGivesNoLine(t *testing.T) {
	profile, _ := newProfileComputer(t)
	first, _ := chooseTools(t, false, "gcc13")
	if _, err := RunApply(ApplyFlags{Manifest: first}); err != nil {
		t.Fatal(err)
	}
	profile.unreadable = &realizer.Error{Code: envelope.ErrRealizerUnavailable, Stage: "inventory", Subcode: "profile_read"}
	setup, choices := chooseTools(t, true)
	if raw, err := RunPlan(PlanFlags{Manifest: setup, Choices: choices}); err == nil {
		t.Errorf("a plan without the profile: %+v", raw)
	}
	if raw, err := RunVerify(VerifyFlags{Manifest: setup, Choices: choices}); err == nil {
		t.Errorf("a verify without the profile: %+v", raw)
	}
}

// preparedProfile resolves each request before the install, as Nix does.
type preparedProfile struct{ *profileRealizer }

func (preparedProfile) Prepare(items []realizer.Installable) ([]realizer.Installable, error) {
	items = slices.Clone(items)
	for i := range items {
		items[i].Resolution = &realizer.InputResolution{ExpandedRef: items[i].Ref}
	}
	return items, nil
}

// The order of the rows does not decide which one of two compilers stays.
func TestANamedPackageComesBeforeAStandIn(t *testing.T) {
	profile, _ := newProfileComputer(t)
	profile.numbered = true
	mf := &manifest.Manifest{Name: "fixture", Apps: []manifest.App{
		{ID: "tools", Refs: map[string]string{"linux": "gcc"}, StandIn: "g++"},
		{ID: "named", Refs: map[string]string{"linux": "gcc-set"}},
	}}
	raw, err := runApplyRealizer(ApplyFlags{}, mf, preparedProfile{profile}, events.NewEmitter("apply-test", false), "apply-test", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result := raw.(*ApplyResult); !slices.Equal(profile.refs(), []string{"gcc-set"}) || result.Summary.Success != 2 || result.Summary.Failed != 0 || derefRef(result.Actions[0].Ref) != "gcc-set" || result.Actions[0].Resolution.ExpandedRef != "gcc-set" {
		t.Errorf("%q, %+v", profile.refs(), result)
	}
}

func TestTheNumberedVersionsOfAPackage(t *testing.T) {
	for ref, want := range map[string]bool{
		"gcc": true, "gcc14": true, "example#gcc13": true, "nixpkgs#legacyPackages.x86_64-linux.gcc14": true,
		"gcc-arm-embedded": false, "gccgo": false, "gcc-unwrapped": false, "libgcc": false, "pkgsCross.example.gcc": false, "example#a.b.gcc": false,
	} {
		if isVersionOf(ref, "gcc") != want {
			t.Errorf("%s: want %v", ref, want)
		}
	}
}
