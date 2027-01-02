// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// fixedAdvice are the reviewed literals outside of next_command.go that name a command. None
// has a value of the run: each is a help text, always the same, or has a <word> to fill in.
var fixedAdvice = regexp.MustCompile("^(" + strings.Join([]string{
	`bootstrap\b`, `generations\b`, `backup (--help|login|signup|recover)\b`,
	`backup push( --profile <path>)?`, `backup pull --version-id <(id|older)>( --to <path>)?`,
	`backup delete-version --backup-id <id> --version-id <id> --confirm`,
	`(saves|schedule) --help`, `updates --json`,
	`schedule (set --save-changes on|enable)'`, `schedule run has no option`, `schedule discard-upload --artifact-sha256 <sha> --confirm`, `saves (list|refresh)'`, `scan --manifest <file>`, `capture --out <file>`,
	`links$`, `links (remove|forget) %d( --confirm)?$`, `links answer %d yes$`, `links' to see the numbers\.$`, // the command has no option of a run, and a number needs no quotation marks
	`unlock --from <file> --out <new file>.endstate$`,
	`import --from unigetui".\n`,                                     // the first line of an imported setup says where it comes from
	`rollback --remove-apps removes the ones that you name`,          // the option; the person chooses the apps
	`restore --manifest <setup> --enable-restore --restore-filter $`, // planner.RestoreAlone, for a client
}, "|") + ")")

// fixedParts are the same, where the literal ends or has a place for a word.
var fixedParts = map[string]bool{
	"Run endstate ": true, // and the help of a command
	"endstate ":     true, // and the version
	"endstate %s has no option %q. Nothing was changed.": true,
	"// Tool: endstate %s%s\n":                           true, // the version, in an imported setup
}

// A command that a text builds by hand forgets an option of the run sooner or later.
func TestNoTextNamesACommandByHand(t *testing.T) {
	type literal struct{ place, text string }
	var literals []literal
	for _, root := range []string{"../../cmd", "../../internal"} {
		if err := filepath.WalkDir(root, func(path string, _ fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			set := token.NewFileSet()
			file, err := parser.ParseFile(set, path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(n ast.Node) bool {
				if basic, ok := n.(*ast.BasicLit); ok && basic.Kind == token.STRING {
					if text, err := strconv.Unquote(basic.Value); err == nil {
						literals = append(literals, literal{filepath.ToSlash(set.Position(basic.Pos()).String()), text})
					}
				}
				return true
			})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	verbs := map[string]bool{}
	for _, l := range literals {
		if usage, ok := strings.CutPrefix(l.text, "Usage: endstate "); ok {
			verbs[regexp.MustCompile(`^[a-z-]*`).FindString(usage)] = true
		}
	}
	if len(verbs) < 15 || !verbs["apply"] || !verbs["rollback"] {
		t.Fatalf("the usage texts name only %v", verbs)
	}
	for _, l := range literals {
		if strings.HasPrefix(l.text, "Usage: ") {
			continue
		}
		for _, found := range regexp.MustCompile(`(?s)\bendstate (([a-z-]*).*)`).FindAllStringSubmatch(strings.ReplaceAll(l.text, " endstate ", " \x00endstate "), -1) {
			for _, call := range strings.Split(found[0], "\x00") {
				rest := strings.TrimPrefix(call, "endstate ")
				verb := regexp.MustCompile(`^[a-z-]*`).FindString(rest)
				if (rest == "" || verbs[verb]) && !strings.Contains(l.place, "/next_command.go:") && !fixedAdvice.MatchString(rest) && !fixedParts[l.text] {
					t.Errorf("%s names a command by hand: %q", l.place, l.text)
				}
			}
		}
	}
}

func TestACommandIsOneLineOfTheShell(t *testing.T) {
	for _, c := range []struct {
		goos string
		c    func(goos string) *nextCommand
		want string
	}{
		{"linux", ApplyFlags{Manifest: "a b", Only: "-x,y", RestoreFilter: NoIDs, RestoreTargets: []string{"a=1", "b=2"}, DryRun: true, Events: "jsonl"}.command,
			`endstate apply --manifest 'a b' '--only=-x,y' --restore-filter , --restore-target 'a=1' --restore-target 'b=2' --dry-run --events jsonl`},
		{"windows", ApplyFlags{Manifest: `C:\a b\c`, Only: "x,y"}.command, `endstate apply --manifest "C:\a b\c" --only "x,y"`},
		{"windows", RestoreFlags{Manifest: "@a", Export: `C:\a b\`}.command, `endstate restore --manifest "@a" --export FILE`},
		{"windows", PlanFlags{Manifest: "50% of $home"}.command, "endstate plan --manifest FILE"},
		{"linux", PlanFlags{Manifest: "50% of $home"}.command, "endstate plan --manifest '50% of $home'"},
		{"linux", RebuildFlags{From: "a", NoRestore: true}.live(true).command, "endstate rebuild --from a --no-restore --bootstrap-backends"},
		{"linux", RebuildFlags{From: "a", DryRun: true, NoBootstrap: true}.live(true).command, "endstate rebuild --from a --confirm --no-bootstrap"},
		{"linux", ApplyFlags{Manifest: "a", Prune: true, DryRun: true, ShowLeftOut: true}.live(false).command, "endstate apply --manifest a --prune --confirm"},
	} {
		text, hidden := c.c(c.goos).line()
		if text != c.want || hidden != strings.Contains(c.want, "FILE") {
			t.Errorf("on %s: %s, hidden %v, want %s", c.goos, text, hidden, c.want)
		}
	}
}
