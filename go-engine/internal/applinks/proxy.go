// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"os"
	"slices"
)

// proxyIsSet reports a proxy that this computer names for its programs. Nothing uses it. A person behind
// one that is mandatory only learns why the connection failed.
func proxyIsSet() bool {
	return slices.ContainsFunc([]string{"HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy"}, func(name string) bool {
		return os.Getenv(name) != ""
	}) || systemProxyIsSet()
}
