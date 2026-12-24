// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windowsproof

// Package windowsproof tries Endstate on a real Windows: with its Task Scheduler, Winget, Chocolatey
// and a second account. The tests install and update apps, and they add tasks and an account. So they
// need a build tag, and they refuse every computer that is not a new one of GitHub.
//
// The workflow cross-os-transfer.yml starts them by hand. docs/testing/windows-updates.md says what
// they prove.
package windowsproof

import (
	"fmt"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		fmt.Fprintln(os.Stderr, "These tests install apps and change the Task Scheduler. They run only on a computer that GitHub throws away afterwards.")
		os.Exit(1)
	}
	os.Exit(m.Run())
}
