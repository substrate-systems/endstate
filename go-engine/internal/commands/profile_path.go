// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/profilepath"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/realizer/nix"
	"github.com/Artexis10/endstate/go-engine/internal/state"
)

func previousProfile(r realizer.Realizer, before realizer.Set) string {
	if _, ok := r.(*nix.Backend); ok && (before.Generation > 0 || before.Generation == 0 && len(before.Elements) == 0) {
		return strconv.Itoa(before.Generation)
	}
	return ""
}

// profileWarnings is what an apply reports about the managed commands: the
// state of their links, and a note when ~/.local/bin is not on PATH.
func profileWarnings(r realizer.Realizer, preview bool) []CommandWarning {
	warnings := profileLinkWarnings(r, preview)
	if _, ok := r.(*nix.Backend); !ok || currentValidationMode != nil {
		return warnings
	}
	// A rollback calls profileLinkWarnings alone: the note tells a person how to
	// reach commands an apply installed, and the undo may have removed them.
	if home, err := os.UserHomeDir(); err == nil && !slices.Contains(filepath.SplitList(os.Getenv("PATH")), filepath.Join(home, ".local", "bin")) {
		warnings = append(warnings, CommandWarning{Code: "user_bin_not_on_path", Message: "Add ~/.local/bin to PATH to use the managed commands."})
	}
	return warnings
}

// profileLinkWarnings syncs, or on a preview inspects, the links to the managed
// commands in ~/.local/bin and reports what stops them from working.
func profileLinkWarnings(r realizer.Realizer, preview bool) []CommandWarning {
	b, ok := r.(*nix.Backend)
	if !ok || currentValidationMode != nil {
		return nil
	}
	home, err := os.UserHomeDir()
	var result profilepath.Result
	if err == nil {
		sync := profilepath.Sync
		if preview {
			sync = profilepath.Inspect
		}
		result, err = sync(home, b.Profile, state.StateDir())
	}
	if err != nil {
		return []CommandWarning{{Code: "profile_path_unavailable", Message: "Endstate could not check or update links to the managed tools."}}
	}
	var warnings []CommandWarning
	if len(result.Conflicts) > 0 {
		warnings = append(warnings, CommandWarning{Code: "profile_path_conflict", Message: "Existing commands take precedence: " + strings.Join(result.Conflicts, ", ")})
	}
	if preview && len(result.Added)+len(result.Removed) > 0 {
		warnings = append(warnings, CommandWarning{Code: "profile_path_pending", Message: "Apply will update the command links in ~/.local/bin."})
	}
	return warnings
}
