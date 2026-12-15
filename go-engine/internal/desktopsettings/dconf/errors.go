// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package dconf

import (
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
)

// The reason vocabulary is shared by every desktop adapter and lives in
// desktopsettings; these names keep this package's callers unchanged.
type (
	Reason = desktopsettings.Reason
	Error  = desktopsettings.Error
)

const (
	ReasonRuntimeUnavailable  = desktopsettings.ReasonRuntimeUnavailable
	ReasonSchemaUnavailable   = desktopsettings.ReasonSchemaUnavailable
	ReasonProfileUnsupported  = desktopsettings.ReasonProfileUnsupported
	ReasonScopeUnproven       = desktopsettings.ReasonScopeUnproven
	ReasonDatabaseUnavailable = desktopsettings.ReasonDatabaseUnavailable
	ReasonValueUnsupported    = desktopsettings.ReasonValueUnsupported
)

func refuse(reason Reason, detail string) *Error { return desktopsettings.Refuse(reason, detail) }
