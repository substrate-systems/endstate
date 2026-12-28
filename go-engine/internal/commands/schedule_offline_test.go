// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands_test

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/backup"
	"github.com/Artexis10/endstate/go-engine/internal/commands"
	"github.com/Artexis10/endstate/go-engine/internal/schedule"
)

const replayCapability = "version-create-operation-replay-v1"

// scheduledQueue is one queued capture of a computer whose automatic backup
// worked before, so its backup ID is stored.
type scheduledQueue struct {
	t        *testing.T
	stateDir string
}

func newScheduledQueue(t *testing.T, pp *pushPullBackend) scheduledQueue {
	t.Helper()
	t.Cleanup(commands.ReplaceBackupStackFactoryForTest(func() *backup.Stack {
		st, _ := stackForPushPull(pp)
		return st
	}))
	stateDir := t.TempDir()
	artifact := filepath.Join(stateDir, "schedule", "pending", "capture.json")
	if err := os.MkdirAll(filepath.Dir(artifact), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(artifact, []byte("capture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := schedule.WriteConfig(schedule.ConfigPath(stateDir), &schedule.Config{
		BackupID:       "b-1",
		PendingUploads: []schedule.PendingUpload{{Artifact: artifact, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("capture")))}},
	}); err != nil {
		t.Fatal(err)
	}
	return scheduledQueue{t: t, stateDir: stateDir}
}

func (q scheduledQueue) config() *schedule.Config {
	q.t.Helper()
	cfg, err := schedule.ReadConfig(schedule.ConfigPath(q.stateDir))
	if err != nil || cfg == nil {
		q.t.Fatalf("read schedule config: %#v, %v", cfg, err)
	}
	return cfg
}

// run is one scheduled run in a new process: nothing survives the previous run
// except the files in the state directory.
func (q scheduledQueue) run(want string) {
	q.t.Helper()
	if got := commands.RunScheduleAutoPush(q.stateDir, q.config(), false, func() {}); got.Outcome != want {
		q.t.Fatalf("outcome = %q, want %q (queue %#v)", got.Outcome, want, q.config().PendingUploads)
	}
}

func (q scheduledQueue) head() schedule.PendingUpload {
	q.t.Helper()
	pending := q.config().PendingUploads
	if len(pending) != 1 {
		q.t.Fatalf("queue = %#v, want one item", pending)
	}
	return pending[0]
}

func TestScheduleOffline_TwoDaysThenOnlineMakesOneVersion(t *testing.T) {
	for name, capabilities := range map[string][]string{
		"capability absent":     nil,
		"capability advertised": {replayCapability},
	} {
		t.Run(name, func(t *testing.T) {
			pp := newPushPullBackend(t)
			pp.backupAPICapabilities = capabilities
			q := newScheduledQueue(t, pp)

			pp.goOffline()
			for day := 1; day <= 2; day++ {
				q.run("offline")
				if head := q.head(); head.LegacyCreateStarted || head.OperationID != "" || head.CreateSpool != "" {
					t.Fatalf("day %d: a run that sent nothing recorded a create: %#v", day, head)
				}
			}

			pp.goOnline()
			q.run("pushed")
			if pending := q.config().PendingUploads; len(pending) != 0 {
				t.Fatalf("queue after push = %#v", pending)
			}
			q.run("skipped")
			if pp.createResponses != 1 || pp.commits.total() != 1 {
				t.Fatalf("versions created = %d, committed = %d, want 1 and 1", pp.createResponses, pp.commits.total())
			}
		})
	}
}

func TestScheduleOffline_ServiceGoneAfterItReceivedALegacyCreateStaysUncertain(t *testing.T) {
	pp := newPushPullBackend(t)
	q := newScheduledQueue(t, pp)
	var creates atomic.Int32
	pp.createVersionFn = func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		creates.Add(1)
		pp.down.Store(true)
		panic(http.ErrAbortHandler)
	}

	q.run("offline")
	if !q.head().LegacyCreateStarted {
		t.Fatal("a create that the service received was not recorded")
	}
	pp.goOnline()
	q.run("upload_uncertain")
	q.run("upload_uncertain")
	// The client can finish when the connection closes. Wait for the handlers too.
	pp.srv.Close()
	if creates := creates.Load(); creates != 1 {
		t.Fatalf("create requests = %d, want 1", creates)
	}
}

func TestScheduleOffline_SpoolIsRetriedUnderTheSameOperationID(t *testing.T) {
	pp := newPushPullBackend(t)
	pp.backupAPICapabilities = []string{replayCapability}
	q := newScheduledQueue(t, pp)
	var operationIDs []string
	var bodies [][]byte
	pp.createVersionFn = func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, body)
		operationIDs = append(operationIDs, r.Header.Get("X-Endstate-Operation-ID"))
		if len(bodies) == 1 {
			pp.down.Store(true)
			panic(http.ErrAbortHandler)
		}
		_, _ = io.WriteString(w, `{"versionId":"v-one","alreadyCommitted":true,"uploadUrls":[]}`)
	}

	q.run("offline")
	prepared := q.head()
	if prepared.OperationID == "" || prepared.CreateSpool == "" {
		t.Fatalf("first run did not persist replay state: %#v", prepared)
	}

	pp.goOffline()
	q.run("offline")
	if head := q.head(); head != prepared {
		t.Fatalf("offline run changed the prepared create: %#v, want %#v", head, prepared)
	}

	pp.goOnline()
	q.run("pushed")
	if len(bodies) != 2 || !bytes.Equal(bodies[0], bodies[1]) || operationIDs[0] != prepared.OperationID || operationIDs[1] != prepared.OperationID {
		t.Fatalf("retry differs: %d creates, operation IDs %q, want %q", len(bodies), operationIDs, prepared.OperationID)
	}
}

func TestScheduleOffline_SpoolIsNotSentToAServiceWithoutTheCapability(t *testing.T) {
	pp := newPushPullBackend(t)
	pp.backupAPICapabilities = []string{replayCapability}
	q := newScheduledQueue(t, pp)
	creates := 0
	pp.createVersionFn = func(http.ResponseWriter, *http.Request) {
		creates++
		panic(http.ErrAbortHandler)
	}

	q.run("offline")
	prepared := q.head()
	pp.backupAPICapabilities = nil
	q.run("error")
	if head := q.head(); head != prepared || creates != 1 {
		t.Fatalf("creates = %d, queue item = %#v, want 1 and %#v", creates, head, prepared)
	}
}
