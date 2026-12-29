# Proposal: capture-share-mode

## Why

Endstate's distinctive capability is moving *settings*, not just app lists. The motivating use is handing a curated setup to someone else — but a bundle built for self-rebuild is the wrong artifact for that, in three ways: it replaces the recipient's existing config, it embeds the sender's machine name, and nothing marks it as intended for another machine.

The collision behaviour is the substantive one. Self-rebuild and sharing want *opposite* semantics:

- **Rebuild** wants the captured config to win outright. Merging would let stale local keys survive a restore meant to return the machine to a known state.
- **Sharing** wants the reverse. The recipient has their own settings and did not ask to lose them.

So merge-preferring restore cannot be a global change to how config restores; it has to be a property of the sharing path.

## What Changes

- **`capture --share`**, requiring `--only` and refusing `--sanitize`. An unscoped share attaches every matched module's config, which is the opposite of a curated setup; `--sanitize` attaches none, leaving nothing to share. Both are rejected before anything is captured.
- **Merge-preferring restore entries** in share bundles, with `backup` forced on so any merge is revertable.
- **`machineName` omitted** from share metadata — it identifies the sender.
- **New metadata: `os`, `share`, `name`.** All additive.
- **The system of the save in `metadata.os`.** `rebuild` refused a save from another system until 2.34. Since 2.35 it takes one; `add-cross-os-transfer` has the rules.

### Why the retyping is conservative

A wrong merge silently corrupts a config file. An honest replace is backed up and revertable. So a `copy` entry is retyped only when the bundled payload proves it is safe:

- **`merge-json` only for a strict JSON object.** Two independent reasons: `RestoreMergeJson` parses with `json.Unmarshal`, which rejects the comments and trailing commas common in editor settings; and `DeepMerge` merges only when *both* sides are objects, replacing wholesale otherwise. A JSON array — VS Code's `keybindings.json` — would pass a naive "is it valid JSON" check and then silently overwrite the recipient's file *under a merge label*. Unmarshalling into `map[string]interface{}` enforces both conditions at once.
- **`merge-ini` only for `.ini` targets, never git config.** Git repeats keys (multiple fetch refspecs, `insteadOf` entries), and an INI merge replaces the whole list of a key. Merging there drops the lines of the recipient with no error. A payload that has lines and no key stays `copy` too, because there is nothing to merge it by. A payload without any line merges, which leaves the recipient's file as it is; as a `copy` it would replace that file with nothing.
- **Declared types are never retyped.** A module author who chose `append` or `registry-set` knows something the inspection does not.

The decision is made at capture time and encoded in the bundled restore `type`, so an older engine applying a newer share bundle still merges.

## Capabilities

### New Capabilities
- `capture-share-mode`: capture can produce a bundle intended for another person, with merge-preferring restore and sender identity omitted.

### Modified Capabilities
<!-- none — self-rebuild capture and apply are unchanged -->

## Impact

- `go-engine/internal/bundle/share_merge.go` — new: `preferMergeForShare`, the payload inspection, and the git-config carve-out.
- `go-engine/internal/bundle/capture_bundle.go` — `Share`/`Name` on the request; retype hook; `os`/`share`/`name` metadata; blanked machine name.
- `go-engine/internal/bundle/create.go` — `BundleMetadata` gains `OS`, `Share`, `Name` (additive).
- `go-engine/internal/commands/capture.go` — `CaptureFlags.Share`, `validateShareFlags`.
- `go-engine/cmd/endstate/main.go`, `capabilities.go`, `docs/contracts/cli-json-contract.md` — PROTECTED; modified under explicit instruction.
- Backward-compatible: without `--share`, every path is unchanged. Bundles with no recorded `os` are still accepted. No schema bump.

## Redaction

A share bundle also has identity removed from its payloads, in three conservative layers: account-bound modules (mail clients, remote-access tools) are omitted whole and reported as warnings; a pattern pass replaces user-path segments, emails, and the capturing hostname; git config additionally loses `user.name`/`email`/`signingkey` while ordinary settings survive.

`metadata.redaction` reports per-rule counts and names every payload that could **not** be decoded as text, so identity inside a binary or database is a known unknown rather than a silent pass. Encoding is preserved — UTF-16 registry exports are decoded, redacted, and written back with their BOM.

The pattern for user paths covers two more shapes: JSON stores paths escaped (`C:\\Users\\name`), and editors store file URIs with a percent-encoded drive colon (`file:///c%3A/Users/name/...`). A pattern for plain paths alone leaves the user name in both.

Before these layers, an address is cut behind its `://`, up to the end of its string or of its line, when an at-sign or a value whose name says password, token, key or signature stands behind it. A password can have every sign, so no rule says for sure where it ends in a text that a person typed. A cut that takes too much leaves an address to type again; one that takes too little leaves a part of a password. So a share loses harmless addresses with an at-sign too, and a script or a snippet can lose the rest of a line or of its text and stop working. The own save keeps it. The structure of a file tells where a string ends, as long as the file is well-formed; else the line does. A value that a registry export writes as bytes goes whole, because a shorter one would need new bytes that no program wrote.

**Documented limits, asserted in tests so they stay visible:** a password, a token or a key that stands alone in a settings file and not in an address, an address without `://`, a login in the path of an address, as in that of a webhook, or behind a name in a query that says nothing of a login, bare usernames outside a path context, licence-key shapes, paths on drives without a `Users` directory, and anything inside an undecodable payload, such as a text in an old encoding. Patterns aggressive enough to catch these corrupt functional configuration at an unacceptable rate, so the boundary is stated rather than pushed.
