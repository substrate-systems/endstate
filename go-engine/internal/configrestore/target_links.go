// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// rejectExistingTargetLinks verifies every existing component from the volume
// root through target. Missing suffixes are safe to materialize; links and
// reparse points are not, because lexical containment would no longer prove
// the concrete host target identity. A name of a stream is refused for the same reason.
func rejectExistingTargetLinks(target string) error {
	clean := filepath.Clean(target)
	err := safepath.RefuseStream(clean)
	if err != nil {
		return err
	}
	clean, err = safepath.CanonicalizePlatformRootAlias(clean)
	if err != nil {
		return err
	}
	chain := make([]string, 0, 8)
	for current := clean; ; current = filepath.Dir(current) {
		chain = append(chain, current)
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
	}
	for index := len(chain) - 1; index >= 0; index-- {
		current := chain[index]
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if isLinkOrReparse(info) {
			if !safepath.IsHomeAncestorLink(current) {
				return &safepath.UnsupportedPathError{Path: current, Info: info, Err: fmt.Errorf("target path component %q is a link or reparse point", current)}
			}
			if info, err = os.Stat(current); err != nil {
				return err
			}
		}
		if index > 0 && !info.IsDir() {
			return &safepath.UnsupportedPathError{Path: current, Info: info, Err: fmt.Errorf("target parent %q is not a directory", current)}
		}
	}
	return nil
}
