// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package portable

import (
	"encoding/json"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/registryvalue"
)

func writeRegistry(modules.SettingTarget, string, json.RawMessage, json.RawMessage) error {
	return errConflict
}

var readPreference = registryvalue.Read
