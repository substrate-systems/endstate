// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
)

// native has no events. It must still not read or change the distribution's packages
// beside another run. The empty root ends it before it asks a package manager.
func TestNativeWaitsForAnotherRun(t *testing.T) {
	if release, err := distro.New().Release(); err != nil || (release.Manager != distro.DNF && release.Manager != distro.APT) {
		t.Skip("native changes need dnf or apt")
	}
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	free := holdPackageManagers(t, ownPackageManagerLock(t))
	ended := make(chan *envelope.Error, 1)
	go func() {
		_, err := RunNative("no-such-package", "", "", true)
		ended <- err
	}()
	select {
	case err := <-ended:
		t.Fatalf("it did not wait: %+v", err)
	case <-time.After(aMoment):
	}
	free()
	select {
	case err := <-ended:
		if err == nil {
			t.Error("an unknown package gives no error")
		}
	case <-time.After(longEnough):
		t.Fatal("still waiting")
	}
}
