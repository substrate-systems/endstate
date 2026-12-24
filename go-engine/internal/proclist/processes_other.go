// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows && !linux

package proclist

import (
	"errors"
	"time"
)

// Endstate updates no app on this system.

func List() ([]Process, error) { return nil, errors.ErrUnsupported }

func Path(int) string { return "" }

func Boot() string { return "" }

func ComputerStarted() (time.Time, error) { return time.Time{}, errors.ErrUnsupported }
