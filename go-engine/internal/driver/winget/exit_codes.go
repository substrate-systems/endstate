// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package winget

// CancelledByUser says that a permission was asked for and not given. output is what winget wrote.
func CancelledByUser(exitCode int, output string) bool { return isUserCancelled(exitCode, output) }

// BlockedByPolicy says that a rule of the organisation forbids the installation. output is what winget wrote.
func BlockedByPolicy(exitCode int, output string) bool {
	switch uint32(exitCode) {
	case 0x8A15003A, 0x8A15010F: // BLOCKED_BY_POLICY and INSTALL_BLOCKED_BY_POLICY in returnCodes.md of winget-cli
		return true
	}
	code, ok := parseInstallerExitCode(output)
	return ok && code == 1625 // ERROR_INSTALL_PACKAGE_REJECTED
}
