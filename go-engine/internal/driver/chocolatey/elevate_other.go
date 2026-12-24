// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package chocolatey

import (
	"errors"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

type windowsRights struct{}

func (windowsRights) have() bool { return false }

func (windowsRights) run(driver.UpdateWatch, string, []string) (int, error) {
	return 0, errors.ErrUnsupported
}
