// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows && windowsproof

package windowsproof

import (
	"crypto/rand"
	"os/exec"
	"os/user"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/schedule"
)

// otherPassword belongs to an account that lives for one test. It goes to no log. Windows asks a question
// about one with more than 14 characters.
var otherPassword = "aA1!" + rand.Text()[:10]

func TestTheTaskOfAnotherAccountStays(t *testing.T) {
	proves(t, "the daily run of another account stays exactly as it is, and Endstate says whose it is not")
	engine := installedEngine(t)
	fresh(t)

	const name = "example-other"
	if out, err := exec.Command("net", "user", name, otherPassword, "/add").CombinedOutput(); err != nil {
		t.Fatalf("Windows adds no account: %v %s", err, strings.ReplaceAll(string(out), otherPassword, "***"))
	}
	t.Cleanup(func() {
		if out, err := exec.Command("net", "user", name, "/delete").CombinedOutput(); err != nil {
			t.Errorf("the account stays: %v %s", err, out)
		}
	})
	other, err := user.Lookup(name)
	if err != nil {
		t.Fatal(err)
	}

	// Windows keeps the account as /RU has it, so the task has its name and not its ID.
	was := putTask(t, other.Uid, program(engine, schedule.RunArgs(rootOf(engine), "")...), "/RU", name, "/RP", otherPassword)
	if !strings.Contains(was, name+"</UserId>") && !strings.Contains(was, other.Uid+"</UserId>") {
		t.Fatalf("Windows did not give the task to the other account:\n%s", was)
	}
	staysUntouched(t, was, "OTHER_ACCOUNT")

	was = putTask(t, other.Uid, program(engine, schedule.RunArgs(rootOf(engine), "")...))
	t.Logf("a task for the ID of the other account, without a password:\n%s", was)
	staysUntouched(t, was, "OTHER_ACCOUNT")
}
