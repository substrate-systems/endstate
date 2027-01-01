// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
	"math/rand/v2"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// An app leaves a save when --exclude names it, or when it is certainly the same installation. Each case
// is one way in which a capture can decide it.
func TestOnlyTheNamedInstallationLeaves(t *testing.T) {
	notes := "winget|Ex.Notes|Notes|1.0|notes"
	snake12 := "winget|Snake.3.12|Snake 3.12|3.12.1|snake12=Snake 3.12.1"
	snake11, listed11 := "winget|Snake.3.11|Snake 3.11|3.11.4|snake11=Snake 3.11.4", "uninstall_list|snake11=Snake 3.11.4|x|3.11.4"
	shop, tools := "winget|Ex.Shop|Shop|1.0|shop", "uninstall_list|tools|Shop Extra Tools|2.0"
	record := "chocolatey|grep|grep|1.0|grepkey=Grep" // with "blind|chocolatey" nobody knows its entries
	tool, choco := "winget|Ex.Tool|Tool|1.0|tool", "chocolatey|tool|tool|1.0|tool=Tool"
	own, named := "uninstall_list|own|Tool|1.0", "chocolatey|tool|tool|1.0"
	python11, python12 := "uninstall_list|{P11}=Python 3.11.4 (64-bit)|x|3.11.4", "uninstall_list|{P12}=Python 3.12.1 (64-bit)|x|3.12.1"
	python, python313 := "chocolatey|python|python|3.13.0", "chocolatey|python313|python313|3.13.0|{P13}=Python 3.13.0 (64-bit)" // the first one installs the second
	winPython := "winget|Python.Python.3.12|Python 3.12|3.12.1|{P12}=Python 3.12.1 (64-bit)"
	editor, noRecord := "chocolatey|editor.install|editor.install|1.90|{EA}_is1=Flat Code Studio", "chocolatey|editor.install|editor.install|1.91"
	code := "uninstall_list|{EA}_is1=Flat Code Studio|x|1.91" // the program of this package, after it updated itself
	zip64, zip32 := "uninstall_list|7-Zip=7-Zip 23.01 (x64)|x|23.01", "uninstall_list|7z32=7-Zip 19.00|x|19.00"
	noDetails := []string{warningNoDetails, warningUnowned}
	with := func(codes []string, more ...string) []string { return append(slices.Clone(codes), more...) }
	for name, steps := range map[string][]choiceStep{
		"a new save, and a package of Chocolatey has no record": {
			{here: []string{notes, snake12, listed11, record, "blind|chocolatey"}, exclude: "uninstall_list:snake11", has: []string{"ex-notes 1.0", "grep 1.0", "snake-3-12 3.12.1"},
				out: []string{"uninstall_list:snake11"}, unread: []string{"uninstall_list:grepkey"}, warned: []string{warningUnowned, "uncertain_match snake11"}},
			{here: []string{notes, snake12, listed11, record}, has: []string{"ex-notes 1.0", "grep 1.0", "snake-3-12 3.12.1"}, out: []string{"uninstall_list:snake11"}},
			{here: []string{notes, snake12, listed11, record}, has: []string{"ex-notes 1.0", "grep 1.0", "snake-3-12 3.12.1"}, out: []string{"uninstall_list:snake11"}},
		},
		"a new save without details, and the longer name leaves": {
			{here: []string{notes, shop, tools, "blind|winget"}, exclude: "uninstall_list:tools", has: []string{"ex-notes 1.0", "ex-shop 1.0"},
				out: []string{"uninstall_list:tools"}, warned: with(noDetails, "uncertain_match tools")},
			{here: []string{notes, shop, tools}, has: []string{"ex-notes 1.0", "ex-shop 1.0"}, out: []string{"uninstall_list:tools"}},
		},
		// Winget shows an app with the name of its uninstall entry, so the entry is not missing, whether the
		// package stays or leaves. The warning is about the base entry, which has no package with its name. An entry with another name can be of any package, so that one is missing.
		"a new save without details, and the packages have the names of their entries": {
			{here: []string{notes, shop, tool, "blind|winget"}, exclude: "winget:Ex.Shop,winget:Ex.Tool", has: []string{"ex-notes 1.0"},
				out: []string{"winget:Ex.Shop", "winget:Ex.Tool"}, warned: noDetails},
			{here: []string{notes, shop, tool, "blind|winget"}, has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Shop", "winget:Ex.Tool"}, warned: noDetails},
			{here: []string{notes, shop, tool}, has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Shop/shop", "winget:Ex.Tool/tool"}},
		},
		"a new save without details, and one entry has another name": {
			{here: []string{notes, shop, tools, "blind|winget"}, exclude: "winget:Ex.Shop", has: []string{"ex-notes 1.0"},
				out: []string{"winget:Ex.Shop"}, unread: []string{"uninstall_list:tools"}, warned: noDetails},
		},
		"an update without details, and the entry is another program": {
			{here: []string{notes, snake12}, has: []string{"ex-notes 1.0", "snake-3-12 3.12.1"}},
			{here: []string{notes, snake12, listed11, "blind|winget"}, exclude: "uninstall_list:snake11", has: []string{"ex-notes 1.0", "snake-3-12 3.12.1"},
				out: []string{"uninstall_list:snake11"}, warned: []string{warningNoDetails, "uncertain_match snake11"}},
			{here: []string{notes, snake12, listed11}, has: []string{"ex-notes 1.0", "snake-3-12 3.12.1"}, out: []string{"uninstall_list:snake11"}},
		},
		"an update without details, and the package is another program": {
			{here: []string{notes, listed11}, has: []string{"ex-notes 1.0", "snake11 3.11.4"}},
			{here: []string{notes, listed11, snake12, "blind|winget"}, exclude: "winget:Snake.3.12", has: []string{"ex-notes 1.0", "snake11 3.11.4"},
				out: []string{"winget:Snake.3.12"}, unread: []string{"uninstall_list:snake12"}, warned: with(noDetails, "uncertain_match Snake.3.12")},
			{here: []string{notes, listed11, snake12}, has: []string{"ex-notes 1.0", "snake11 3.11.4"}, out: []string{"winget:Snake.3.12/snake12"}},
			{here: []string{notes, listed11, snake12}, has: []string{"ex-notes 1.0", "snake11 3.11.4"}, out: []string{"winget:Snake.3.12/snake12"}},
		},
		"the program of the save is named, and the other one could be it": {
			{here: []string{notes, listed11}, has: []string{"ex-notes 1.0", "snake11 3.11.4"}},
			{here: []string{notes, listed11, snake12, "blind|winget"}, exclude: "snake11", has: []string{"ex-notes 1.0"},
				out: []string{"uninstall_list:snake11"}, unread: []string{"uninstall_list:snake12"}, warned: with(noDetails, "uncertain_match_left_out Snake.3.12")},
			{here: []string{notes, listed11, snake12}, has: []string{"ex-notes 1.0", "snake-3-12 3.12.1"}, out: []string{"uninstall_list:snake11"}},
		},
		"the same, and each source answers": {
			{here: []string{notes, listed11, snake12}, exclude: "snake11", has: []string{"ex-notes 1.0", "snake-3-12 3.12.1"}, out: []string{"uninstall_list:snake11"}},
			{here: []string{notes, listed11, snake12, "uninstall_list|snake13=Snake 3.13.0|x|3.13.0"}, has: []string{"ex-notes 1.0", "snake-3-12 3.12.1", "snake13 3.13.0"}, out: []string{"uninstall_list:snake11"}},
		},
		// Its key is gone, and only this one has its maker and its name without the version. That is a
		// likeness, so the update asks, and the entry stays as it was.
		"the left-out one is gone, and another one is like it": {
			{here: []string{notes, listed11}, exclude: "snake11", has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:snake11"}},
			{here: []string{notes, snake12}, has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:snake11"}, warned: []string{"uncertain_match_left_out Snake.3.12"}},
		},
		// The record of this package names no uninstall entry, so its name is all that the two share.
		"the package of Chocolatey has only the name of the saved program": {
			{here: []string{notes, own}, has: []string{"ex-notes 1.0", "own 1.0"}},
			{here: []string{notes, own, named}, exclude: "chocolatey:tool", has: []string{"ex-notes 1.0", "own 1.0"}, out: []string{"chocolatey:tool"}, warned: []string{"uncertain_match tool"}},
			{here: []string{notes, own, named}, has: []string{"ex-notes 1.0", "own 1.0"}, out: []string{"chocolatey:tool"}},
			{here: []string{notes, own, named, "chocolatey!"}, has: []string{"ex-notes 1.0", "own 1.0"}, out: []string{"chocolatey:tool"}, warned: []string{"capture_source_unavailable"}},
			{here: []string{notes, own, named}, has: []string{"ex-notes 1.0", "own 1.0"}, out: []string{"chocolatey:tool"}},
		},
		"the saved program is named, and the package of Chocolatey has only its name": {
			{here: []string{notes, own}, has: []string{"ex-notes 1.0", "own 1.0"}},
			{here: []string{notes, own, named}, exclude: "own", has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:own"}, warned: []string{"uncertain_match_left_out tool"}},
			{here: []string{notes, own, named}, has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:own"}, warned: []string{"uncertain_match_left_out tool"}},
		},
		"Winget fails, and the package of Chocolatey has only the name of the saved one": {
			{here: []string{notes, tool}, has: []string{"ex-notes 1.0", "ex-tool 1.0"}},
			{here: []string{notes, tool, named, "winget!"}, exclude: "chocolatey:tool", has: []string{"ex-notes 1.0", "ex-tool 1.0"}, out: []string{"chocolatey:tool"},
				warned: []string{"winget_source_unavailable", warningUnowned, "uncertain_match tool"}},
			{here: []string{notes, tool, named}, has: []string{"ex-notes 1.0", "ex-tool 1.0"}, out: []string{"chocolatey:tool"}},
		},
		// Each has a key and a version of its own, so none of them goes on as the package. The update that
		// takes the package in says it once.
		"a program by hand is now one of two packages, and only one of them names its entry": {
			{here: []string{notes, "uninstall_list|Ex-Zip=Ex-Zip 23.01 (x64)@Example|x|23.01"}, has: []string{"ex-notes 1.0", "ex-zip 23.01"}},
			{here: []string{notes, "chocolatey|exzip.install|exzip.install|24.0|Ex-Zip=Ex-Zip 24.00 (x64)@Example", "chocolatey|exzip|exzip|24.0"},
				has: []string{"ex-notes 1.0", "ex-zip 24.0", "exzip 24.0"}},
			{here: []string{notes, "chocolatey|exzip.install|exzip.install|24.0|Ex-Zip=Ex-Zip 24.00 (x64)@Example", "chocolatey|exzip|exzip|24.0"}, exclude: "chocolatey:exzip",
				has: []string{"ex-notes 1.0", "ex-zip 24.0"}, out: []string{"chocolatey:exzip"}},
		},
		"Winget comes back with another entry, and the old one stays in the list": {
			{here: []string{notes, "winget|Ex.Tool|Tool|1.0|t1=Tool"}, has: []string{"ex-notes 1.0", "ex-tool 1.0"}},
			{here: []string{notes, "uninstall_list|t1=Tool|x|1.0"}, has: []string{"ex-notes 1.0", "ex-tool 1.0"}},
			{here: []string{notes, "uninstall_list|t1=Tool|x|1.0", "uninstall_list|t2=Tool|x|2.0"}, has: []string{"ex-notes 1.0", "ex-tool 1.0", "t2 2.0"}},
			{here: []string{notes, "uninstall_list|t1=Tool|x|1.0", "winget|Ex.Tool|Tool|2.0|t2=Tool"}, has: []string{"ex-notes 1.0", "ex-tool 2.0", "t1 1.0"}},
			{here: []string{notes, "uninstall_list|t1=Tool|x|1.0", "winget|Ex.Tool|Tool|2.0|t2=Tool"}, has: []string{"ex-notes 1.0", "ex-tool 2.0", "t1 1.0"}},
			{here: []string{notes, "uninstall_list|t1=Tool|x|1.0", "winget|Ex.Tool|Tool|2.0|t2=Tool"}, has: []string{"ex-notes 1.0", "ex-tool 2.0", "t1 1.0"}},
		},
		"a package has only the name of two saved programs": {
			{here: []string{notes, python11, python12}, has: []string{"ex-notes 1.0", "{p11} 3.11.4", "{p12} 3.12.1"}},
			{here: []string{notes, python11, python12, python, python313}, has: []string{"ex-notes 1.0", "python 3.13.0", "python313 3.13.0", "{p11} 3.11.4", "{p12} 3.12.1"}, warned: []string{"uncertain_match python"}},
			{here: []string{notes, python11, python12, python, python313}, has: []string{"ex-notes 1.0", "python 3.13.0", "python313 3.13.0", "{p11} 3.11.4", "{p12} 3.12.1"}},
		},
		"the same, and another app is named": {
			{here: []string{notes, python11, python12}, has: []string{"ex-notes 1.0", "{p11} 3.11.4", "{p12} 3.12.1"}},
			{here: []string{notes, python11, python12, python, python313}, exclude: "ex-notes", has: []string{"python 3.13.0", "python313 3.13.0", "{p11} 3.11.4", "{p12} 3.12.1"}, out: []string{"winget:Ex.Notes/notes"}, warned: []string{"uncertain_match python"}},
		},
		"the program of the package got a new key, and another one has its name": {
			{here: []string{notes, python11, "chocolatey|python|python|3.12.1|{P12}=Python 3.12.1 (64-bit)"}, has: []string{"ex-notes 1.0", "python 3.12.1", "{p11} 3.11.4"}},
			{here: []string{notes, python11, "uninstall_list|{Q12}=Python 3.12.2 (64-bit)|x|3.12.2", "chocolatey|python|python|3.12.1"}, has: []string{"ex-notes 1.0", "python 3.12.1", "{p11} 3.11.4"}},
		},
		"two sizes of one program, and a package without a record": {
			{here: []string{notes, zip64, zip32}, has: []string{"7-zip 23.01", "7z32 19.00", "ex-notes 1.0"}},
			{here: []string{notes, zip64, zip32, "chocolatey|7zip|7zip|23.1"}, has: []string{"7-zip 23.1", "7z32 19.00", "ex-notes 1.0"}},
		},
		"a left-out program with a name of two words, and its package has no record": {
			{here: []string{notes, "uninstall_list|epic=Epic Launcher|x|1.0"}, exclude: "epic", has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:epic"}},
			{here: []string{notes, "chocolatey|epiclauncher|epiclauncher|1.0"}, has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:epic"}, warned: []string{"uncertain_match_left_out epiclauncher"}},
		},
		"the package of such a program is left out": {
			{here: []string{notes, "chocolatey|epiclauncher|epiclauncher|1.0"}, exclude: "epiclauncher", has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:epiclauncher"}},
			{here: []string{notes, "uninstall_list|epic=Epic Launcher|x|1.0"}, has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:epiclauncher"}, warned: []string{"uncertain_match_left_out epic"}},
		},
		// Only the person says here that the saved entry is the package.
		"one command takes a package in and leaves it out": {
			{here: []string{notes, listed11}, has: []string{"ex-notes 1.0", "snake11 3.11.4"}},
			{here: []string{notes, listed11, snake12, "blind|winget"}, only: "snake-3-12", exclude: "winget:Snake.3.12", has: []string{"ex-notes 1.0", "snake11 3.11.4"},
				out: []string{"winget:Snake.3.12"}, unread: []string{"uninstall_list:snake12"}, warned: with(noDetails, "uncertain_match Snake.3.12")},
		},
		"nobody is named, and the package of Chocolatey has only the name of the saved program": {
			{here: []string{notes, own}, has: []string{"ex-notes 1.0", "own 1.0"}},
			{here: []string{notes, own, named}, exclude: "ex-notes", has: []string{"own 1.0"}, out: []string{"winget:Ex.Notes/notes"}},
		},
		// The uninstall entry of the saved package is still there, so its key did not change.
		"the package of the save is gone, and another manager has its entry": {
			{here: []string{notes, snake12, "chocolatey|snake|snake|3.12.1|snake12=Snake 3.12.1"}, has: []string{"ex-notes 1.0", "snake 3.12.1", "snake-3-12 3.12.1"}},
			{here: []string{notes, "chocolatey|snake|snake|3.12.1|snake12=Snake 3.12.1", listed11}, exclude: "snake11", has: []string{"ex-notes 1.0", "snake 3.12.1", "snake-3-12 3.12.1"}, out: []string{"uninstall_list:snake11"}},
			{here: []string{notes, "chocolatey|snake|snake|3.12.1|snake12=Snake 3.12.1", listed11}, has: []string{"ex-notes 1.0", "snake 3.12.1", "snake-3-12 3.12.1"}, out: []string{"uninstall_list:snake11"}},
		},
		// The failed list does not have the entry that the package brought, and another program has its name.
		"the list fails, and the package has only the name of a saved program": {
			{here: []string{notes, "chocolatey|tool|tool|1.0|tool2=Tool Helper", "uninstall_list|tool=Tool@Another|Tool|1.0"}, has: []string{"ex-notes 1.0", "tool 1.0", "tool-winget 1.0"}, warned: []string{"possible_duplicate"}},
			{here: []string{notes, "chocolatey|tool|tool|1.0|tool2=Tool Helper", "uninstall_list|tool=Tool@Another|Tool|1.0", "unlisted|tool2", "uninstall_list!"}, has: []string{"ex-notes 1.0", "tool 1.0", "tool-winget 1.0"}, warned: []string{"capture_source_unavailable"}},
		},
		// Each entry of the package is an app of the save until the package itself comes into it.
		"the entries of one package stay while Winget fails": {
			{here: []string{notes, "chocolatey|tool|tool|1.0|tool2=Tool Helper,tool", "chocolatey!"}, has: []string{"ex-notes 1.0", "tool 1.0", "tool2 1.0"}, warned: []string{"capture_source_unavailable"}},
			{here: []string{notes, "chocolatey|tool|tool|1.0|tool2=Tool Helper,tool", "winget!"}, has: []string{"ex-notes 1.0", "tool 1.0", "tool2 1.0"}, warned: []string{"winget_source_unavailable", warningUnowned}},
			{here: []string{notes, "chocolatey|tool|tool|1.0|tool2=Tool Helper,tool", "winget!"}, exclude: "tool2", has: []string{"ex-notes 1.0", "tool 1.0"}, out: []string{"uninstall_list:tool2"}, warned: []string{"winget_source_unavailable", warningUnowned}},
			{here: []string{notes, "chocolatey|tool|tool|1.0|tool2=Tool Helper,tool"}, has: []string{"ex-notes 1.0", "tool 1.0"}, out: []string{"uninstall_list:tool2"}},
		},
		// Nobody read the uninstall entry when the person left out the one package.
		"the package of another manager has the entry of the left-out one": {
			{here: []string{notes}, has: []string{"ex-notes 1.0"}},
			{here: []string{notes, choco, "blind|chocolatey"}, exclude: "chocolatey:tool", has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:tool"}, unread: []string{"uninstall_list:tool"}, warned: []string{warningUnowned}},
			{here: []string{notes, tool, choco}, has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:tool + winget:Ex.Tool/tool", "winget:Ex.Tool/tool"}},
		},
		"the same, and its entry was read": {
			{here: []string{notes}, has: []string{"ex-notes 1.0"}},
			{here: []string{notes, choco}, exclude: "chocolatey:tool", has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:tool"}},
			{here: []string{notes, tool, choco}, has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:tool + winget:Ex.Tool/tool", "winget:Ex.Tool/tool"}},
		},
		"both are named": {
			{here: []string{notes, listed11}, has: []string{"ex-notes 1.0", "snake11 3.11.4"}},
			{here: []string{notes, listed11, snake12, "blind|winget"}, exclude: "snake11,winget:Snake.3.12", has: []string{"ex-notes 1.0"},
				out: []string{"uninstall_list:snake11", "winget:Snake.3.12"}, unread: []string{"uninstall_list:snake12"}, warned: noDetails},
			{here: []string{notes, listed11, snake12}, has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:snake11", "winget:Snake.3.12/snake12"}},
		},
		"without details, the entry of a saved package is named by its key": {
			{here: []string{notes, tool}, has: []string{"ex-notes 1.0", "ex-tool 1.0"}},
			{here: []string{notes, tool, "blind|winget"}, exclude: "uninstall_list:tool", has: []string{"ex-notes 1.0"},
				out: []string{"uninstall_list:tool", "winget:Ex.Tool/tool"}, warned: []string{warningNoDetails, "excluded_same_app_left_out Ex.Tool"}},
			{here: []string{notes, tool}, has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Tool/tool + uninstall_list:tool"}},
		},
		"Winget fails, and the package of Chocolatey has the entry of the saved one": {
			{here: []string{notes, tool}, has: []string{"ex-notes 1.0", "ex-tool 1.0"}},
			{here: []string{notes, tool, choco, "winget!"}, exclude: "chocolatey:tool", has: []string{"ex-notes 1.0"},
				out: []string{"chocolatey:tool", "winget:Ex.Tool/tool"}, warned: []string{"winget_source_unavailable", warningUnowned, "excluded_same_app_left_out Ex.Tool"}},
			{here: []string{notes, tool, choco}, has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:tool", "winget:Ex.Tool/tool"}},
		},
		"the same, and Winget answers": {
			{here: []string{notes, tool}, has: []string{"ex-notes 1.0", "ex-tool 1.0"}},
			{here: []string{notes, tool, choco}, exclude: "chocolatey:tool", has: []string{"ex-notes 1.0", "ex-tool 1.0"}, out: []string{"chocolatey:tool"}},
			{here: []string{notes, tool, choco}, has: []string{"ex-notes 1.0", "ex-tool 1.0"}, out: []string{"chocolatey:tool"}},
		},
		"the save has the entry, and a package owns it now": {
			{here: []string{notes, listed11}, has: []string{"ex-notes 1.0", "snake11 3.11.4"}},
			{here: []string{notes, snake11}, exclude: "winget:Snake.3.11", has: []string{"ex-notes 1.0"}, out: []string{"winget:Snake.3.11/snake11 + uninstall_list:snake11"}, warned: []string{"excluded_same_app_left_out snake11"}},
			{here: []string{notes, snake11}, has: []string{"ex-notes 1.0"}, out: []string{"winget:Snake.3.11/snake11 + uninstall_list:snake11"}},
		},
		"the save has both entries of a package": {
			{here: []string{notes, "uninstall_list|k1|Paint|1.0", "uninstall_list|k2|Paint Help|1.0"}, has: []string{"ex-notes 1.0", "k1 1.0", "k2 1.0"}},
			{here: []string{notes, "winget|Ex.Paint|Paint|1.0|k1=Paint,k2=Paint Help"}, exclude: "k2", has: []string{"ex-notes 1.0"},
				out: []string{"winget:Ex.Paint + uninstall_list:k1 + uninstall_list:k2"}, warned: []string{"excluded_same_app_left_out k1"}},
		},
		// The comparison takes the only entry with the same maker and name for the next version, once the old
		// one is gone. An update without --exclude does the same.
		"the entry has a new key": {
			{here: []string{notes, "uninstall_list|timer_1|Timer 1.0|1.0"}, has: []string{"ex-notes 1.0", "timer_1 1.0"}},
			{here: []string{notes, "uninstall_list|timer_2|Timer 2.0|2.0"}, exclude: "timer_2", has: []string{"ex-notes 1.0"},
				out: []string{"uninstall_list:timer_2 + uninstall_list:timer_1"}, warned: []string{"excluded_same_app_left_out timer_1"}},
		},
		"the other one is installed too, so it is no new key": {
			{here: []string{notes, "uninstall_list|timer_1|Timer 1.0|1.0"}, has: []string{"ex-notes 1.0", "timer_1 1.0"}},
			{here: []string{notes, "uninstall_list|timer_1|Timer 1.0|1.0", "uninstall_list|timer_2|Timer 2.0|2.0"}, exclude: "timer_2", has: []string{"ex-notes 1.0", "timer_1 1.0"}, out: []string{"uninstall_list:timer_2"}},
			{here: []string{notes, "uninstall_list|timer_1|Timer 1.0|1.0", "uninstall_list|timer_2|Timer 2.0|2.0"}, has: []string{"ex-notes 1.0", "timer_1 1.0"}, out: []string{"uninstall_list:timer_2"}},
		},
		"--only takes another app, and --exclude names one that is like a saved one": {
			{here: []string{notes, listed11}, has: []string{"ex-notes 1.0", "snake11 3.11.4"}},
			{here: []string{notes, tool, listed11, snake12, "blind|winget"}, only: "ex-tool", exclude: "winget:Snake.3.12", has: []string{"ex-notes 1.0", "ex-tool 1.0", "snake11 3.11.4"},
				out: []string{"winget:Snake.3.12"}, unread: []string{"uninstall_list:snake12"}, warned: with(noDetails, "uncertain_match Snake.3.12")},
			{here: []string{notes, tool, listed11, snake12}, has: []string{"ex-notes 1.0", "ex-tool 1.0", "snake11 3.11.4"}, out: []string{"winget:Snake.3.12/snake12"}},
		},
		"only Winget is asked": {
			{here: []string{notes, listed11}, has: []string{"ex-notes 1.0", "snake11 3.11.4"}},
			{here: []string{notes, listed11, snake12, "blind|winget"}, drivers: []string{"winget"}, exclude: "winget:Snake.3.12", has: []string{"ex-notes 1.0", "snake11 3.11.4"},
				out: []string{"winget:Snake.3.12"}, unread: []string{"uninstall_list:snake12"}, warned: with(noDetails, "uncertain_match Snake.3.12")},
			{here: []string{notes, listed11, snake12}, has: []string{"ex-notes 1.0", "snake11 3.11.4"}, out: []string{"winget:Snake.3.12/snake12"}},
		},
		// Winget's package is in the save, and the person left out the one of Chocolatey. That is no choice
		// about the package that stays.
		"the other package with the same entries stays out without a word": {
			{here: []string{notes, tool, "chocolatey|tool|tool|1.0|tool=Tool,tool-help=Tool Help"}, exclude: "chocolatey:tool", has: []string{"ex-notes 1.0", "ex-tool 1.0"}, out: []string{"chocolatey:tool + uninstall_list:tool + uninstall_list:tool-help"}},
			{here: []string{notes, tool, "chocolatey|tool|tool|1.0|tool=Tool,tool-help=Tool Help"}, has: []string{"ex-notes 1.0", "ex-tool 1.0"}, out: []string{"chocolatey:tool + uninstall_list:tool + uninstall_list:tool-help"}},
			{here: []string{notes, tool, "chocolatey|tool|tool|1.0|tool=Tool,tool-help=Tool Help"}, has: []string{"ex-notes 1.0", "ex-tool 1.0"}, out: []string{"chocolatey:tool + uninstall_list:tool + uninstall_list:tool-help"}},
		},
		// The two only share a name. What the person then says of the package is nothing about the program.
		"a package comes with the name of a saved program, and leaves again": {
			{here: []string{notes, python11}, has: []string{"ex-notes 1.0", "{p11} 3.11.4"}},
			{here: []string{notes, python11, python, python313}, has: []string{"ex-notes 1.0", "python 3.13.0", "python313 3.13.0", "{p11} 3.11.4"}, warned: []string{"uncertain_match python"}},
			{here: []string{notes, python11, python, python313}, exclude: "chocolatey:python", has: []string{"ex-notes 1.0", "python313 3.13.0", "{p11} 3.11.4"}, out: []string{"chocolatey:python"}},
			{here: []string{notes, python11}, has: []string{"ex-notes 1.0", "python313 3.13.0", "{p11} 3.11.4"}, out: []string{"chocolatey:python"}},
		},
		"the same, and the program has a package of its own that Winget no longer lists": {
			{here: []string{notes, "winget|Python.Python.3.12|Python 3.12|3.12.1|{P12}=Python 3.12.1 (64-bit)"}, has: []string{"ex-notes 1.0", "python-python-3-12 3.12.1"}},
			{here: []string{notes, python12}, has: []string{"ex-notes 1.0", "python-python-3-12 3.12.1"}},
			{here: []string{notes, python12, python, python313}, has: []string{"ex-notes 1.0", "python 3.13.0", "python-python-3-12 3.12.1", "python313 3.13.0"}, warned: []string{"uncertain_match python"}},
			{here: []string{notes, python12, python, python313}, has: []string{"ex-notes 1.0", "python 3.13.0", "python-python-3-12 3.12.1", "python313 3.13.0"}},
		},
		// Winget still has the package and does not say which entry is its own. The save knows it.
		"Winget gives no details, and a package of Chocolatey has the name of one that the save has": {
			{here: []string{notes, winPython, python, python313}, has: []string{"ex-notes 1.0", "python 3.13.0", "python-python-3-12 3.12.1", "python313 3.13.0"}},
			{here: []string{notes, winPython, python, python313, "blind|winget"}, has: []string{"ex-notes 1.0", "python 3.13.0", "python-python-3-12 3.12.1", "python313 3.13.0"}, warned: []string{warningNoDetails}},
			{here: []string{notes, winPython, python, python313, "blind|winget"}, exclude: "uninstall_list:{P12}", has: []string{"ex-notes 1.0", "python 3.13.0", "python313 3.13.0"},
				out: []string{"winget:Python.Python.3.12/{P12}"}, warned: []string{warningNoDetails, "excluded_same_app_left_out Python.Python.3.12"}},
			{here: []string{notes, winPython, python, python313}, has: []string{"ex-notes 1.0", "python 3.13.0", "python313 3.13.0"}, out: []string{"winget:Python.Python.3.12/{P12} + uninstall_list:{P12}"}},
		},
		"the same, and the package of Chocolatey is new": {
			{here: []string{notes, winPython}, has: []string{"ex-notes 1.0", "python-python-3-12 3.12.1"}},
			{here: []string{notes, winPython, python, python313, "blind|winget"}, has: []string{"ex-notes 1.0", "python 3.13.0", "python-python-3-12 3.12.1", "python313 3.13.0"}, warned: []string{warningNoDetails}},
		},
		// The name and the version are the same, so it goes on as the package. It is a guess all the same, so
		// the package does not get the key.
		"a package has the name and the version of the one saved program": {
			{here: []string{notes, own}, has: []string{"ex-notes 1.0", "own 1.0"}},
			{here: []string{notes, own, named}, has: []string{"ex-notes 1.0", "own 1.0"}},
			{here: []string{notes, own, named}, exclude: "chocolatey:tool", has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:tool"}},
		},
		// The save has no key for the package of Chocolatey. So the one of Winget is no app that the save knows,
		// and it can be the saved app with a like name that is no longer here. Each update says so.
		"a program goes on as a package, and another package with its entry is like a saved app that is gone": {
			{here: []string{notes, "winget|Ex.Shelf|Shelf|3.0", "uninstall_list|extra|Shelf Extra Tools|2.0"}, has: []string{"ex-notes 1.0", "ex-shelf 3.0", "extra 2.0"}},
			{here: []string{notes, "uninstall_list|extra|Shelf Extra Tools|2.0", "chocolatey|shelfextratools|shelfextratools|2.0"}, has: []string{"ex-notes 1.0", "ex-shelf 3.0", "extra 2.0"}},
			{here: []string{notes, "winget|Ex.Extra|Shelf Extra Tools|2.0|extra=Shelf Extra Tools", "chocolatey|shelfextratools|shelfextratools|2.0"}, has: []string{"ex-notes 1.0", "ex-shelf 3.0", "extra 2.0"}, warned: []string{"uncertain_match Ex.Extra"}},
			{here: []string{notes, "winget|Ex.Extra|Shelf Extra Tools|2.0|extra=Shelf Extra Tools", "chocolatey|shelfextratools|shelfextratools|2.0"}, has: []string{"ex-notes 1.0", "ex-shelf 3.0", "extra 2.0"}, warned: []string{"uncertain_match Ex.Extra"}},
			{here: []string{notes, "winget|Ex.Extra|Shelf Extra Tools|2.0|extra=Shelf Extra Tools", "chocolatey|shelfextratools|shelfextratools|2.0"}, exclude: "winget:Ex.Extra", has: []string{"ex-notes 1.0", "ex-shelf 3.0", "extra 2.0"}, out: []string{"winget:Ex.Extra/extra"}, warned: []string{"uncertain_match Ex.Extra"}},
			{here: []string{notes, "winget|Ex.Extra|Shelf Extra Tools|2.0|extra=Shelf Extra Tools", "chocolatey|shelfextratools|shelfextratools|2.0"}, has: []string{"ex-notes 1.0", "ex-shelf 3.0", "extra 2.0"}, out: []string{"winget:Ex.Extra/extra"}},
		},
		// Chocolatey writes no record of an entry that did not change. The save still knows it.
		"a package is left out, and then its record names no entry": {
			{here: []string{notes, editor}, has: []string{"editor-install 1.90", "ex-notes 1.0"}},
			{here: []string{notes, editor}, exclude: "chocolatey:editor.install", has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:editor.install/{EA}_is1 + uninstall_list:{EA}_is1"}},
			{here: []string{notes, code, noRecord}, has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:editor.install/{EA}_is1 + uninstall_list:{EA}_is1"}},
		},
		"the record names no entry, and the package is left out in the same run": {
			{here: []string{notes, editor}, has: []string{"editor-install 1.90", "ex-notes 1.0"}},
			{here: []string{notes, code, noRecord}, exclude: "chocolatey:editor.install", has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:editor.install/{EA}_is1 + uninstall_list:{EA}_is1"}},
			{here: []string{notes, code, noRecord}, has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:editor.install/{EA}_is1 + uninstall_list:{EA}_is1"}},
		},
		"the same, by the ID in the save": {
			{here: []string{notes, editor}, has: []string{"editor-install 1.90", "ex-notes 1.0"}},
			{here: []string{notes, code, noRecord}, exclude: "editor-install", has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:editor.install/{EA}_is1 + uninstall_list:{EA}_is1"}},
			{here: []string{notes, code, noRecord}, has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:editor.install/{EA}_is1 + uninstall_list:{EA}_is1"}},
		},
		"Winget no longer connects a package with its entry, and the package is left out": {
			{here: []string{notes, "winget|Ex.Editor|Editor|1.90|{EA}_is1=Flat Code Studio"}, has: []string{"ex-editor 1.90", "ex-notes 1.0"}},
			{here: []string{notes, code, "winget|Ex.Editor|Editor|1.91"}, exclude: "winget:Ex.Editor", has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Editor/{EA}_is1 + uninstall_list:{EA}_is1"}},
			{here: []string{notes, code, "winget|Ex.Editor|Editor|1.91"}, has: []string{"ex-notes 1.0"}, out: []string{"winget:Ex.Editor/{EA}_is1 + uninstall_list:{EA}_is1"}},
		},
		"the record names no entry, and nobody is named": {
			{here: []string{notes, editor}, has: []string{"editor-install 1.90", "ex-notes 1.0"}},
			{here: []string{notes, code, noRecord}, has: []string{"editor-install 1.91", "ex-notes 1.0"}},
			{here: []string{notes, code, noRecord}, exclude: "uninstall_list:{EA}_is1", has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:editor.install/{EA}_is1 + uninstall_list:{EA}_is1"}, warned: []string{"excluded_same_app_left_out editor.install"}},
			{here: []string{notes, code, noRecord}, has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:editor.install/{EA}_is1 + uninstall_list:{EA}_is1"}},
		},
		"the same, and the entry is named at once": {
			{here: []string{notes, editor}, has: []string{"editor-install 1.90", "ex-notes 1.0"}},
			{here: []string{notes, code, noRecord}, exclude: "uninstall_list:{EA}_is1", has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:editor.install/{EA}_is1 + uninstall_list:{EA}_is1"}, warned: []string{"excluded_same_app_left_out editor.install"}},
			{here: []string{notes, code, noRecord}, has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:editor.install/{EA}_is1 + uninstall_list:{EA}_is1"}},
		},
		// The save still has the package, so the warning names it. With the ID in the save, the person means both.
		"the package is no longer here, and its entry is named": {
			{here: []string{notes, editor}, has: []string{"editor-install 1.90", "ex-notes 1.0"}},
			{here: []string{notes, code}, has: []string{"editor-install 1.91", "ex-notes 1.0"}},
			{here: []string{notes, code, "chocolatey!"}, exclude: "uninstall_list:{EA}_is1", has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:{EA}_is1"},
				warned: []string{"capture_source_unavailable", "excluded_same_app_left_out editor.install"}},
			{here: []string{notes, code}, has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:{EA}_is1"}},
			{here: []string{notes, editor}, has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:editor.install/{EA}_is1 + uninstall_list:{EA}_is1"}},
		},
		"the same, and each source answers in the first run without the package": {
			{here: []string{notes, editor}, has: []string{"editor-install 1.90", "ex-notes 1.0"}},
			{here: []string{notes, code}, exclude: "uninstall_list:{EA}_is1", has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:{EA}_is1 + chocolatey:editor.install/{EA}_is1"},
				warned: []string{"excluded_same_app_left_out editor.install"}},
		},
		"the package is no longer here, and its ID in the save is named": {
			{here: []string{notes, editor}, has: []string{"editor-install 1.90", "ex-notes 1.0"}},
			{here: []string{notes, code}, has: []string{"editor-install 1.91", "ex-notes 1.0"}},
			{here: []string{notes, code}, exclude: "editor-install", has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:{EA}_is1"}},
		},
		"the package goes and comes back over its program without a record": {
			{here: []string{notes, editor}, has: []string{"editor-install 1.90", "ex-notes 1.0"}},
			{here: []string{notes, code}, has: []string{"editor-install 1.91", "ex-notes 1.0"}},
			{here: []string{notes, code, noRecord}, exclude: "chocolatey:editor.install", has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:editor.install/{EA}_is1 + uninstall_list:{EA}_is1"}},
			{here: []string{notes, code, noRecord}, has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:editor.install/{EA}_is1 + uninstall_list:{EA}_is1"}},
		},
		"the same, and its entry is named": {
			{here: []string{notes, editor}, has: []string{"editor-install 1.90", "ex-notes 1.0"}},
			{here: []string{notes, code}, has: []string{"editor-install 1.91", "ex-notes 1.0"}},
			{here: []string{notes, code, noRecord}, exclude: "uninstall_list:{EA}_is1", has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:editor.install/{EA}_is1 + uninstall_list:{EA}_is1"}, warned: []string{"excluded_same_app_left_out editor.install"}},
			{here: []string{notes, code, noRecord}, has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:editor.install/{EA}_is1 + uninstall_list:{EA}_is1"}},
		},
		"two packages have one entry, and the save has the other one": {
			{here: []string{notes, editor}, has: []string{"editor-install 1.90", "ex-notes 1.0"}},
			{here: []string{notes, editor, "chocolatey|codestudio|codestudio|1.90|{EA}_is1=Flat Code Studio"}, exclude: "chocolatey:codestudio", has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:codestudio/{EA}_is1 + uninstall_list:{EA}_is1 + chocolatey:editor.install/{EA}_is1"}, warned: []string{"excluded_same_app_left_out editor.install"}},
		},
		// The entry has no row of its own while Winget gives no details. The save still says whose it is.
		"the record names no entry, Winget gives no details, and the entry is named": {
			{here: []string{notes, editor}, has: []string{"editor-install 1.90", "ex-notes 1.0"}},
			{here: []string{notes, code, noRecord, "blind|winget"}, exclude: "uninstall_list:{EA}_is1", has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:editor.install/{EA}_is1 + uninstall_list:{EA}_is1"}, warned: []string{warningNoDetails, "excluded_same_app_left_out editor.install"}},
			{here: []string{notes, code, noRecord}, has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:editor.install/{EA}_is1 + uninstall_list:{EA}_is1"}},
		},
		// Both packages are gone, and the program is still there. It is one installation, so both entries leave.
		"two packages of one program are gone, and the program is named": {
			{here: []string{notes, tool, choco}, has: []string{"ex-notes 1.0", "ex-tool 1.0", "tool 1.0"}, warned: []string{"possible_duplicate tool"}},
			{here: []string{notes, "uninstall_list|tool|Tool|1.0"}, exclude: "uninstall_list:tool", has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:tool", "uninstall_list:tool + winget:Ex.Tool/tool"}, warned: []string{"excluded_same_app_left_out Ex.Tool", "excluded_same_app_left_out tool"}},
			{here: []string{notes, "uninstall_list|tool|Tool|1.0"}, has: []string{"ex-notes 1.0"}, out: []string{"uninstall_list:tool + chocolatey:tool + winget:Ex.Tool/tool"}},
		},
		// The record of another package names the entry now, so the save proves nothing any more.
		"another package has the entry of the save now": {
			{here: []string{notes, editor}, has: []string{"editor-install 1.90", "ex-notes 1.0"}},
			{here: []string{notes, noRecord, "winget|Ex.Editor|Editor|1.91|{EA}_is1=Flat Code Studio"}, exclude: "winget:Ex.Editor", has: []string{"editor-install 1.91", "ex-notes 1.0"}, out: []string{"winget:Ex.Editor/{EA}_is1 + uninstall_list:{EA}_is1"}},
		},
	} {
		t.Run(name, func(t *testing.T) { runChoices(t, steps) })
	}
}

// The warning about a pair names both, and says what the person can do. The settings follow their app.
func TestTheWarningOfAPairNamesBoth(t *testing.T) {
	recordWindows(t, nil)
	module := func(name, winget, title string) *modules.Module {
		return &modules.Module{ID: "apps." + name, DisplayName: name, Matches: modules.MatchCriteria{Winget: []string{winget}, UninstallDisplayName: []string{title}}}
	}
	catalog := map[string]*modules.Module{"apps.shop": module("shop", "Ex.Shop", "^Shop$"), "apps.tools": module("tools", "Ex.Tools", "^Shop Extra Tools")}
	here := []string{"winget|Ex.Shop|Shop|1.0|shop", "uninstall_list|tools|Shop Extra Tools|2.0", "blind|winget"}
	find := func(t *testing.T, answer *CaptureResult, code string) CommandWarning {
		t.Helper()
		at := slices.IndexFunc(answer.Warnings, func(w CommandWarning) bool { return w.Code == code })
		if at < 0 {
			t.Fatalf("there is no warning %s: %+v", code, answer.Warnings)
		}
		return answer.Warnings[at]
	}
	withMockCatalog(catalog, nil, func() {
		windowsHas(here...)
		path, answer, err := capturing(t, CaptureFlags{Exclude: "uninstall_list:tools"})
		if err != nil {
			t.Fatalf("%+v", err)
		}
		pair := find(t, answer, warningUncertainMatch)
		if !strings.Contains(pair.Message, "Shop Extra Tools (tools) is left out") || !strings.Contains(pair.Message, "stays in the save") || !strings.Contains(pair.Message, "Shop (ex-shop)") ||
			!strings.HasSuffix(pair.TerminalHint, "--exclude: ex-shop") || pair.Source != "uninstall_list" || pair.Ref != "tools" {
			t.Errorf("the warning is %+v", pair)
		}
		if out := answer.LeftOutModules; len(out) != 1 || out[0].ID != "apps.tools" {
			t.Errorf("the settings that left are %+v", out)
		}

		windowsHas("winget|Ex.Shop|Shop|1.0|shop", "chocolatey|shop|shop|1.0|shop=Shop", "winget!")
		_, answer, err = capturing(t, CaptureFlags{Update: true, Manifest: path, Exclude: "chocolatey:shop"})
		if err != nil {
			t.Fatalf("%+v", err)
		}
		if w := find(t, answer, warningUncertainMatch); !strings.Contains(w.Message, "Shop (ex-shop)") { // this save has no entry of it
			t.Errorf("the warning is %+v", w)
		}
		windowsHas("winget|Ex.Shop|Shop|1.0|shop")
		if path, _, err = capturing(t, CaptureFlags{Update: true, Manifest: path}); err != nil {
			t.Fatalf("%+v", err)
		}
		windowsHas("winget|Ex.Shop|Shop|1.0|shop", "chocolatey|shop|shop|1.0|shop=Shop", "winget!")
		if _, answer, err = capturing(t, CaptureFlags{Update: true, Manifest: path, Exclude: "chocolatey:shop"}); err != nil {
			t.Fatalf("%+v", err)
		}
		if w := find(t, answer, warningExcludedSameApp); !strings.Contains(w.Message, "Shop (ex-shop) left the save too") || !strings.Contains(w.Message, "(chocolatey:shop)") || w.Ref != "Ex.Shop" {
			t.Errorf("the warning is %+v", w)
		}
	})
}

// One module can know two programs by their names. The person left out one of them by its own entry, so it
// does not become the other one, which the save has and which is not installed now.
func TestAModuleTakesNoLeftOutProgramIntoTheSave(t *testing.T) {
	recordWindows(t, nil)
	catalog := map[string]*modules.Module{"apps.studio": {ID: "apps.studio", DisplayName: "Studio", Matches: modules.MatchCriteria{UninstallDisplayName: []string{"^Studio"}},
		Capture: &modules.CaptureDef{Files: []modules.CaptureFile{{Source: "%APPDATA%\\Studio\\settings.ini", Dest: "apps/studio/settings.ini"}}}}}
	withMockCatalog(catalog, nil, func() {
		windowsHas("uninstall_list|studio1|Studio One|1.0")
		path, _, err := capturing(t, CaptureFlags{})
		if err != nil {
			t.Fatalf("%+v", err)
		}
		for _, step := range []struct{ state, exclude string }{{"blind|winget", "uninstall_list:studio2"}, {}, {}} {
			windowsHas("uninstall_list|studio2|Studio Two|2.0", step.state)
			if path, _, err = capturing(t, CaptureFlags{Update: true, Manifest: path, Exclude: step.exclude}); err != nil {
				t.Fatalf("%+v", err)
			}
			if got := savedLines(t, path); !slices.Equal(got, []string{"studio1 -: studio1 1.0"}) {
				t.Errorf("the save has %q", got)
			}
			wantLeftOut(t, path, "uninstall_list studio2 Example")
		}
	})
}

// A client shows the rows of one capture, and sends the excludeId of a row that the person unticks with a
// new one. The kept saves and a later update then say the same.
func TestAnUntickedRowLeavesAlone(t *testing.T) {
	recordWindows(t, nil)
	apps := []string{"winget|Ex.Notes|Notes|1.0|notes", "winget|Snake.3.12|Snake 3.12|3.12.1|snake12=Snake 3.12.1", "uninstall_list|snake11=Snake 3.11.4|x|3.11.4",
		"winget|Ex.Shop|Shop|1.0|shop", "uninstall_list|tools|Shop Extra Tools|2.0", "chocolatey|grep|grep|1.0|grepkey=Grep"}
	states := []string{"", "blind|winget", "unnamed|winget", "blind|chocolatey", "winget!", "chocolatey!"}
	titles := map[string]string{"uninstall_list:snake11": "Snake 3.11.4", "uninstall_list:snake12": "Snake 3.12.1", "uninstall_list:notes": "Notes",
		"uninstall_list:shop": "Shop", "uninstall_list:tools": "Shop Extra Tools", "uninstall_list:grepkey": "Grep", "uninstall_list:Base_is1": "Base Thing"}
	owners := map[string]string{"uninstall_list:snake12": "Snake.3.12", "uninstall_list:notes": "Ex.Notes", "uninstall_list:shop": "Ex.Shop", "uninstall_list:grepkey": "grep"}
	joined := 0
	refs := func(path string) (list []string) {
		for _, app := range readChoices(t, path).Apps {
			list = append(list, exactName(savedAppOf(app).capturedApp))
		}
		return list
	}
	emptyCatalog(func() {
		for _, before := range states {
			windowsHas(append(slices.Clone(apps), before)...)
			_, shown, err := capturing(t, CaptureFlags{})
			if err != nil {
				t.Fatalf("%q: %+v", before, err)
			}
			for _, row := range shown.AppsIncluded {
				if isBase(row.ID) || row.ID == "chocolatey" {
					continue
				}
				for _, now := range states { // the sources can answer in another way the second time
					windowsHas(append(slices.Clone(apps), now)...)
					all, _, err := capturing(t, CaptureFlags{})
					if err != nil {
						t.Fatalf("%q: %+v", now, err)
					}
					path, answer, err := capturing(t, CaptureFlags{Exclude: row.ExcludeID})
					if err != nil {
						if !strings.Contains(err.Message, "references ids") {
							t.Errorf("%q, then %q without %s: %+v", before, now, row.ExcludeID, err)
						}
						continue // nobody names this app now
					}
					saved := readChoices(t, path)
					said := ""
					for _, w := range answer.Warnings {
						said += w.Message
					}
					var gone []string
					for _, name := range refs(all) {
						unread := slices.ContainsFunc(saved.UnreadApps, func(p manifest.LeftOutApp) bool { return p.Source+":"+p.Ref == name })
						title := titles[name]
						unread = unread && title != "" && strings.Contains(said, title)
						if name != row.ExcludeID && !unread && !slices.Contains(refs(path), name) {
							gone = append(gone, name)
						}
					}
					if len(gone) > 0 || slices.Contains(refs(path), row.ExcludeID) {
						t.Errorf("%q, then %q without %s: %q left too, and the save has %q\n%+v", before, now, row.ExcludeID, gone, refs(path), answer.Warnings)
					}
					windowsHas(apps...)
					next, later, err := capturing(t, CaptureFlags{Update: true, Manifest: path})
					if err != nil {
						t.Fatalf("%+v", err)
					}
					for _, name := range refs(path) {
						if !slices.Contains(refs(next), name) && !strings.HasPrefix(name, "uninstall_list:") { // a package can own the entry now
							t.Errorf("%q, then %q without %s: %s left with the next update, which has %q", before, now, row.ExcludeID, name, refs(next))
						}
					}
					// The person kept the package of this entry, so the two become one app, with a warning.
					if slices.ContainsFunc(refs(path), func(name string) bool {
						return owners[row.ExcludeID] != "" && strings.HasSuffix(name, ":"+owners[row.ExcludeID])
					}) {
						joined++
						if !slices.ContainsFunc(later.Warnings, func(w CommandWarning) bool {
							return w.Code == warningLeftOutJoined && w.Ref == owners[row.ExcludeID] && strings.Contains(w.Message, titles[row.ExcludeID])
						}) {
							t.Errorf("%q, then %q without %s: the package stays, and no warning says that the choice ended: %+v", before, now, row.ExcludeID, later.Warnings)
						}
						continue
					}
					if slices.Contains(refs(next), row.ExcludeID) || !slices.ContainsFunc(readChoices(t, next).LeftOut, func(entry manifest.LeftOutApp) bool { return namesEntry(row.ExcludeID, entry) }) {
						t.Errorf("%q, then %q without %s: the next update has %q and leaves out %+v", before, now, row.ExcludeID, refs(next), readChoices(t, next).LeftOut)
					}
				}
			}
		}
	})
	if joined != 15 {
		t.Errorf("an entry left beside its package %d times", joined)
	}
}

// When the save has every app, or the person left it out, an old Winget is no reason to call the save incomplete.
func TestAnOldWingetAloneMakesNoSaveIncomplete(t *testing.T) {
	recordWindows(t, nil)
	emptyCatalog(func() {
		entry := func(key, name string) arp.Entry {
			return arp.Entry{Key: key, LocalIdentifier: "id-" + key, DisplayName: name, DisplayVersion: "1.0", Publisher: "Example"}
		}
		notes, shop, drawing := entry("notes", "Notes"), entry("shop", "Shop 1.0 (64-bit)"), entry("drawing", "Drawing")
		save := func(flags CaptureFlags, listed []arp.Entry, missing ...string) string {
			t.Helper()
			useWindows(func(source string) ([]driver.InstalledPackage, error) {
				if source != "winget" {
					return nil, nil
				}
				return []driver.InstalledPackage{{Ref: "Ex.Notes", DisplayName: "Notes", Version: "1.0"}, {Ref: "Ex.Shop", DisplayName: "Shop 1.0 (64-bit)", Version: "1.0"}}, nil
			}, listed)
			path, answer, err := capturing(t, flags)
			if err != nil {
				t.Fatal(err)
			}
			var unread, warned []string
			for _, app := range readChoices(t, path).UnreadApps {
				unread = append(unread, app.Ref)
			}
			for _, w := range answer.Warnings {
				if w.Code == warningUnowned {
					warned = append(warned, w.Message)
				}
			}
			if !slices.Equal(unread, missing) || len(warned) != len(missing) {
				t.Errorf("unreadApps = %q and the warnings are %q, want %q", unread, warned, missing)
			}
			return path
		}
		path := save(CaptureFlags{Exclude: "winget:Ex.Shop"}, []arp.Entry{notes, shop})
		save(CaptureFlags{Update: true, Manifest: path}, []arp.Entry{notes, shop})
		save(CaptureFlags{Exclude: "winget:Ex.Shop"}, []arp.Entry{notes, shop, drawing}, "drawing") // no package has this name
	})
}

// Windows can refuse to open the uninstall entry of a left-out package. Another package that has this entry
// stays out, and a warning names both.
func TestALeftOutPackageWithAClosedKeyStaysOut(t *testing.T) {
	notes, epic := "winget|Ex.Notes|Notes|1.0|notes", "chocolatey|epiclauncher|epiclauncher|1.0|epic=Epic Launcher"
	unread := []string{"uninstall_list:epic"}
	closedUninstallKeys = []string{"epic"}
	t.Cleanup(func() { closedUninstallKeys = nil })
	runChoices(t, []choiceStep{
		{here: []string{notes, epic, "unlisted|epic"}, exclude: "chocolatey:epiclauncher", has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:epiclauncher"}, unread: unread, warned: []string{"capture_app_unreadable epic"}},
		{here: []string{notes, epic, "winget|Ex.Epic|Epic Launcher|1.0|epic", "unlisted|epic"}, has: []string{"ex-notes 1.0"}, out: []string{"chocolatey:epiclauncher"}, unread: unread, warned: []string{"uncertain_match_left_out Ex.Epic", "capture_app_unreadable epic"}},
	})
}

// Another step took the app gone out of the new save. It comes back unless the person named it or it is
// certainly the same installation as the one that stands for it.
func TestWhatMayLeaveASave(t *testing.T) {
	key := func(key string) *manifest.InstallFingerprint { return &manifest.InstallFingerprint{Key: key} }
	entry := func(id string) capturedApp {
		return capturedApp{ID: id, Name: "Tool " + id, Fingerprint: key(id), SeenSource: "uninstall_list"}
	}
	from := func(id, source, ref, goos string, entries ...string) capturedApp {
		app := capturedApp{ID: id, detectedID: id, Name: "Tool", Refs: map[string]string{goos: ref}, Driver: source, Source: map[bool]string{true: source}[goos == "windows"], SeenSource: source}
		for _, entry := range entries {
			app.entries = append(app.entries, arp.Entry{Key: entry, DisplayName: "Tool"})
		}
		return app
	}
	guess := func(app capturedApp) capturedApp { app.byName = true; return app }
	tool := from("tool", "chocolatey", "tool", "windows", "k1", "k2")
	for _, test := range []struct {
		name        string
		goos        string
		gone, stays capturedApp // stays is in the save under this name before the update
		here        capturedApp // what this computer has, and nothing without an ID
		guessed     bool        // --only says that it is stays
		exclude     string
		kept        []string
		warned      []string
	}{
		{name: "one package under two names", goos: "windows", gone: from("tool2", "chocolatey", "tool", "windows"), stays: tool, kept: []string{"tool"}},
		{name: "one package under two names, on Linux", goos: "linux", gone: from("tool2", "nix", "tool", "linux"), stays: from("tool", "nix", "tool", "linux"), kept: []string{"tool"}},
		{name: "one package under two names, on a Mac", goos: "darwin", gone: from("tool2", "brew", "cask:tool", "darwin"), stays: from("tool", "brew", "cask:tool", "darwin"), kept: []string{"tool"}},
		{name: "an entry that the package names", goos: "windows", gone: entry("k2"), stays: entry("k1"), here: tool, kept: []string{"k1"}},
		{name: "an entry with the name of the package", goos: "windows", gone: entry("k2"), stays: entry("k1"), here: guess(tool), kept: []string{"k1", "k2"}, warned: []string{"uncertain_match k2"}},
		{name: "an app that is not here", goos: "windows", gone: entry("k2"), stays: entry("k1"), kept: []string{"k1", "k2"}, warned: []string{"uncertain_match k2"}},
		{name: "another package on Linux", goos: "linux", gone: from("other", "nix", "other", "linux"), stays: from("tool", "nix", "tool", "linux"), kept: []string{"tool", "other"}, warned: []string{"uncertain_match other"}},
		{name: "another package on a Mac", goos: "darwin", gone: from("other", "brew", "cask:other", "darwin"), stays: from("tool", "brew", "cask:tool", "darwin"), kept: []string{"tool", "other"}, warned: []string{"uncertain_match cask:other"}},
		{name: "both are one package, and one is named", goos: "windows", gone: entry("k2"), stays: entry("k1"), here: tool, exclude: "k1", warned: []string{"excluded_same_app_left_out k2"}},
		{name: "both have the name of a package, and one is named", goos: "windows", gone: entry("k2"), stays: entry("k1"), here: guess(tool), exclude: "k1", kept: []string{"k2"}, warned: []string{"uncertain_match k1"}},
		{name: "both are named", goos: "windows", gone: entry("k2"), stays: entry("k1"), exclude: "k1,k2"},
		{name: "the package is named, and only the person says that it is the entry", goos: "windows", stays: entry("k9"), here: tool, guessed: true, exclude: "chocolatey:tool", kept: []string{"k9"}, warned: []string{"uncertain_match tool"}},
		{name: "the package is named, and the entry is its own", goos: "windows", stays: entry("k1"), here: tool, exclude: "chocolatey:tool", warned: []string{"excluded_same_app_left_out k1"}},
		{name: "a package that another manager has now, on Linux", goos: "linux", stays: from("tool", "nix", "tool", "linux"), here: from("tool", "dnf", "", "linux"), exclude: "tool"},
		{name: "a package that another manager has now, on a Mac", goos: "darwin", stays: from("tool", "nix", "tool", "darwin"), here: from("tool", "brew", "cask:tool", "darwin"), exclude: "brew:cask:tool"},
	} {
		t.Run(test.name, func(t *testing.T) {
			goos := captureGOOSFn
			t.Cleanup(func() { captureGOOSFn = goos })
			captureGOOSFn = func() string { return test.goos }
			u := &saveUpdate{flags: &CaptureFlags{}, twice: map[string]string{}, guessed: map[int]bool{}}
			var row *computerApp
			if test.here.ID != "" {
				row = &computerApp{foundApp: foundApp{capturedApp: test.here}, identity: identityOf(test.here, nil)}
			}
			add := func(app capturedApp) {
				u.saved = append(u.saved, savedApp{capturedApp: app, position: len(u.saved)})
				u.identities, u.here = append(u.identities, identityOf(app, nil)), append(u.here, row)
			}
			add(test.stays)
			u.guessed[0] = test.guessed
			if test.gone.ID != "" {
				add(test.gone)
				u.twice[test.gone.ID] = test.stays.ID
			}
			joined := test.stays
			if row != nil && test.gone.ID == "" { // the update gives the entry the package of now
				joined = test.here
				joined.ID = test.stays.ID
			}
			saved := []capturedApp{joined}
			leaving := &excludedApps{names: map[string]bool{}, saved: map[string]string{}, sure: map[string]bool{}}
			if test.exclude == "" {
				leaving = nil
			} else {
				for _, id := range strings.Split(test.exclude, ",") {
					title := leaving.named(id, []capturedApp{test.here})
					if joined.ID == id || exactName(joined) == id {
						leaving.add(joined.ID, title)
					}
				}
			}
			var kept, warned []string
			left := u.settle(saved, leaving)
			for _, app := range left {
				kept = append(kept, app.ID)
			}
			warnings := u.warnings
			if leaving != nil {
				warnings = append(warnings, leaving.warnings(saved, left, u)...)
			}
			for _, w := range warnings {
				warned = append(warned, w.Code+" "+w.Ref)
			}
			if !slices.Equal(kept, test.kept) || !slices.Equal(warned, test.warned) {
				t.Errorf("the save has %q, want %q\n warned %q, want %q", kept, test.kept, warned, test.warned)
			}
		})
	}
}

// The answer gives one ID for each app to leave out. On Linux it names the package that is here, and the save
// names the one that a setup installs.
func TestOnlyTheNamedAppLeavesOnLinux(t *testing.T) {
	found := func(source, ref string) []discovery.Evidence {
		return []discovery.Evidence{{Source: source, Kind: discovery.EvidencePackage, Ref: ref, Version: "1.0"}}
	}
	seenLinux(t, []string{"dnf"}, map[string][]discovery.Evidence{
		"git": found("rpm", "git"), "google-chrome": found("rpm", "google-chrome-stable"), "firefox": found("flatpak", "org.mozilla.firefox"), "fd": found("nix-user-profile", seenPin+"fd"),
	})
	path, answer, err := capturing(t, CaptureFlags{})
	if err != nil {
		t.Fatal(err)
	}
	ids := func(path string) (ids []string) {
		for _, app := range readChoices(t, path).Apps {
			ids = append(ids, app.ID)
		}
		return ids
	}
	for _, app := range answer.AppsIncluded {
		for _, id := range []string{app.ManifestID, app.ExcludeID} {
			next, answer, err := capturing(t, CaptureFlags{Update: true, Manifest: path, Exclude: id})
			if err != nil {
				t.Fatalf("--exclude %s: %+v", id, err)
			}
			want := slices.DeleteFunc(ids(path), func(other string) bool { return other == app.ManifestID })
			if has := ids(next); !slices.Equal(has, want) {
				t.Errorf("--exclude %s: the save has %q, want %q", id, has, want)
			}
			for _, w := range answer.Warnings {
				if w.Code == warningExcludedSameApp || w.Code == warningUncertainMatch {
					t.Errorf("--exclude %s: %s", id, w.Message)
				}
			}
		}
	}
}

// leaveProgram is one program of the model below. Programs of one family have names that are like each other.
type leaveProgram struct {
	here            bool
	winget, choco   bool
	guessed         bool // the record of Chocolatey names no entry, and the program has the name of the package
	family          bool // Chocolatey has a package that only has the name of the family, as python and Python 3.11
	version, key, n int  // of a key: the number of the installation, and how many entries it has
}

type leaveComputer [8]leaveProgram

func (c leaveComputer) lines(state string) []string {
	lines := []string{state}
	for i, p := range c {
		family := []string{"Alpha", "Beta"}[i/4]
		if name := strings.ToLower(family); p.family && i%4 == 0 {
			lines = append(lines, fmt.Sprintf("chocolatey|%s|%s|9.0", name, name))
		}
		if !p.here {
			continue
		}
		version := []string{"3.11." + fmt.Sprint(p.version), "3.12." + fmt.Sprint(p.version), "7." + fmt.Sprint(p.version), "2." + fmt.Sprint(p.version)}[i%4]
		title := []string{family + " " + version, family + " " + version, family + " Tools", family}[i%4]
		short := []string{family + " 3.11", family + " 3.12", family + " Tools", family}[i%4]
		if p.guessed {
			title, short = fmt.Sprintf("P%d %s", i, version), fmt.Sprintf("P%d", i)
		}
		var entries []string
		for n := range p.n {
			entries = append(entries, fmt.Sprintf("p%dk%dn%d=%s", i, p.key, n, title+strings.Repeat(" Help", n)))
		}
		list := strings.Join(entries, ",")
		if p.winget {
			lines = append(lines, fmt.Sprintf("winget|Ex.P%d|%s|%s|%s", i, short, version, list))
		}
		if p.choco {
			if p.guessed {
				list = ""
			}
			lines = append(lines, fmt.Sprintf("chocolatey|p%d|p%d|%s|%s", i, i, version, list))
		}
		for _, entry := range entries {
			lines = append(lines, "uninstall_list|"+entry+"|x|"+version)
		}
	}
	return lines
}

func randomProgram(r *rand.Rand) leaveProgram {
	return leaveProgram{here: r.IntN(4) > 0, winget: r.IntN(3) == 0, choco: r.IntN(4) == 0, guessed: r.IntN(4) == 0, family: r.IntN(4) == 0, version: 1, key: r.IntN(1000), n: 1 + r.IntN(4)/3}
}

// unsaid gives the apps of the save was that is, the next one, does not have, although nobody named them, no
// warning names them, and no package of the same installation came in for them.
func (c leaveComputer) unsaid(was, is *manifest.Manifest, ids []string, warnings []CommandWarning) (lost []string) {
	for _, app := range was.Apps {
		own, i := savedAppOf(app).capturedApp, leaveNumber(refOf(app))
		if slices.Contains(ids, app.ID) || slices.Contains(ids, exactName(own)) ||
			slices.ContainsFunc(is.Apps, func(other manifest.App) bool {
				its := savedAppOf(other).capturedApp
				if other.ID == app.ID || samePackage(own, its) {
					return true
				}
				if i < 0 || !c[i].here || app.Fingerprint == nil || !strings.HasPrefix(app.Fingerprint.Key, fmt.Sprintf("p%dk%dn", i, c[i].key)) {
					return false
				}
				from := installPlace(its)
				return from.key() == place{"winget", fmt.Sprintf("Ex.P%d", i)}.key() || !c[i].guessed && from.key() == place{"chocolatey", fmt.Sprintf("p%d", i)}.key()
			}) ||
			slices.ContainsFunc(warnings, func(w CommandWarning) bool {
				return w.Code == warningExcludedSameApp && w.Ref == refOf(app)
			}) {
			continue
		}
		lost = append(lost, fmt.Sprintf("%s (%s)", app.ID, exactName(own)))
	}
	return lost
}

// refOf is the name of app in the source that it came from.
func refOf(app manifest.App) string {
	_, ref, _ := strings.Cut(exactName(savedAppOf(app).capturedApp), ":")
	return ref
}

// leaveNumber reads the number of a program from the name that a source gives it.
func leaveNumber(ref string) int {
	ref = strings.ToLower(ref)
	for _, start := range []string{"ex.p", "ex-p", "p"} {
		if rest, found := strings.CutPrefix(ref, start); found && rest != "" && rest[0] >= '0' && rest[0] <= '7' {
			return int(rest[0] - '0')
		}
	}
	return -1
}

// Whatever a computer has and however its sources answer, an app leaves a save only when --exclude names
// it, when it is the same installation as a named one, or with a warning that names it. No program that
// nobody named gets into leftOut, and the next update with all sources loses nothing.
func TestNoAppLeavesWithoutAName(t *testing.T) {
	recordWindows(t, nil)
	seeds := uint64(500)
	if testing.Short() || runtime.GOOS == "windows" { // the same computers on each system, and files are slow there
		seeds = 60
	}
	states := []string{"", "", "winget!", "blind|winget", "blind|winget", "unnamed|winget", "chocolatey!", "blind|chocolatey", "uninstall_list!", "winget?"}
	kinds := map[string]int{}
	emptyCatalog(func() {
		for seed := range seeds {
			r := rand.New(rand.NewPCG(seed, 29))
			var here leaveComputer
			for i := range here {
				here[i] = randomProgram(r)
			}
			state := states[r.IntN(len(states))]
			var steps []string
			windowsHas(here.lines(state)...)
			path, _, err := capturing(t, CaptureFlags{})
			if err != nil {
				continue // Winget gave no app
			}
			for step := range 4 {
				for i := range here { // what happens on the computer before the next save
					switch p := &here[i]; r.IntN(12) {
					case 0:
						name := p.guessed
						*p = randomProgram(r)
						p.guessed = name // a program under another name is another one
					case 1:
						p.here = !p.here
					case 2:
						p.version, p.key = p.version+1, p.key+1000 // an update with a new key
					case 3:
						p.version++
					case 4:
						p.winget = !p.winget
					}
				}
				state = states[r.IntN(len(states))]
				windowsHas(here.lines(state)...)
				update := r.IntN(4) > 0
				plain := CaptureFlags{Update: update}
				if update {
					plain.Manifest = path
				}
				if r.IntN(6) == 0 {
					plain.Drivers = []string{[]string{"winget", "chocolatey"}[r.IntN(2)]}
				}
				// What the same capture saves without --exclude.
				reference, shown, err := capturing(t, plain)
				if err != nil {
					continue
				}
				saved := readChoices(t, reference)
				var ids []string
				for _, app := range saved.Apps {
					ids = append(ids, app.ID)
				}
				for _, app := range shown.AppsIncluded {
					ids = append(ids, app.ExcludeID)
				}
				for _, app := range saved.UnreadApps {
					ids = append(ids, app.Source+":"+app.Ref)
				}
				for i, p := range here {
					if p.here && p.winget {
						ids = append(ids, fmt.Sprintf("winget:Ex.P%d", i))
					}
					if p.here && p.choco {
						ids = append(ids, fmt.Sprintf("chocolatey:p%d", i))
					}
				}
				programNamed := func(id string) int { return leaveNumber(id[strings.Index(id, ":")+1:]) }
				ids = slices.DeleteFunc(ids, func(id string) bool { return programNamed(id) < 0 })
				if len(ids) == 0 {
					continue
				}
				r.Shuffle(len(ids), func(a, b int) { ids[a], ids[b] = ids[b], ids[a] })
				ids = ids[:1+r.IntN(min(2, len(ids)))]
				if update && r.IntN(6) == 0 {
					plain.Only = saved.Apps[r.IntN(len(saved.Apps))].ID
				}
				flags := plain
				flags.Exclude = strings.Join(ids, ",")
				next, answer, err := capturing(t, flags)
				if err != nil {
					kinds["refused"]++
					continue // no source names the app now
				}
				var was *manifest.Manifest
				if was = saved; update {
					was = readChoices(t, path)
				}
				is := readChoices(t, next)
				// comesIn gives the programs that one save left out and the next one has.
				comesIn := func(before, after *manifest.Manifest) (ids []string) {
					for _, app := range after.Apps {
						i := leaveNumber(refOf(app))
						out := func(entry manifest.LeftOutApp) bool {
							if leaveNumber(entry.Ref) != i {
								return false
							}
							if strings.HasSuffix(refOf(app), "n1") { // with another name and another key it is a program of its own
								return slices.ContainsFunc(entry.Names(), func(name manifest.LeftOutApp) bool { return name.Ref == refOf(app) || name.Key == refOf(app) })
							}
							known := slices.ContainsFunc(entry.Names(), func(name manifest.LeftOutApp) bool {
								// Chocolatey can have a name for it that no other source has.
								word, _, _ := strings.Cut(app.DisplayName, " ")
								return strings.EqualFold(name.Ref, refOf(app)) || app.Fingerprint != nil && name.Key == app.Fingerprint.Key || strings.HasPrefix(strings.ToLower(name.Name), strings.ToLower(word))
							})
							return known && !strings.HasSuffix(entry.Ref, "n1")
						}
						in := func(app manifest.App) bool { return leaveNumber(refOf(app)) == i }
						if i >= 0 && slices.ContainsFunc(before.LeftOut, out) && !slices.ContainsFunc(before.Apps, in) {
							ids = append(ids, app.ID)
						}
					}
					return ids
				}
				steps = append(steps, fmt.Sprintf("exclude %q only %q drivers %v update %t state %q\n   %s", flags.Exclude, flags.Only, flags.Drivers, update, state, strings.Join(here.lines(state)[1:], "\n   ")))
				fail := func(format string, args ...any) {
					t.Helper()
					var has, out []string
					for _, app := range is.Apps {
						has = append(has, app.ID)
					}
					for _, entry := range is.LeftOut {
						out = append(out, choiceText(entry))
					}
					t.Errorf("seed %d step %d: %s\n has %q\n leaves out %q\n warnings %+v\n steps\n  %s", seed, step, fmt.Sprintf(format, args...), has, out, answer.Warnings, strings.Join(steps, "\n  "))
				}
				named := map[int]bool{}
				for _, id := range ids {
					named[programNamed(id)] = true
				}
				for _, app := range slices.Concat(was.Apps, saved.Apps) { // an app keeps its ID when a new version gets another key
					if slices.Contains(ids, app.ID) {
						named[leaveNumber(refOf(app))] = true
					}
				}
				key := func(app manifest.App) string { return exactName(savedAppOf(app).capturedApp) }
				holds := func(save *manifest.Manifest, app manifest.App) bool {
					return slices.ContainsFunc(save.Apps, func(other manifest.App) bool { return other.ID == app.ID || key(other) == key(app) })
				}
				warnedOf := func(code, ref string) bool {
					return slices.ContainsFunc(answer.Warnings, func(w CommandWarning) bool { return w.Code == code && w.Ref == ref })
				}
				for _, app := range was.Apps {
					i := leaveNumber(refOf(app))
					if i < 0 || holds(is, app) || slices.Contains(ids, app.ID) || slices.Contains(ids, key(app)) {
						continue
					}
					ref := refOf(app)
					double := slices.ContainsFunc(is.Apps, func(other manifest.App) bool { return leaveNumber(refOf(other)) == i }) // a package has this entry now
					switch {
					case warnedOf(warningExcludedSameApp, ref):
						kinds["same app"]++
						// Its own entry is gone when the named one is another program.
						if !named[i] && app.Fingerprint != nil && slices.ContainsFunc(here.lines(""), func(line string) bool { return strings.Contains(line, "|"+app.Fingerprint.Key+"=") }) {
							fail("%s left with another program", app.ID)
						}
					case !update && slices.ContainsFunc(is.UnreadApps, func(p manifest.LeftOutApp) bool { return p.Source+":"+p.Ref == key(app) }) &&
						slices.ContainsFunc(answer.Warnings, func(w CommandWarning) bool {
							return w.Code == warningUnowned && strings.Contains(w.Message, app.DisplayName)
						}):
						kinds["not added"]++ // without details a capture with --exclude adds no entry that a package can own
					case double && !holds(saved, app):
						kinds["double"]++
					default:
						fail("%s (%s) left the save, and nothing names it", app.ID, key(app))
					}
				}
				wasOut := func(name manifest.LeftOutApp) bool {
					return slices.ContainsFunc(was.LeftOut, func(entry manifest.LeftOutApp) bool {
						return slices.ContainsFunc(entry.Names(), func(old manifest.LeftOutApp) bool { return leaveNumber(old.Ref) == leaveNumber(name.Ref) })
					})
				}
				// nextVersion says that entry is the app of the save that the person named, under a new key.
				nextVersion := func(entry manifest.LeftOutApp) bool {
					return slices.ContainsFunc(was.Apps, func(app manifest.App) bool {
						return !holds(is, app) && named[leaveNumber(refOf(app))] && app.Fingerprint != nil &&
							!strings.Contains(strings.Join(here.lines(""), " "), "|"+app.Fingerprint.Key+"=") &&
							slices.ContainsFunc(entry.Names(), func(name manifest.LeftOutApp) bool {
								return arp.Known{Name: name.Name, Version: name.Version}.Title() == arp.Known{Name: app.DisplayName, Version: app.Fingerprint.Version}.Title()
							})
					})
				}
				for _, entry := range is.LeftOut {
					i := leaveNumber(entry.Ref)
					if i < 0 || named[i] || wasOut(entry) || flags.Only != "" || nextVersion(entry) {
						continue
					}
					if !slices.ContainsFunc(was.Apps, func(app manifest.App) bool {
						return leaveNumber(refOf(app)) == i && warnedOf(warningExcludedSameApp, refOf(app))
					}) && !slices.ContainsFunc(entry.Also, func(name manifest.LeftOutApp) bool { return named[leaveNumber(name.Ref)] || wasOut(name) }) {
						fail("%s got into leftOut, and nobody named it", choiceText(entry))
					}
				}
				for _, id := range ids { // the named one is out, whatever its sources say
					source, ref, exact := strings.Cut(id, ":")
					if exact && slices.ContainsFunc(is.Apps, func(app manifest.App) bool { return key(app) == id }) {
						fail("%s is still in the save", id)
					}
					if exact && !slices.ContainsFunc(is.LeftOut, func(entry manifest.LeftOutApp) bool {
						return slices.ContainsFunc(entry.Names(), func(name manifest.LeftOutApp) bool {
							return strings.EqualFold(name.Ref, ref) && name.Source == source || source == "uninstall_list" && strings.EqualFold(name.Key, ref)
						})
					}) && !slices.ContainsFunc(answer.Warnings, func(w CommandWarning) bool { return w.Code == warningLeftOutJoined }) {
						fail("leftOut does not name %s", id)
					}
				}

				if update {
					if lost := here.unsaid(was, saved, nil, shown.Warnings); len(lost) > 0 {
						fail("a plain update lost %q without a word", lost)
					}
					if lost := here.unsaid(was, is, ids, answer.Warnings); len(lost) > 0 {
						fail("the save lost %q without a word", lost)
					}
				}
				if update && flags.Only == "" {
					if ids := comesIn(was, is); len(ids) > 0 {
						fail("%q came in, and the person had left them out", ids)
					}
				}

				windowsHas(here.lines("")...)
				healthy, later, err := capturing(t, CaptureFlags{Update: true, Manifest: next})
				if err != nil {
					t.Fatalf("seed %d: %+v", seed, err)
				}
				after := readChoices(t, healthy)
				if lost := here.unsaid(is, after, nil, later.Warnings); len(lost) > 0 {
					fail("the next update lost %q without a word", lost)
				}
				if ids := comesIn(is, after); len(ids) > 0 {
					fail("%q came in with the next update, and the person had left them out", ids)
				}
				for _, app := range is.Apps {
					i := leaveNumber(refOf(app))
					if i >= 0 && !holds(after, app) && !slices.ContainsFunc(after.Apps, func(other manifest.App) bool { return leaveNumber(refOf(other)) == i }) {
						fail("%s left with the next update", app.ID)
					}
				}
				for _, entry := range is.LeftOut {
					i := leaveNumber(entry.Ref)
					if i < 0 {
						continue
					}
					joins := slices.ContainsFunc(after.Apps, func(app manifest.App) bool {
						return leaveNumber(refOf(app)) == i && slices.ContainsFunc(later.Warnings, func(w CommandWarning) bool { return w.Code == warningLeftOutJoined && w.Ref == refOf(app) })
					})
					if !slices.ContainsFunc(after.LeftOut, func(other manifest.LeftOutApp) bool {
						return slices.ContainsFunc(other.Names(), func(name manifest.LeftOutApp) bool {
							return strings.EqualFold(name.Ref, entry.Ref) && name.Source == entry.Source
						})
					}) && !joins {
						fail("the next update lost the choice about %s: %+v", choiceText(entry), after.LeftOut)
					}
					for _, app := range after.Apps {
						if key(app) == entry.Source+":"+entry.Ref && !joins {
							fail("%s came back with the next update", choiceText(entry))
						}
					}
				}
				if t.Failed() {
					return
				}
				kinds["runs"]++
				path = next
			}
		}
	})
	for _, want := range []string{"runs", "same app", "not added", "double"} {
		if kinds[want] == 0 {
			t.Errorf("the model never had %q: %v", want, kinds)
		}
	}
	t.Log(kinds)
}
