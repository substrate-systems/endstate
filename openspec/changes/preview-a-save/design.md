## Decisions

### 1. The preview is the capture that the app already makes

"Save" keeps the capture that the person saw, so the engine needs no preview mode. The rejected alternative is `capture --dry-run`. Its one advantage is that no captured content is in the cache before "Save". It costs a second scan, which can differ from the preview.

The app has three duties:

- **Leaving something out:** capture again with `--exclude` and show that result. The choice applies only to this file. The automatic backup stays the whole computer, and the screen says so in one sentence. The result never starts the automatic upload or its first question, and never becomes or replaces the file of the scheduled checks. Those checks would miss what was left out, and the scheduled upload starts only when a check finds a difference. A manual upload of it never goes into an existing backup: the app hides that button for this result, because an upload without a name becomes a new version of the first backup in the list.
- **Keeping the cached file:** "Save another copy", an upload and `plan --target` read it again.
- **Deleting it:** when a new result replaces it, or when the person leaves through "Back to home". Saving or changing pages is not leaving. While an upload or its confirmation holds the file, the app waits. It deletes only this file, because the folder also holds others. Closing the app deletes nothing: the file, with the settings in it, stays in the cache folder until the next start of the app removes it.

### 2. `plan --target` (main decision)

`plan --target linux --manifest <file>` reads the exact file with the current catalogue, as `apply` will. The app calls it once for each system that it shows. A repeatable option would need a second result shape.

The best alternative is `capture --target`. Two code paths would need it, and it would answer only for new captures.

With the option, `plan` returns after the placement step. On Linux that step itself queries the computer, for installed copies and native packages, so the option turns both queries off. It then runs no restore, no query and no write. Loading a file prepares it for the current system today and must take the target instead. A received file is untrusted input, as for `plan` today: the same checks and size limits apply, and nothing is unpacked.

The result is that of `plan`, plus `target`, two lists of distribution packages without a row, and `modules[]` for saved files:

| `files` | Meaning |
|---|---|
| `restored` | Its restore entries run. For a new capture, `byHand` names the exceptions. For an earlier file nothing names them, so the app does not say "all settings". |
| `by_hand` | Nothing restores them. The person can take them from the file. |
| `stays` | Whole files do not cross to another system. |
| `unknown` | It depends on the other computer, or the file does not say. |

- **A file that names no source system** was made before v2.26.0 or written by hand. `apply` cannot tell that it comes from another system, and runs the entries that fit. So `files` is `unknown` on every target.
- **Restore entries without a module** run in `apply`, and no row of `modules[]` names them. So `plan` warns with their number and destinations, with and without `--target`. This is no safety check of a received file. `plan` without the option also has a row in `restoreEntries` for each of them, for an entry that names a real module but writes to another place, and for a `homeManager` block, which `apply` activates on Linux and macOS when restore is on. `plan --target` shows none of these rows. So a client that shows a setup of someone else calls `plan` without the option first.
- **Config sets**, which include all desktop settings, are `unknown` on the system of the save. A restore also needs a matching version, and it refuses files that fail its checks.
- **Native packages:** Tailscale, NetBird, Alacritty and the DigiDoc client need an administrator step on Linux. Only a query skips them today, so `--target` must do it itself.
- **Preferences** are in `settings[]`, as in `plan`, where `drift` means that `apply` writes it. The catalogue has no readable names for them, so the app shows only their number.
- **A default browser on Linux** counts as arriving. `plan` reports `handler_unavailable` until the browser is there, but `apply` sets it after the install.
- **A preference that needs a playback device** has the reason `choose_playback_device`, as in `plan`. `playbackDevices` is absent, because this computer cannot know the devices of the other one.
- **Consent:** an app that waits for it does not install yet. `--choices` shows the answer after a choice.

### 3. `byHand` beside the saved paths

`byHand` lists the saved paths that no restore entry, registry entry or config set covers. The existing count `configCapture.modules[].entries` misses the four editors.

### 4. Reason codes beside the text

The app shows `configModules[].reason` instead of the raw text. A `captured` module with a reason was saved in part. The codes that need an explanation:

| Code | Meaning |
|---|---|
| `unsafe_location` | A link or a place outside the allowed folders. |
| `version_not_supported` | The app's version is unknown or not supported. |
| `withheld` | Every file or value that was left out is kept private. |
| `no_restore` | Not saved, because nothing would restore it. No failure. |
| `account_bound` | Left out by `--share`, because it belongs to one account or device. No failure. |
| `duplicate_settings` | Another saved module restores the same place. No failure. |

### 5. `--exclude` instead of a wider `--only`

`--only` drops what nobody named: settings found by folder, desktop settings and the list of distribution packages. "Everything except these" needs the opposite list.

The capture looks at the whole computer, as it does without the option. Then the left-out apps leave, and with them each module of which all owners are left out. So the result is the full save minus named things, and a test can say exactly that.

One function finds the owners of a module, for this option and for `apply --only`: by the package, else by the whole name. Similar names count for nothing. An earlier design had a third answer, "perhaps", and kept settings when a name resembled them. It warned about unrelated apps and still missed cases, because resemblance has no end. The cost of the simple rule: a program that uses settings of another one, and that the catalogue does not know, loses them when the known program is left out. The preview shows the settings under their app before anything is saved.

A preference belongs to one app. When that app leaves and another owner stays, the preference goes to that owner only if a restore can give it back there. Else it leaves, and a warning names it.

### 6. What is kept private

Each module names in `secrets` what stays behind, and capture leaves it out before it writes the cached file. The result names no file. A module has the reason `withheld` when nothing of it was saved because all of it is private, or when a registry entry that it names is private. A module that was saved in part while `secrets` kept something back can have no reason; `counts.sensitiveExcludedCount` counts what was kept back in the whole capture. A settings file that is saved whole can still hold a login that a person typed into it, and so can the cached file until the app deletes it.

## Privacy

The new fields never hold the value of a setting or a path of the computer. The warning about restore entries shows destinations as the file writes them. Nothing leaves the computer.

## Example

`endstate plan --target linux --manifest <file> --json` for a file from Windows (invented data, shortened):

```json
{
  "target": "linux",
  "actions": [
    { "id": "example-editor", "currentStatus": "missing", "plannedAction": "install" },
    { "id": "example-notes", "currentStatus": "skipped", "plannedAction": "skip",
      "reason": "unsupported_on_linux", "mapping": { "class": "unsupported" } }
  ],
  "settings": [
    { "appId": "example-editor", "id": "font-size", "status": "drift" },
    { "appId": "example-editor", "id": "title-bar", "status": "skipped", "reason": "setting_unavailable" }
  ],
  "modules": [
    { "moduleId": "apps.example-editor", "displayName": "Example Editor", "appIds": ["example-editor"], "files": "stays" }
  ]
}
```

The app derives the outcomes:

- **Installs:** `plannedAction: "install"`, except with `driver: "manual"`. An app with the reason `duplicate_package` shares the fate of the row that its note names.
- **Needs a choice or a step:** a skipped row with `suggestions`, or with the reason `consent_required`, `unfree_consent_required` or `native_preview_required`. A row with `driver: "manual"` and `plannedAction: "install"` belongs here too, because the person installs that app.
- **Stays behind:** every other skipped row, and `unmapped`.
- **Not missing:** `dependencies`. The programs that need them bring them.

## Risk

The answer could differ from the later `plan`. One function places the apps for both, and a test compares them.
