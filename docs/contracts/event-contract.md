# Endstate Event Contract v1

**Status:** Locked
**Version:** 1
**Last Updated:** 2026-10-19

## Purpose

This document defines the **immutable event contract** between the Endstate engine and GUI. Events enable real-time progress streaming and deterministic replay of completed runs.

## Event Fundamentals

### What is an Event?

An **event** is a single-line JSON object emitted by the engine to `stderr` during execution. Events are:

- **Ephemeral:** UI-only, not authoritative state
- **Ordered:** Emitted in strict chronological order
- **Immutable:** Once emitted, never modified
- **Persisted:** Written to `logs/<runId>.events.jsonl` for replay

Events do **NOT** replace the authoritative stdout JSON envelope (see `cli-json-contract.md`).

### Transport

- **Live streaming:** Events written to process `stderr` via `[Console]::Error.WriteLine()`
- **Persistence:** Events appended to `logs/<runId>.events.jsonl` (NDJSON format)
- **Activation:** Enabled via `--events jsonl` flag

### Format

Events use **NDJSON** (Newline-Delimited JSON):
- One event per line
- No pretty-printing
- UTF-8 encoding
- Blank lines ignored by consumers

## Schema v1

### Required Fields (All Events)

Every event **MUST** include:

| Field | Type | Description |
|-------|------|-------------|
| `version` | integer | Event schema version (always `1` for this contract) |
| `runId` | string | Run identifier, unique per run (e.g., `"apply-20250101-120000-123-9f3a1c2e"`) |
| `timestamp` | string | RFC3339 UTC timestamp (informational; NDJSON line order is authoritative) |
| `event` | string | Event type: `"phase"`, `"progress"`, `"item"`, `"summary"`, `"error"`, `"artifact"`, `"restore-item"`, `"backup-chunk"`, `"consent"`, `"config-resolution"`, `"config-migration"`, `"discovery-source"`, `"discovery-item"`, `"waiting"`, `"installed-app"`, `"updates"`, `"files-progress"` |

### Event Types

#### 1. Phase Event

Signals transition between engine phases.

```json
{
  "version": 1,
  "runId": "apply-20250101-120000-MACHINE",
  "timestamp": "2025-01-01T12:00:00.123Z",
  "event": "phase",
  "phase": "apply"
}
```

**Fields:**
- `phase`: `"plan"` | `"apply"` | `"config"` (Home Manager) | `"verify"` | `"capture"` | `"restore"` | `"additions"` (the extensions and tools of `--install-added`) | `"export"` | `"validate-export"` | `"backup-push"` | `"backup-pull"` | `"scan"` | `"updates"` | `"install-updates"` | `"saves"` | `"files-scan"` | `"files-copy"` | `"files-check"` | `"files-check-earlier"` | `"files-restore"` | `"files-undo"`

**Guarantees:**
- First event in stream is always a phase event
- `catalog-plan` uses the existing `plan` phase and emits one non-skipped `item` event per resolved catalog module followed by the standard summary event; it never emits install, restore, or verification events.
- Phase events are monotonic (no backward transitions)

---

#### Waiting Event

The run waits: for another run of Endstate, for the person, or for an installer. `for` says which. This is a non-breaking addition (new event type, no version bump).

