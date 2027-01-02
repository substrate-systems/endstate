// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configrestore

import "github.com/Artexis10/endstate/go-engine/internal/durable"

type publicationState = durable.State

const (
	publicationNotDurable = durable.NotDurable
	publicationDurable    = durable.Durable
	publicationAmbiguous  = durable.Ambiguous
)

func publishFileNoReplace(temporary, destination string) (publicationState, error) {
	return durable.PublishNoReplace(temporary, destination)
}

func syncDurableFile(path string) error      { return durable.SyncFile(path) }
func syncDurableDirectory(path string) error { return durable.SyncDirectory(path) }
