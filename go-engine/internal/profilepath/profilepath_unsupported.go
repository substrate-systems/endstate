// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build !linux && !darwin

package profilepath

import "errors"

var errUnsupported = errors.New("managed profile executable exposure requires Linux or macOS")

func Sync(home, profile, state string) (Result, error) {
	return Result{}, errUnsupported
}

func Inspect(home, profile, state string) (Result, error) {
	return Result{}, errUnsupported
}