**`package-managers`:** the run waits until another run of Endstate frees the package managers. [One run of the package managers at a time](cli-json-contract.md#one-run-of-the-package-managers-at-a-time) says which commands wait.

```json
{
  "version": 1,
  "runId": "verify-20250101-120000-MACHINE",
  "timestamp": "2025-01-01T12:00:00.123Z",
  "event": "waiting",
  "for": "package-managers",
  "since": "2025-01-01T11:58:00Z",
  "items": [{ "id": "Example.Paint", "driver": "winget" }]
}
```

`items` and `since` are there only when an app of `install-updates` is at work: which one, and since when. Such an installer can also run without its run. [After ten minutes](cli-json-contract.md#an-installer-that-does-not-end) the command fails.

**Guarantees:**
- A run that waits sends this event directly after its first `phase` event, and once more for each app that it then learns of. A run that does not wait does not send it. Only [`installed-app`](#installed-app-event) events can come between.
- There is no time limit, except beside an installer that does not end, and no event for the end of the wait. The next event of the run that is no `installed-app` shows that the wait is over. In `apply`, `rebuild`, `restore` and `rollback --confirm` this can be the `phase` event from before the wait once more: the run looks whether somebody still reads its events before it changes something.
- Until then the run changed nothing, so a client can end its process.
- `rollback` (except before [an uninstaller](#2-item-event)), `scan` (except its `installed-app` events), `saves keep`, `saves refresh` and `saves undo` send no other events. When one waits, it sends `phase` with `restore`, `scan` or `saves`, and then this event. `updates` sends its [`updates` events](#updates-event) after the wait. After the wait, only `rollback --confirm` sends its `phase` event once more. No summary follows.

`install-updates` sends the event with two more meanings, while it changes the computer:

```json
{ "event": "waiting", "for": "permission", "ask": 1, "items": [{ "id": "Example.Paint", "driver": "winget" }] }
{ "event": "waiting", "for": "installer", "since": "2025-01-01T12:00:04Z", "items": [{ "id": "Example.Paint", "driver": "winget" }] }
```

- **`permission`** comes directly before the work that can open the window with the number `ask`. The window can come later, often after a download, or not at all.
- **`installer`** comes once for an app whose installer, or permission window, has been there for ten minutes. The run waits as long as it takes. The client names the app and `since`, and says that Windows can ask for permission or an installer can show a window.

Consumers MUST accept an unknown value of `for`.
- `schedule run` and `native` send no events, also when they wait.

---

#### Capture Progress Event

Capture MAY emit additive schema-v1 progress events with no invented percentage:

```json
{"version":1,"runId":"capture-...","timestamp":"2026-07-17T12:00:00Z","event":"progress","phase":"capture","stage":"inventory"}
```

`stage` is `inventory`, `settings`, or `packaging`. The applicable subset is monotonic: `inventory` precedes package-source enumeration; `settings` appears only when matched configuration collection begins; `packaging` precedes final artifact publication. The opening capture phase remains first and summary remains last. Capture package items use `status:"present"` and `reason:"detected"`.

---

#### Installed App Event

On Windows, `capture` and `scan` read the uninstall list at once and name its programs, also while they still wait and while Winget works. A client can show them until the answer is there. This is a non-breaking addition (new event type, no version bump).

```json
{"version":1,"runId":"capture-...","timestamp":"2026-12-28T12:00:00Z","event":"installed-app","name":"Example Paint","appVersion":"4.1","maker":"Example","icon":"data:image/png;base64,..."}
```

| Field | Type | Required | Description |
|---|---|---|---|
| `name` | string | Yes | The name in the uninstall list. The key of the event: a later one with the same name replaces the earlier one |
| `appVersion` | string | No | Its version there. `version` is the one of the schema, as in each event |
| `maker` | string | No | Its maker there |
| `icon` | string | No | A PNG as a data address, with the limits of `appsIncluded[].icon`. Only with `--json` |

**Guarantees:**
- The events come after the first `phase` event and before the first `item` event. With `scan`, they come after `phase` with `scan`, and before the answer. They come in the order of the names, first all without `icon`. Then an event with `icon` replaces the one of each program whose icon was read in time.
- They say what the uninstall list names, and not what the save holds. The answer can give a program another name, count it to a package of another name, or not have it, such as a part that other programs need. So after the first `item` event or the answer, whichever comes first, a client takes nothing about an app of the answer from them except an icon that its row lacks. A client can still show the programs that the answer does not have, apart from the apps, and never adds them to a count of apps. The answer has a program when a row has its name, both compared without version, brackets and architecture, or when a row has its version and a name that contains it or is contained in it. A program can still stand there beside its own row under another name, so a client never says of these programs that they are not in the save.
- They are no complete list, and their absence says nothing. An app of the Store, for example, is not among them.
- A program whose name, version or maker holds an address with a login is not among them.
- A `capture` sends none with `--portable`, `--share`, `--sanitize` or `--only`, or when `--drivers` does not name `winget`. On Linux and macOS there are none.

---

#### Updates Event

`updates` sends this event each time a package manager, or several that one command asks, has answered. A client can show its updates while the others still work. This is a non-breaking addition (new event type, no version bump).

```json
{
  "version": 1,
  "runId": "updates-...",
  "timestamp": "2026-12-28T12:00:00Z",
  "event": "updates",
  "sources": [{ "source": "winget", "status": "succeeded" }],
  "updates": [{ "source": "winget", "ref": "Example.Notes", "name": "Example Notes", "version": "2.5.0", "available": "2.6.0" }],
  "notChecked": [],
  "remaining": ["chocolatey"]
}
```

| Field | Type | Required | Description |
|---|---|---|---|
| `sources[]` | array | Yes | The package managers that just answered, as in [`sources[]` of the answer](cli-json-contract.md#command-updates), also one that failed |
| `updates[]` | array | Yes | Their rows, as in `updates[]` of the answer. `install-updates` takes them as they are |
| `notChecked[]` | array | Yes | Their rows, as in `notChecked[]` of the answer |
| `remaining[]` | array of strings | Yes | The package managers that still work, by the name in `sources[].source`. The last event has none |

**Guarantees:**
- A run sends `phase` with `updates` first, then one event for each package manager that it asks, in the order of the answers. A run that waits sends the `waiting` event between them. No summary follows.
- An event has only what is new. No package manager comes twice, and no event takes a row back.
- The answer has all of it, and replaces it. It alone names the sources that nobody asks, such as the Microsoft Store, and it has `count` and `checkedAt`.
- When another command needs the package managers, those in `remaining` come with the status `failed` and the reason `stopped`.

---

#### Linux Discovery Events

Linux discovery projections can precede the existing inventory progress stage.
Linux capture emits `discovery-source` after normalized source enumeration and
before any discovery item or fallback. Each event contains `source`, exactly one
row from `discovery.sources[]` with the same state, counts, retries, and diagnostics.

```json
{"version":1,"runId":"capture-...","timestamp":"2026-11-06T12:00:00Z","event":"discovery-source","source":{"id":"rpm-explicit","state":"failed","discovered":0,"ignored":0,"retries":1,"reason":"source_failed","message":"This application source could not be read.","diagnostic":{"code":"command_failed","exitCode":1}}}
```

Source order follows the authoritative discovery result. Failed and unavailable
source counts do not mean empty inventory. Clients show the source state and
suppress inventory count labels unless `state` is `succeeded`.

After successful reconciliation, Linux capture emits `discovery-item` for every
public row, including rows outside `--only`. The closed `kind` vocabulary is
`resolved`, `settings`, or `unresolved`. Exactly one corresponding field contains
the unchanged typed row from `discovery.resolved[]`, `discovery.settings[]`, or
`discovery.unresolved[]`, without the fields `package` and `inSave`, which a
capture adds when the save is known. Other row fields are absent. Rows follow
array order: resolved first, then settings, then unresolved.

```json
{"version":1,"runId":"capture-...","timestamp":"2026-11-06T12:00:00Z","event":"discovery-item","kind":"settings","settings":{"id":"settings.editor","displayName":"Editor settings","portability":"config_only","actions":[]}}
```

All-source failure emits available source statuses without candidate events.
Managed-profile fallback keeps these statuses and warnings in `data.discovery`.
All-failed and fallback aggregate counts describe incomplete coverage, never a
complete empty inventory. A fatal discovery error keeps the normalized discovery
object in `error.detail`.

These events report observations. They do not grant execution, claim artifact
publication, or replace the final envelope. Existing package `item`, opening
`phase`, and terminal `summary` semantics remain unchanged. Disabled events emit
nothing. Raw output, arbitrary error text, and host command paths never enter
discovery diagnostics. See `cli-json-contract.md` for diagnostic and retry semantics.

---

#### Capture Source and Store Lifecycle

Capture enumerates the WinGet community source and the Microsoft Store source by default. It asks for both at once, and asks for a source again on its own when that answer has no app of the Store or cannot stand for both. `--exclude-store-apps` opts out of Store access; `--include-store-apps` is a deprecated no-op (Store is included by default) and `--exclude-store-apps` wins when both are supplied.

- **Item `driver` for Store packages.** A Store-sourced package is still managed through WinGet, so its `item` event carries `driver:"winget"` like any other WinGet package. The `msstore` distinction is a *source*, not a driver: it is preserved in the written manifest and the capture envelope's `apps[].source` (`winget` | `msstore`), and it is threaded through plan, apply, verify, provisioning history, rollback, and uninstall so a Store app is never rerouted to the community source. Store apps dropped by `--exclude-store-apps` are not emitted as item events; they are tallied in the capture envelope's `counts.filteredStoreApps`.
- **Partial source coverage is reported honestly.** When one source fails but another yields usable inventory, capture succeeds and surfaces an envelope warning rather than silently under-reporting: `store_source_unavailable` (Store failed, community succeeded) or `winget_source_unavailable` (community failed, Store succeeded). Both sources failing is a hard `CAPTURE_FAILED`.
- **Store version pins are omitted.** Store versions are not a reliable install coordinate, so `capture --pin` omits them and emits one aggregate `store_version_unpinned` warning counting the affected packages.
- **Store display names are recovered best-effort.** `winget export` yields only the raw Store product ID (e.g. `XP89DCGQ3K6VLD`), and the names from `winget list --source msstore` can be missing when that source does not answer, leaving an entry labelled with its bare ID. When any captured Store entry has a missing or ID-equal `name`, capture makes one additional sequential `winget list --source msstore` call to recover friendly names ("PowerToys (Preview) x64") and fills the `item` event `name`, the envelope `apps[].name`, and the written manifest. This is additive and never fails the capture: when no name resolves, the raw ID is preserved, matching the general `name` semantics (absent `name` → consumers format the `id`).

These warnings are envelope-level `warnings[]` entries, not stream events; their codes, fields, and precise semantics are catalogued in `cli-json-contract.md`. This section is additive to schema v1 (no version bump): the progress, source, and warning fields are all optional and absent on engines or runs that do not produce them.

---

#### 2. Item Event

Tracks progress of individual items (apps, configs, etc.).

```json
{
  "version": 1,
  "runId": "apply-20250101-120000-MACHINE",
  "timestamp": "2025-01-01T12:00:01.456Z",
  "event": "item",
  "id": "git.install",
  "driver": "chocolatey",
  "status": "installed",
  "reason": null,
  "message": "Installed; restart required",
  "rebootRequired": true
}
```

**Fields:**
- `id` (string, required): Item identifier. For an app it is the package reference, or the app ID when the app has no package here, for example one that the person installs by hand (`driver` `"manual"`)
- `driver` (string, required for package items): Resolved stable driver/backend name (e.g., `"winget"`, `"chocolatey"`, `"brew"`, or `"nix"`)
- During verification, a captured setting set uses `driver:"config"` and its capture ID. A match emits `present`. Drift emits `failed`.
- `otherSource` (string, optional): Package items only: the source of the package when it is not the standard one of its driver, for example `"github:example/tools"`. See *Package sources* in `cli-json-contract.md`.
- `name` (string, optional): Human-readable display name (e.g., `"Visual Studio Code"`). When absent, consumers should format the `id` field for display.
- `status` (string, required): One of:
  - `"to_install"` - Preview: will be installed
  - `"to_update"` - Preview (`install-updates --dry-run`): will be updated
  - `"updating"` - `install-updates`: in progress
  - `"updated"` - `install-updates`: has its new version
  - `"removing"` - `rollback`: the uninstaller of an app's maker starts next. `message` says what it can delete. It comes before each such app of Winget, Chocolatey or a Homebrew cask, and a `phase` event with `restore` comes before the first one. When Chocolatey removes several apps in one call, the event of the first one comes before that call. The outcome is only in the answer
  - `"not_started"` - `install-updates`: the run was stopped before this app
  - `"would_revert"` - Preview (`revert --dry-run`): the item would be undone
  - `"installing"` - In progress
  - `"installed"` - Successfully installed
  - `"present"` - Already on system
  - `"skipped"` - Skipped by filter/policy
  - `"failed"` - Failed
  - `"would_configure"`, `"configuring"`, `"configured"`, `"action_required"` - Only for the Home Manager configuration of a setup, in the phase `config`: a preview would activate it, the activation runs, it is active, or Endstate did not activate it because the person has a configuration of their own
- An item with `name` `"home-manager"` is the Home Manager configuration of the setup, not an app. Its `id` is the configuration that Nix activates. The item also comes when the run leaves out the setup's own configuration and activates only selected config sets that Home Manager places. The `home-manager` row of `restoreEntries` then has `selected: false`.
- `reason` (string | null, required): Optional reason code:
  - `"external_home_manager"` - The person has a Home Manager configuration of their own, so `apply` leaves the one of the setup out. Emitted with status `action_required`; `message` names the next step
  - `"home_manager_not_evaluated"` - `apply --dry-run` would activate the Home Manager configuration that the setup brings, and did not evaluate it. Emitted with status `would_configure`; `message` says that it was not checked
  - `"already_installed"`
  - `"network_path_not_checked"` - `plan` or `apply --dry-run` did not look for this manual app, because its `verifyPath` leads to a network share. Emitted with status `skipped`
  - `"dry_run"` - The item is a preview (`revert --dry-run` emits `would_revert` with this reason)
  - `"revert_pending"` - `revert` leaves this desktop setting as the restore wrote it, because it cannot be undone now. Emitted with status `skipped`; `message` names the cause and the next step
  - `"target_kept"` - `revert` keeps this file, folder or registry target, because it became a link, holds something that Endstate cannot copy, or has no usable copy of its content before this change any more. Emitted with status `skipped`; `message` names the cause, says that the undo of this change ends here, and names the copy of the earlier content when one is left
  - `"setting_conflict"` - the undo of a restore, by `revert` or by the recovery that `apply` and `restore` begin with, keeps this desktop setting, because it changed after that restore. Emitted with status `skipped`; `message` says so. Also emitted with status `failed` for a Home Manager activation that `apply` leaves out, because it would write a setting that the recovery of the same command kept; `message` names the cause and the next step
  - `"recovery_required"` - `apply` leaves out the Home Manager activation, because it would write a target of an interrupted restore that cannot be undone yet. Emitted with status `failed`; `message` names the cause and the next step
  - `"filtered"`
  - `"filtered_runtime"`
  - `"filtered_store"`
  - `"sensitive_excluded"`
  - `"detected"`
  - `"install_failed"`
  - `"not_found"` - The source has no package with this name, so another try cannot help. For Winget it is the exit code `0x8A150014` of an installation; `message` names the ID and the source
  - `"build_failed"` - The Nix package could not be built on this system. It is left out and the other packages are installed
  - `"source_unreadable"` - Nix could not read the package source of the app. Only the apps of that source fail; `message` names the source
  - `"file_conflict"` - Another package already provides one of its files. It is left out and the other packages are installed; `message` names the other package
  - `"cancelled_by_user"` - Install aborted because the user declined/dismissed an elevation prompt (deterministic exit-code allowlist), or skipped the app in the [password window](cli-json-contract.md#password-window-on-a-mac) of a Mac
  - `"needs_administrator"` - Homebrew needed the password of an administrator of the Mac, and the right one did not come
  - `"user_denied"` - User cancelled/denied installation (heuristic, unreliable)
  - `"missing"` - App not installed (verify phase)
  - `"version_drift"` - The installed version differs from the pin. Verify emits `failed` for the [Windows apps it checks for drift](cli-json-contract.md#version-drift-on-windows). `apply --repin` emits it with `present` before it installs the pinned version, and with `failed` when another version is there afterwards
  - `"version_unknown"` - Verify found a pinned program in the Windows uninstall list and could not determine its installed version. Emitted with status `skipped` for driver `catalog`
  - `null` (no specific reason)
  - In `install-updates`, the reasons of [its rows](cli-json-contract.md#command-install-updates), for example `"app_open"`, `"installer_closed"`, `"closed_or_not_allowed"` and `"version_not_read"`. There `"cancelled_by_user"` has the status `skipped`

**Note on `cancelled_by_user` (additive, schema v1):** Distinct from `user_denied`, this reason is derived from a **documented allowlist of Windows/MSI and winget exit codes**, not heuristic text matching. It is emitted with `status="failed"` (an install did not complete) so the `failed` status vocabulary is unchanged; the reason simply lets a consumer present a calm "you cancelled this" instead of a hard error. The current (winget) allowlist is:

  | Exit code | Symbol | Where |
  |-----------|--------|-------|
  | `1602` | `ERROR_INSTALL_USEREXIT` ("User cancel installation.") | Installer exit code in winget's `Installer failed with exit code: <n>` line |
  | `1223` | `ERROR_CANCELLED` ("The operation was canceled by the user.") | Installer exit code (as above) |
  | `0x800704C7` | `HRESULT_FROM_WIN32(ERROR_CANCELLED)` — UAC declined | winget process exit code |
  | `0x8A15010C` | `APPINSTALLER_CLI_ERROR_INSTALL_CANCELLED_BY_USER` ("You cancelled the installation.") | winget process exit code |
  | `0x8A150077` | `APPINSTALLER_CLI_ERROR_AUTHENTICATION_CANCELLED_BY_USER` ("Authentication failed. User cancelled.") | winget process exit code |

  For Chocolatey the reason comes from the permission window of Windows itself (`ERROR_CANCELLED`). One answer counts for every Chocolatey package of the run.

  Exit codes outside this allowlist keep their prior classification unchanged. winget HRESULTs are documented at `microsoft/winget-cli` `doc/windows/package-manager/winget/returnCodes.md`.

**Note on `user_denied`:** Detection is heuristic and unreliable. Winget provides no standardized exit code for user cancellation. Pattern matching on output text may misclassify some user cancellations as `install_failed`. It remains the weaker fallback for cancellations **not** covered by the `cancelled_by_user` allowlist.
- `message` (string, optional): Human-readable message
- `rebootRequired` (boolean, optional): `true` when a successful package operation requires a reboot; omitted otherwise. This is a success fact, not a warning or failure.
- `checkApp` (boolean, optional): only in `install-updates`. `true` when the package manager had begun to change the app and did not end well; omitted otherwise. It is the field of the same name in the answer.
- `newVersionPresent` (boolean, optional): only in `install-updates`. `true` when the row is not `updated` and a new version is there all the same; omitted otherwise. It is the field of the same name in the answer.

**Guarantees:**
- Same `id` may appear multiple times (status transitions)
- The phase `additions` comes after the apps and the settings, and only when `--install-added` has something to install. Each item has the `id` `kind:name`, such as `npm:example-tool`, the kind in `driver` and the name in `name`. It is `installing`, then `installed` or `failed`, with the `reason` of [its row](cli-json-contract.md#what-a-person-added-to-an-app-additions) or `not_in_shop`. One that a pack of extensions already brought has no `installing`
- `install-updates --dry-run` emits one item for each app, in the order of a run, with `to_update`, `present`, `skipped` or `failed`. Its summary has the phase `install-updates`, and `success` counts `to_update` and `present`
- `install-updates` ends each app with exactly one item that has the status, reason and message of its row in the answer. `updating` comes before it only for an app whose update starts. `success` of the summary counts `updated` and `present`, and `skipped` also counts `not_started`
- Terminal statuses (`installed`, `updated`, `present`, `skipped`, `failed`, `not_started`, `configured`, `action_required`) indicate no further transitions within the same phase

---

#### 3. Summary Event

Emitted at end of each phase with aggregate counts.

```json
{
  "version": 1,
  "runId": "apply-20250101-120000-MACHINE",
  "timestamp": "2025-01-01T12:05:00.789Z",
  "event": "summary",
  "phase": "apply",
  "total": 15,
  "success": 12,
  "skipped": 2,
  "failed": 1
}
```

**Fields:**
- `phase` (string, required): Phase being summarized
- `total` (integer, required): Total items processed
- `success` (integer, required): Successfully completed
- `skipped` (integer, required): Skipped items
- `failed` (integer, required): Failed items

**Guarantees:**
- One summary event emitted per phase
- Last event in stream is always a summary event (for the final phase)
- `total = success + skipped + failed`
- In the `plan` phase, `success` counts the items already present and the items the plan will install, `skipped` counts the items left alone, and `failed` counts only the items the plan could not determine. A planned install (`to_install`) is not a failure, so `failed` in the plan summary agrees with `failed` in the final result.

---

#### 4. Error Event

Reports errors (item-level or engine-level).

```json
{
  "version": 1,
  "runId": "apply-20250101-120000-MACHINE",
  "timestamp": "2025-01-01T12:03:00.000Z",
  "event": "error",
  "scope": "item",
  "message": "Failed to install package",
  "id": "Some.Package"
}
```

**Fields:**
- `scope` (string, required): `"item"` | `"engine"`
- `message` (string, required): Error description
- `id` (string, optional): Item ID if scope is `"item"`

---

#### 5. Artifact Event

Reports generated artifacts (e.g., captured manifests).

```json
{
  "version": 1,
  "runId": "capture-20250101-120000-MACHINE",
  "timestamp": "2025-01-01T12:10:00.000Z",
  "event": "artifact",
  "phase": "capture",
  "kind": "manifest",
  "path": "C:\\manifests\\captured.jsonc"
}
```

**Fields:**
- `phase` (string, required): Always `"capture"`
- `kind` (string, required): Always `"manifest"`
- `path` (string, required): Absolute filesystem path (opaque text, consumer should not parse)

---

#### 6. Restore-Item Event

Tracks progress of individual restore actions during apply with `--EnableRestore`. This is a non-breaking addition (new event type, no version bump required per extensibility rules).

```json
{
  "version": 1,
  "runId": "apply-20250101-120000-MACHINE",
  "timestamp": "2025-01-01T12:06:00.000Z",
  "event": "restore-item",
  "id": "vscode/settings.json",
  "module": "vscode",
  "restorer": "copy",
  "source": "./payload/apps/vscode/settings.json",
  "target": "~/AppData/Roaming/Code/User/settings.json",
  "status": "restored",
  "reason": null,
  "backupPath": "C:\\endstate\\state\\backups\\20250101-120000\\...",
  "targetExisted": true,
  "message": "Settings restored"
}
```

**Fields:**
- `id` (string, required): Restore entry identifier (e.g., `"vscode/settings.json"`)
- `module` (string, required): Config module ID (e.g., `"vscode"`)
- `restorer` (string, required): Engine restorer type: `"copy"` | `"merge-json"` | `"merge-ini"` | `"append"` | `"delete-glob"` | `"registry-import"` | `"registry-set"`
- `source` (string, required): Portable source path
- `target` (string, required): System target path
- `status` (string, required): One of:
  - `"restoring"` - In progress
  - `"restored"` - The action changed the target. In a dry run, the action would change the target and nothing was changed.
  - `"skipped_up_to_date"` - The target already has the desired state, so nothing needed to change. A file that differs from the saved one only in what a rule in `secrets.withoutLogin` leaves out of a save has it too. An optional `delete-glob` action whose target directory is absent reports this status, because there is nothing to delete.
  - `"skipped_missing_source"` - An optional input is not included in the saved setup.
  - `"failed"` - The action could not complete. A required input that the saved setup does not include fails with the message "The saved setup does not include this required file."; `source` carries the path. A file that is open in another program fails with a message that names it.
- `reason` (string | null, required): Reason for skip/failure, or null. The codes are `already_up_to_date`, `source_missing`, `restore_failed`, and the additive `target_collision`: a `failed` entry that names no module met a place that another part of the setup writes, so the run did not try to write it, and the same run again ends the same way. In a dry run, `restored` has the additive code `network_path_not_checked` when the source or the target is on a network share: the dry run did not look at it.
- `backupPath` (string | null, required): Path to backup if created, or null
- `targetExisted` (boolean, required): Whether the target file existed before restore
- `message` (string, required): Plain-language message that the engine authors from the status and the run's dry-run flag. A dry run changes nothing, so its messages say what would happen and never claim a restore:

  | Status | Live run | Dry run |
  |--------|----------|---------|
  | `restoring` | `Restoring settings` | `Checking settings` |
  | `restored` | `Settings restored` | `Would restore settings` |
  | `skipped_up_to_date` | `Already up to date` | `Already up to date` |
  | `skipped_missing_source` | `Not included in the saved setup` | `Not included in the saved setup` |
  | `failed` | the item's error text | the item's error text |

  Consumers map an item by `status` and `reason`, and may show `message` as secondary text. The status vocabulary and the reason codes did not change, so this needs no version bump.
- `label` (string, optional): The authored `reason` text of the restore entry in its module or manifest, for example `"Keyboard repeat delay"`. It is not the event's `reason` code. The engine sets it for every restorer type when the entry declares a reason, on the `restoring` event and the terminal event, in a live run and a dry run. It is absent when the entry declares none. A consumer may show `label` as the item's name instead of `target`. This optional field needs no version bump.
- `captureId` (string, optional): Owning generation-aware config capture
- `configSetId` (string, optional): Owning config set
- `targetInstanceId` (string, optional): Selected target instance
- `sourceGeneration` (string, optional): Captured source generation
- `targetGeneration` (string, optional): Resolved target generation

**Guarantees:**
- Same `id` appears twice per restore action: first with `"restoring"`, then with terminal status
- Only emitted when `--EnableRestore` is active and restore entries exist
- Emitted during the `"restore"` phase (between `"apply"` and `"verify"`)

**Summary event extension:**
When `phase` is `"restore"`, the summary event may include an additional optional field:
- `backupLocation` (string | null): Root backup directory path

---

#### 7. Backup-Chunk Event

Tracks per-chunk progress of a hosted-backup push or pull (added in engine v2.3.0). Non-breaking addition (new event type, no version bump).

```json
{
  "version": 1,
  "runId": "backup-push-20260526-120000-MACHINE",
  "timestamp": "2026-05-26T12:00:01.456Z",
  "event": "backup-chunk",
  "chunkIndex": 46,
  "totalChunks": 95,
  "encryptedSize": 4194316,
  "status": "uploading",
  "current": 47,
  "total": 95
}
```

**Fields:**
- `chunkIndex` (integer, required): 0-based chunk index, or `-1` for the manifest blob
- `totalChunks` (integer, required): Count of data chunks (manifest excluded)
- `encryptedSize` (integer, required): On-the-wire size of the chunk in bytes
- `status` (string, required): One of:
  - `"uploading"` — push: chunk in flight
  - `"uploaded"` — push: chunk terminally succeeded
  - `"downloading"` — pull: chunk in flight
  - `"verified"` — pull: SHA-256 verified
  - `"decrypted"` — pull: AEAD decrypt succeeded
  - `"retrying"` — push: previous attempt failed with a retryable error; retry imminent (no pull-side retry today)
  - `"failed"` — terminal failure after exhausting retries
- `message` (string, optional): Non-fatal hint (e.g., error message before retry)
- `attempt` (integer, optional): 1-based current attempt number; present only when `status === "retrying"`
- `maxAttempts` (integer, optional): Inclusive upper bound on attempts; present only when `status === "retrying"`
- `current` (integer, optional): 1-based chunk-of-total position (mirrors `chunkIndex + 1` for data chunks; omitted for the manifest chunk)
- `total` (integer, optional): Mirrors `totalChunks` for forward-compat

**Guarantees:**
- Emitted during the `"backup-push"` and `"backup-pull"` phases (alongside existing item events for log continuity)
- Per chunk, the status sequence is `uploading → (retrying* →) uploaded` for push and `downloading → verified → decrypted` for pull
- A `retrying` event is emitted **before** the backoff sleep, so the GUI shows the retry tag during the sleep window rather than after

**Consumer notes:**
- The GUI MUST handle missing `attempt` / `maxAttempts` gracefully (treat as a generic retry indicator) so a GUI built against this event can still consume events from an older engine that doesn't yet emit them
- `current` is omitted from the manifest chunk (chunkIndex == -1); the GUI should render "manifest" rather than a chunk number

---

#### 8. Consent Event

Requests the user's consent to bootstrap one or more absent package backends, including the Nix realizer/Homebrew driver on macOS/Linux and Chocolatey on Windows. Non-breaking addition (new event type, no version bump required per extensibility rules).

One event covers the **combined** set of backends a run needs and lacks, so the GUI renders a single plain-language consent dialog. The `message` is product-neutral (it never names "Nix"/"Homebrew") to keep the backend concepts invisible; the `details` carry the exact, inspectable installer commands for anyone who looks.

```json
{
  "version": 1,
  "runId": "apply-20260606-120000-MACHINE",
  "timestamp": "2026-06-06T12:00:01.000Z",
  "event": "consent",
  "backends": ["brew", "nix"],
  "message": "Endstate needs to set up the tools it uses to install and configure your software. You may be asked for your administrator password, and a background helper and a dedicated storage area may be created. See the details for the exact commands that will run.",
  "details": [
    "/bin/bash -c \"$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh)\"",
    "curl --proto '=https' --tlsv1.2 -sSf -L https://install.determinate.systems/nix | sh -s -- install --no-confirm"
  ]
}
```

**Fields:**
- `backends` (array of string, required): Internal identifiers of the absent backends needing consent (e.g. `"brew"`, `"nix"`). Structured metadata the GUI maps back to the run — not user-facing copy.
- `message` (string, required): The plain-language, product-neutral consent ask. Names no backend product.
- `details` (array of string, optional): The exact installer commands the privileged step would run, one per backend — the inspectable "what will run" affordance. Omitted when empty. On Linux the `nix` entry is the command for this host: Fedora's own packages, the official installer, or the start of a stopped daemon. Where the engine cannot run the setup without a terminal, it is the command that the person can run.

**Guarantees:**
- At most ONE consent event per run, covering the combined set of absent needed backends (combined consent).
- Emitted only by a mutating apply stage (including `rebuild`'s apply stage), and only when a needed backend is absent and consent has not yet been given. A present/working backend never emits it; `--bootstrap-backends` installs without emitting a request; `--no-bootstrap` skips without emitting a request.
- The engine never installs a backend without explicit consent; absent a consent decision it defaults to skipping that backend's lane and continuing the run.
- On Linux, `--bootstrap-backends` without root and without a terminal starts no setup on a host that needs one. The result then has the `backend_setup_manual` warning.
- A consented setup that fails emits one `error` event with `scope: "engine"` and the tool's output, limited in length. A setup that was not authorized and a waiting system update emit none. The `backend_setup_*` warning in the result names the outcome (`cli-json-contract.md`).

**Consumer notes:**
- The GUI renders `message` as the dialog body and may reveal `details` behind a "show details" affordance; on the user's affirmative it re-invokes apply or rebuild with the existing `--bootstrap-backends` flag.
- A consumer built against an older engine that does not emit `consent` is unaffected (forward compatibility — unknown event types are ignored).

---

#### 9. Config-Resolution Event

Reports the engine's final compatibility/target decision for one captured config set after final target detection and before the first target mutation for that set. This is an additive event type; schema remains version `1`.

```json
{
  "version": 1,
  "runId": "apply-20260716-120000-MACHINE",
  "timestamp": "2026-07-16T12:00:01.000Z",
  "event": "config-resolution",
  "captureId": "apps.example-preferences-instance-a",
  "moduleId": "apps.example",
  "configSetId": "preferences",
  "sourceInstance": {
    "id": "instance-a",
    "detectorId": "photoshop-install",
    "rawVersion": "25.0.0",
    "normalizedVersion": "25.0.0",
    "evidence": { "kind": "installed-app", "value": "Adobe Photoshop 2024" }
  },
  "sourceInstanceId": "instance-a",
  "targetInstanceId": "instance-b",
  "targetCandidates": [
    {
      "id": "instance-b",
      "moduleId": "apps.example",
      "detectorId": "photoshop-install",
      "rawVersion": "26.0.0",
      "normalizedVersion": "26.0.0",
      "evidence": { "kind": "installed-app", "value": "Adobe Photoshop 2025" },
      "targetGeneration": "g2",
      "restoreModuleRevision": "<sha256-b>"
    }
  ],
  "sourceGeneration": "g1",
  "sourceGenerationFingerprint": "<sha256>",
  "targetGeneration": "g2",
  "resolution": "migrate",
  "reason": null,
  "migrationPath": ["g1", "g2"],
  "captureModuleRevision": "<sha256-a>",
  "restoreModuleRevision": "<sha256-b>",
  "label": "Will be upgraded",
  "message": "Settings will be upgraded from g1 to g2 before restore.",
  "remediation": null
}
```

**Fields:**

- Identity fields (`captureId`, `moduleId`, `configSetId`) are required.
- `sourceInstance` preserves portable, non-secret capture identity and version evidence. `targetCandidates` is a required, non-null array of portable, non-secret target identity and version evidence; it is `[]` when no candidate exists. Host-local roots and locators remain internal and are never emitted.
- Instance, generation, fingerprint, and module-revision fields are present when known; legacy payloads omit unknown generation fields.
- `resolution` (required) is `direct`, `migrate`, `incompatible`, `unknown`, or `legacy_unverified`.
- `reason` is a stable machine reason or `null`; the GUI does not derive it from module data.
- `migrationPath` is the ordered generation path and is `[]` unless a migration is planned.
- `folderVersion`, `installedVersion`, `installedWithoutFolder`, `savedVersions`, `unfilledFolders`, `folderChoices` and `terminalHint` are optional. They are the fields of *Versions and Folders of a Row* in the CLI JSON contract, with the same meaning. An absent one means that the engine does not say it.
- `label`, `message`, nullable `remediation`, and all technical detail are engine-authored. Consumers render them verbatim and do not recompute copy, compatibility, or evidence. The one exception is the summary line for rows that need no decision, defined in `gui-integration-contract.md`, "Locked Default Labels".

A desktop generation uses the existing `config-resolution`, `restore-item`,
and `config-migration` events. Its portable instance evidence uses
`type: "desktop"`, `backend: "gsettings"` or `backend: "kconfig"`, and `platform: "linux"`,
with the release that the running desktop states as its version.
A `restore-item` uses `restorer: "desktop-value"` and the case-sensitive target
identity `gsettings:<backing-directory><key>` or `kconfig:<file>[<group>]<key>`.
The identity of a KDE target in a nested group adds one `[<subgroup>]` per segment before the key,
as in `kconfig:<file>[<group>][<subgroup>]<key>`. An integer or string KDE target has the same
shape; its `min`, `max`, and `format` appear in no event.
Events omit the private runtime scope and effective defaults. `features.desktopSettings` in
`capabilities` advertises desktop support.
A desktop refusal keeps the stable `config-resolution` reason; its cause appears
only in engine-authored message or detail text, which is not a machine reason.

**Guarantees:**

- Exactly one final config-resolution event is emitted per captured config set in restore-capable input.
- It precedes any mutating `restore-item` or commit-stage `config-migration` event for the same capture ID.
- `incompatible` and `unknown` resolutions have no corresponding mutating event.
- An explicit legacy module lane uses `configSetId: "legacy"` and the deterministic capture ID returned by `bundle.LegacyCaptureID(moduleId)`, and emits `legacy_unverified` before any corresponding legacy restore-item event.
- Anonymous inline restore actions without a module-lane association remain ordinary restore-item events and do not receive fabricated config-resolution events, instances, versions, or generations.

---

#### 10. Config-Migration Event

Reports engine-owned progress for staging, each ordered migration edge, validation, commit, and rollback. Module and bundle data never provide executable event behavior.

```json
{
  "version": 1,
  "runId": "apply-20260716-120000-MACHINE",
  "timestamp": "2026-07-16T12:00:02.000Z",
  "event": "config-migration",
  "captureId": "apps.example-preferences-instance-a",
  "configSetId": "preferences",
  "stage": "edge",
  "fromGeneration": "g1",
  "toGeneration": "g2",
  "status": "completed",
  "reason": null,
  "message": "migration edge validated",
  "remediation": null
}
```

**Fields:**

- `captureId` and `configSetId` are required correlation identities.
- `stage` is exactly `staging`, `edge`, `validation`, `commit`, or `rollback`.
- `fromGeneration` and `toGeneration` are present for an edge.
- `status` is exactly `started`, `completed`, or `failed`.
- `reason` and `remediation` are nullable and serialize as `null` when absent. `status`, `reason`, `message`, and `remediation` are engine-derived; consumers render them verbatim and do not interpret migration operations.

**Guarantees:**

- Multi-edge paths emit edges in declared plan order and validation completes before commit begins.
- When failure occurs after target mutation, rollback start and terminal outcome are emitted for the same capture ID.
- Streaming progress may be in-progress; authoritative envelope terminal status remains exactly `planned`, `restored`, `skipped`, `failed`, `rolled_back`, or `rollback_failed`.
- A `rollback_failed` outcome is followed by no later config-set mutation in that run.

---

#### 11. Files-Progress Event

Emitted by `files scan`, `files copy`, `files restore` and `files undo`. It says how far the run is. It never names a file or a folder.

```json
{
  "version": 1,
  "runId": "files-20250101-120000-MACHINE",
  "timestamp": "2025-01-01T12:00:00.123Z",
  "event": "files-progress",
  "phase": "files-copy",
  "filesDone": 1200,
  "filesTotal": 4812,
  "bytesDone": 1048576,
  "bytesTotal": 4194304
}
```

**Fields:**
- `phase`: the phase that the numbers belong to. `files copy` goes through `files-scan`, `files-copy` and `files-check`, each with its own numbers from zero. When the disk also holds files that only earlier runs brought, `files-check-earlier` follows and reads those too. It can take longer than all phases before it.
- `filesTotal`, `bytesTotal`: absent in `files-scan`, while the engine still counts. An absent total is unknown, not 0.

**Guarantees:**
- At most about four events in a second, and one when a counted phase has ended.
- The numbers of a phase never go down.
- The end of `files-copy` does not mean that the files are safe. Only `state: "complete"` in the envelope says that each chosen file was compared with its original.

`files places` emits no event.

---

## Invariants

### Ordering

1. **First event:** Phase event
2. **Last event:** Summary event (for final phase). A `scan` and an `updates` never send one. A `rollback` sends none, and neither does a run that waits and then ends with an error
3. **Authoritative order:** NDJSON line order (timestamps are informational only)
4. **Phase boundaries:** Summary event closes each phase
5. **RunId consistency:** All events in a single file share the same `runId`

### Determinism

- Same manifest + system state → same event sequence (modulo timestamps and external dependencies)
- Event order is reproducible for replay purposes
- External factors (network, package availability) may affect specific events but not ordering guarantees

### Idempotence

- Replaying events produces identical UI state
- No side effects from event processing

### Replay Safety

- Events are **read-only** during replay
- Consumers must tolerate:
  - Unknown fields (forward compatibility within same version)
  - Missing optional fields
  - Duplicate events (rare, but possible)

### Composed streams (`rebuild`)

`endstate rebuild` does **not** define new event types. It composes the **existing** `apply` and `verify` event streams unchanged: apply's stream (opening with a `phase` event, closing with a `summary`) is followed by verify's stream (also opening `phase`, closing `summary`). Whenever events are emitted, the concatenation satisfies the ordering invariant — the first event is a phase and the last is a summary; an input error before planning (e.g. the extracted manifest fails to load) yields an empty stream plus the envelope error, the same as every other command. When the rebuild had to wait first, the stream has its `phase` and `waiting` events. Schema stays **v1**. (Known cosmetic divergence: the streamed sub-run `runId`s are `apply-<ts>`/`verify-<ts>` while the `rebuild` JSON envelope carries its own `rebuild-<ts>` — unifying them is a deferred GUI-facing follow-up.)

---

## Versioning

### Schema Version

- **Current:** `1`
- **Type:** Integer (not semver)
- **Field:** `version` in every event
- **Scope:** Event schema version, independent of engine or application version

### Version Compatibility

**Engine (Producer):**
- Always emits current schema version
- Never emits multiple versions in same run

**GUI (Consumer):**
- **MUST** validate `version` field
- **MUST** reject events with unsupported versions
- **MUST** log warning and skip unsupported events (no crash)

### Breaking Changes

A **breaking change** requires a version bump:
- Removing required fields
- Changing field types
- Changing field semantics
- Removing event types
- Changing ordering guarantees

### Non-Breaking Changes

These do **NOT** require a version bump:
- Adding optional fields
- Adding new event types
- Adding new enum values (if documented as extensible)

---

## Replay Guarantees

### What Replay Provides

1. **State reconstruction:** Rebuild Live Activity from persisted events
2. **Audit trail:** Inspect what happened during a run
3. **Debugging:** Reproduce UI state for troubleshooting

### Replay Process

```
1. Read logs/<runId>.events.jsonl
2. Parse each line as JSON
3. Validate version field
4. Skip invalid/unsupported events
5. Apply events to state in order
6. Reconstruct final UI state
```

### Replay Limitations

- **No time travel:** Cannot replay partial runs
- **No editing:** Events are immutable
- **No interpolation:** Missing events = incomplete state

---

## What Can Change

### Allowed (No Version Bump)

- Adding new optional fields to existing events
- Adding new event types
- Improving timestamp precision
- Adding new `status` or `reason` values (documented as extensible)

### Forbidden (Requires Version Bump)

- Removing `version`, `runId`, `timestamp`, or `event` fields
- Changing field types (e.g., `version` from integer to string)
- Removing event types
- Breaking ordering guarantees (first=phase, last=summary)
- Changing `status` or `reason` semantics

---

## Enforcement

### Engine

- `engine/events.ps1` module enforces:
  - `version` = 1 (integer)
  - `runId` from `Enable-StreamingEvents -RunId`
  - `timestamp` via `Get-Rfc3339Timestamp`
  - All events written via `Write-StreamingEvent`

### GUI

- `src/lib/streaming-events.ts` enforces:
  - `version` validation (reject unsupported)
  - Required field validation
  - Event type validation
  - NDJSON parsing with error tolerance

### Tests

- `tests/contract/EventsContract.Tests.ps1` verifies:
  - All events have required fields
  - First event is phase
  - Last event is summary
  - NDJSON format compliance
  - Native stderr redirection works

---

## Migration Path

If a breaking change is required:

1. Bump `version` to `2`
2. Update engine to emit v2 events
3. Update GUI to support v1 and v2
4. Deprecate v1 support after transition period
5. Update this document with v2 schema

---

## UI Semantics

This contract defines the **low-level JSONL event schema** (fields, types, ordering).

For **UI status/phase semantics** (how events map to labels, colors, and user-facing language), see:

**→ `../endstate-gui/docs/UX_LANGUAGE.md` (single source of truth)**

Key UI semantic rules not duplicated here:
- `verify` + `status=failed` + `reason=missing` → UI displays **MISSING** (warn), not FAILED (error)
- `apply` + `status=failed` + `reason=cancelled_by_user` → UI displays **CANCELLED** (warn), not FAILED (error) — the user declined an elevation prompt; the engine-authored `message` is safe to show verbatim
- `apply` + `status=skipped` + `reason=user_denied` → UI displays **CANCELLED** (warn), not FAILED (error)
- `verify` + `status=present` → UI displays **CONFIRMED**, not "Already present"
- **INSTALLED** vs **CONFIRMED**: Installed = installed this run; Confirmed = verified present

See `UX_LANGUAGE.md` for complete phase-aware mapping tables and critical distinctions.

---

## References

- **CLI Contract:** `cli-json-contract.md` (authoritative stdout JSON)
- **UI Semantics Contract:** `../endstate-gui/docs/UX_LANGUAGE.md` (status/phase mappings)
- **Engine Implementation:** `engine/events.ps1`
- **GUI Implementation:** `src/lib/streaming-events.ts`
- **Contract Tests:** `tests/contract/EventsContract.Tests.ps1`
