// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// endstate-former-targets writes catalog/former-targets.json, by which a save of an earlier
// release comes back, and the record that it comes from. Run it after a module gets, loses
// or moves a restore target. It is release tooling and no command of the engine runs it.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Artexis10/endstate/go-engine/internal/formertargets"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

func main() {
	if err := run(".."); err != nil {
		fmt.Fprintln(os.Stderr, "endstate-former-targets:", err)
		os.Exit(1)
	}
}

func run(root string) error {
	recorded, err := formertargets.ReadRecorded(root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	recorded, tags, err := formertargets.FromTags(root, recorded)
	if err != nil {
		return err
	}
	if !tags {
		if len(recorded.Releases) == 0 {
			return errors.New("run this in go-engine/ of a clone that has the tags of the releases")
		}
		fmt.Println("This clone does not have every release tag, so the record stands for them.")
	}
	former, err := modules.ReadFormerTargets(filepath.Join(root, formertargets.FormerFile))
	if err != nil {
		return err
	}
	catalog, err := modules.GetCatalog(root)
	if err != nil {
		return err
	}
	latest, err := formertargets.LatestRelease(root)
	if err != nil {
		return err
	}
	if recorded, former, err = formertargets.Derive(recorded, former, catalog, latest); err != nil {
		return err
	}
	for name, content := range formertargets.Files(recorded, former) {
		if err := safepath.AtomicWriteFile(filepath.Join(root, name), content, 0o644); err != nil {
			return err
		}
	}
	targets := 0
	for _, list := range former.Modules {
		targets += len(list)
	}
	fmt.Printf("%d former targets of %d modules, %d exceptions, from %d releases.\n", targets, len(former.Modules), len(former.Exceptions), len(recorded.Releases))
	return nil
}
