#!/usr/bin/env bash
# Exercise the exact Linux archive that the release job uploads.
set -euo pipefail

archive="${1:?Supply the release archive}"
test "$(sha256sum "$archive" | cut -d ' ' -f 1)" = "$(cat "$archive.sha256")"
mkdir "$RUNNER_TEMP/distribution"
tar -xzf "$archive" -C "$RUNNER_TEMP/distribution"

if command -v nix >/dev/null 2>&1; then
  echo "::error::nix is on PATH, so this job cannot prove capture without Nix"
  exit 1
fi
if [ -e "$HOME/.nix-profile" ]; then
  echo "::error::$HOME/.nix-profile exists, so this job cannot prove capture without Nix"
  exit 1
fi

fresh="$RUNNER_TEMP/fresh-home"
mkdir -p "$fresh/.config" "$fresh/.local/share" "$fresh/.local/state" "$fresh/.cache"
artifact="$RUNNER_TEMP/no-nix.endstate"
result="$RUNNER_TEMP/no-nix-capture.json"
status=0
unset ENDSTATE_ROOT ENDSTATE_STATE_ROOT
export HOME="$fresh" XDG_CONFIG_HOME="$fresh/.config" XDG_CACHE_HOME="$fresh/.cache"
export XDG_DATA_HOME="$fresh/.local/share" XDG_STATE_HOME="$fresh/.local/state"
cd "$fresh"
"$RUNNER_TEMP/distribution/endstate" bootstrap --json |
  jq -e '.success and (.data.catalogInstalled | contains(["modules", "catalog", "bundles"]))'
cli="$HOME/.local/bin/endstate"
"$cli" capabilities --json | jq -e '
  .data.features.linuxDiscovery |
  .immutableInputs == true and
  (.nixpkgsRevision | test("^[0-9a-f]{40}$")) and
  (.homeManagerRevision | test("^[0-9a-f]{40}$"))'
"$cli" capture --out "$artifact" --json > "$result" || status=$?
if [ "$status" -ne 0 ] || ! jq -e --arg artifact "$artifact" '
  def state($id): [.data.discovery.sources[]? | select(.id == $id) | .state] | first;
  .success == true and .error == null
  and state("nix-user-profile") == "not_available"
  and state("endstate-profile") == "not_available"
  and state("debian-explicit") == "succeeded"
  and .data.outputPath == $artifact
' "$result" > /dev/null; then
  echo "::error::capture exited $status and its JSON failed the no-Nix assertions"
  jq '{success, error, sources: [.data.discovery.sources[]? | {id, state}]}' "$result" || cat "$result"
  exit 1
fi
if [ ! -s "$artifact" ]; then
  echo "::error::capture reported success but wrote no artifact at $artifact"
  exit 1
fi
