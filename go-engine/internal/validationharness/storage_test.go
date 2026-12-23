package validationharness

import (
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
)

// The engine keeps the folder for the records of a restore that runs. A record that is still there
// after the restore means that the restore did not finish.
func TestLegacyStoreBindingAllowsOnlyAnEmptyFolderForOpenRecords(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	binding := rebuildEvidenceBinding{Journal: "logs/restore-journal-example.json"}
	folder, file := boundaryEntry{Kind: "directory"}, boundaryEntry{Kind: "file", Size: 1}
	for name, test := range map[string]struct {
		extra boundaryTree
		valid bool
	}{
		"no folder":     {boundaryTree{}, true},
		"empty folder":  {boundaryTree{"open": folder}, true},
		"a file":        {boundaryTree{"open": file}, false},
		"folder of run": {boundaryTree{"open": folder, "open/" + id: folder}, false},
		"record of run": {boundaryTree{"open": folder, "open/" + id: folder, "open/" + id + "/000000.json": file}, false},
	} {
		t.Run(name, func(t *testing.T) {
			after := rebuildStorageSnapshot{
				storeExisted: true,
				store: boundaryTree{
					".": folder, "mutation.lock": {Kind: "file"}, "v1": folder, "v1/transactions": folder,
					"v1/legacy-members": folder, "v1/legacy-reverts": folder, "v1/legacy-revert-work": folder,
					"v1/legacy-members/" + id + ".json": file,
				},
				storeMembers: map[string]configrestore.StoreMemberInspection{id: {
					Kind: configrestore.StoreMemberLegacy, ID: id,
					LegacyJournalIdentity: binding.Journal, LegacyJournalDigest: "digest",
				}},
			}
			for path, entry := range test.extra {
				after.store[path] = entry
			}
			member, failure := validateLegacyStoreBinding(rebuildStorageSnapshot{}, after, binding)
			if test.valid && (failure != nil || member != id) {
				t.Fatalf("member %q, failure %+v", member, failure)
			}
			if !test.valid && failure == nil {
				t.Fatal("accepted")
			}
		})
	}
}
