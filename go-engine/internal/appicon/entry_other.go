//go:build !windows

// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

func installerIcons(string) []string { return nil }

func storeFolder(string) string { return "" }

func mayOpen(string) error { return errPlace }
