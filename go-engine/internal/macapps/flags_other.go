// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !unix

package macapps

import "os"

const readFlags = os.O_RDONLY
