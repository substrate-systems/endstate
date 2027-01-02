// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import "golang.org/x/sys/windows/registry"

// systemProxyIsSet reads the proxy settings of the person, by hand or with a script.
func systemProxyIsSet() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	enabled, _, _ := key.GetIntegerValue("ProxyEnable")
	server, _, _ := key.GetStringValue("ProxyServer")
	script, _, _ := key.GetStringValue("AutoConfigURL")
	return enabled != 0 && server != "" || script != ""
}
