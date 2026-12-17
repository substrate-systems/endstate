#!/usr/bin/env bash
# Install packages only inside a fresh, disposable Ubuntu CI container.
set -euo pipefail

archive="${1:?Supply the release archive}"
test -f /.dockerenv && test "$EUID" = 0 || exit 1
test ! -x /usr/bin/alacritty
unset ENDSTATE_ROOT ENDSTATE_STATE_ROOT
prefix=$(mktemp -d /opt/endstate.XXXXXXXX)
tar --no-same-owner -xzf "$archive" -C "$prefix"
cd "$prefix"
export HOME="$prefix/home"
cli=$(./endstate bootstrap --json | jq -er '.data.shimPath')
native() { "$cli" native "$@" --json; }

echo '{"version":1,"apps":[{"id":"terminal","refs":{"windows":"Alacritty.Alacritty"}}]}' > apps.jsonc
"$cli" apply --no-bootstrap --manifest apps.jsonc --json | jq -e '
  .data.actions[0] | .status == "skipped" and .mapping.native.transport == "apt"'
test ! -x /usr/bin/alacritty

native --ref alacritty --dry-run > preview.json
jq -e '.data.effects | length > 0 and all(.action == "Install" and (.sha256 | length == 64))' preview.json
if native --ref alacritty --approve wrong > refused.json; then exit 1; fi
jq -e '.data.status == "changed"' refused.json
test ! -x /usr/bin/alacritty

native --ref alacritty --approve "$(jq -er .data.digest preview.json)" > installed.json
id=$(jq -er '.data | select(.status == "installed") | .stateRunId' installed.json)
alacritty --version
"$cli" verify --manifest apps.jsonc --json | jq -e '.data.summary.pass == 1'
native --run-id "$id" --dry-run > removal.json
jq -e --slurpfile original installed.json '
  (.data.effects | map(.deb) | sort) == ($original[0].data.effects | map(.deb) | sort)' removal.json
test -x /usr/bin/alacritty
native --run-id "$id" --approve "$(jq -er .data.digest removal.json)" | jq -e '.data.status == "undone"'
test ! -x /usr/bin/alacritty
test -z "$(dpkg --audit)"
