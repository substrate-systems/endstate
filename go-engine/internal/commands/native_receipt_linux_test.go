// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver/native"
)

// The run ID names the receipt whose packages an administrator removes. A receipt that any user can
// write must not come in through it.
func TestARunIDCannotNameAReceiptOfAnotherFolder(t *testing.T) {
	forged := filepath.Join(t.TempDir(), "receipt")
	id := "native-x" + strings.Repeat("/..", strings.Count(nativeReceipts, "/")+1) + forged
	data, err := json.Marshal(nativeResult{
		StateRunID: id, Status: "installed", Effects: []native.Effect{{NEVRA: "openssh-server", Action: "Install"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(forged+".json", data, 0o600); err != nil {
		t.Fatal(err)
	}
	if names, _, err := readNativeReceipt(id, distro.DNF); err == nil {
		t.Errorf("readNativeReceipt(%q) = %q, want it refused", id, names)
	}
}
