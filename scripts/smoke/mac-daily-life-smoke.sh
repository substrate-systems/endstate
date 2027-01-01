#!/usr/bin/env bash
# scripts/smoke/mac-daily-life-smoke.sh
#
# What a person with a Mac does after the first save, with the real Homebrew and the real launchd:
#   save → an old version is updated, and an open app is not → the daily run is registered → it saves a new app
#   → the undo takes the app out of the save again → the daily run is gone.
#
# It installs packages and changes the home folder, so it runs on a hosted Mac alone.
#
# Usage: CI=true bash scripts/smoke/mac-daily-life-smoke.sh

set -euo pipefail

phase() { echo; echo "==> [mac-daily-life] $*"; }
fail()  { echo "FAIL: $*" >&2; exit 1; }

[ "$(uname)" = Darwin ] || { echo "no Mac, nothing to do"; exit 0; }
[ "${CI:-}" = true ] || fail "this changes the Mac that it runs on, so it runs on a hosted one alone"

export HOMEBREW_NO_AUTO_UPDATE=1 HOMEBREW_NO_ENV_HINTS=1 HOMEBREW_NO_INSTALL_CLEANUP=1
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
WORK="$(mktemp -d)"
JOB="gui/$(id -u)/com.substratesystems.endstate.daily"
PLIST="$HOME/Library/LaunchAgents/com.substratesystems.endstate.daily.plist"
CASK=grandperspective
APP=GrandPerspective
FORMULA=tree
NEW_APP="$HOME/Applications/Endstate Smoke.app"
trap 'launchctl bootout "$JOB" 2>/dev/null || true; rm -rf "$PLIST" "$NEW_APP"' EXIT

ENGINE="$WORK/endstate"
(cd "$ROOT/go-engine" && go build -o "$ENGINE" ./cmd/endstate)
export ENDSTATE_ROOT="$ROOT"

# ask FILE COMMAND...: runs the engine and keeps its answer
limited() { perl -e 'alarm shift; exec @ARGV' "$@"; } # macOS has no timeout
ask() { local out="$WORK/$1.json"; shift; echo "  endstate $*"; limited 600 "$ENGINE" "$@" --json > "$out" || { cat "$out"; fail "endstate $*"; }; }
# check FILE EXPRESSION: the answer, as d, fits
check() { python3 - "$WORK/$1.json" "$2" <<'PY' || { cat "$WORK/$1.json"; fail "$2"; }
import json, sys
d = json.load(open(sys.argv[1]))["data"]
row = lambda ref: next((r for k in ("apps", "updates") for r in d.get(k) or [] if r.get("ref") == ref), {})
print(" ", sys.argv[2])
sys.exit(0 if eval(sys.argv[2]) else 1)
PY
}
# older FOLDER: makes Homebrew believe that the package there has version 0.1
older() { local now; now="$(ls "$1" | grep -v '^\.' | head -1)"; mv "$1/$now" "$1/0.1"; [ ! -d "$1/.metadata/$now" ] || mv "$1/.metadata/$now" "$1/.metadata/0.1"; }

phase "an older version of a cask and of a formula"
brew install "$FORMULA"; brew install --cask "$CASK"
# The links of Homebrew name the version too, so they are made again for the older one.
brew unlink "$FORMULA"; older "$(brew --cellar)/$FORMULA"; brew link "$FORMULA"; older "$(brew --caskroom)/$CASK"
brew outdated --json=v2 > "$WORK/outdated.json"; brew list --versions "$FORMULA"

phase "the save, and the engine's own copy"
ask capture capture --out "$WORK/computer.endstate"
ask keep saves keep --from "$WORK/computer.endstate"
ask list saves list
check list 'len(d["history"]) == 1 and d["history"][0]["current"]'

phase "the updates"
ask updates updates
check updates "row('$FORMULA').get('version') == '0.1' and row('cask:$CASK').get('version') == '0.1'"

phase "an open app stays, and the other package gets its update"
xattr -dr com.apple.quarantine "/Applications/$APP.app" # else macOS asks whether to open it, and nobody is here
limited 60 open -g -a "/Applications/$APP.app"; sleep 5
pgrep -x "$APP" >/dev/null || fail "the app did not open"
ask dry install-updates --from "$WORK/updates.json" --only "brew:$FORMULA,brew:cask:$CASK" --dry-run
check dry "row('cask:$CASK')['reason'] == 'app_open' and row('cask:$CASK')['permission'] == 'not_needed' and row('$FORMULA')['status'] == 'to_update'"
ask first install-updates --from "$WORK/updates.json" --only "brew:$FORMULA,brew:cask:$CASK"
grep -q '"status":"failed"' "$WORK/first.json" && { brew upgrade --formula "$FORMULA" --verbose || true; } # says why
check first "row('cask:$CASK')['reason'] == 'app_open' and row('$FORMULA')['status'] == 'updated'"
pgrep -x "$APP" >/dev/null || fail "somebody ended the open app"

phase "the closed app gets its update"
kill "$(pgrep -x "$APP")"; sleep 3 # it opens with a question of its own, so it does not quit when asked
ask second install-updates --from "$WORK/updates.json" --only "brew:cask:$CASK"
check second "row('cask:$CASK')['status'] == 'updated' and d['save']['status'] == 'saved'"
brew list --cask --versions "$CASK"

phase "a cask whose app has its version in its name, and one with a step that Homebrew does not show"
TAP="$(brew --repository)/Library/Taps/endstate/homebrew-smoke"
mkdir -p "$TAP/Casks"
# offer VERSION: the tap has both casks in this version
offer() {
  local name app zip sum
  for name in maps odd; do
    app="Smoke $name $1.app"; zip="$WORK/$name-$1.zip"
    mkdir -p "$WORK/$1/$app/Contents/MacOS"
    printf '#!/bin/sh\nwhile sleep 2; do :; done\n' > "$WORK/$1/$app/Contents/MacOS/smoke"; chmod +x "$WORK/$1/$app/Contents/MacOS/smoke"
    cat > "$WORK/$1/$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>org.example.smoke-$name</string><key>CFBundleName</key><string>Smoke $name</string><key>CFBundleExecutable</key><string>smoke</string><key>CFBundlePackageType</key><string>APPL</string><key>CFBundleShortVersionString</key><string>$1</string></dict></plist>
PLIST
    (cd "$WORK/$1" && zip -qr "$zip" "$app"); sum="$(shasum -a 256 "$zip" | cut -d' ' -f1)"
    { echo "cask \"smoke-$name\" do"; echo "  version \"$1\""; echo "  sha256 \"$sum\""
      echo "  url \"file://$WORK/$name-#{version}.zip\""; echo "  name \"Smoke $name\""; echo "  desc \"App for a test\""; echo "  homepage \"https://example.org/\""
      echo "  app \"Smoke $name #{version}.app\""
      [ "$name" = maps ] || printf '  postflight do\n    puts "a step in Ruby"\n  end\n'
      echo end; } > "$TAP/Casks/smoke-$name.rb"
  done
}
offer 1.0
brew trust endstate/smoke || true
brew install --cask endstate/smoke/smoke-maps endstate/smoke/smoke-odd
cat "$(brew --caskroom)/smoke-maps/.metadata/INSTALL_RECEIPT.json"; find "$(brew --caskroom)/smoke-maps" "$(brew --caskroom)/smoke-odd" | head -40
offer 2.0
xattr -dr com.apple.quarantine "/Applications/Smoke maps 1.0.app"
limited 60 open -g -a "/Applications/Smoke maps 1.0.app"; sleep 4
ask names updates
MAPS=cask:endstate/smoke/smoke-maps; ODD=cask:endstate/smoke/smoke-odd
ask open install-updates --from "$WORK/names.json" --only "brew:$MAPS,brew:$ODD"
check open "row('$MAPS')['reason'] == 'app_open' and row('$ODD')['reason'] == 'update_by_hand'"
[ -d "/Applications/Smoke maps 1.0.app" ] || fail "the open app is gone"
pkill -f "Smoke maps 1.0.app/Contents/MacOS/smoke"; sleep 2
ask closed install-updates --from "$WORK/names.json" --only "brew:$MAPS"
check closed "row('$MAPS')['status'] == 'updated' and row('$MAPS')['permission'] == 'not_needed'"
[ -d "/Applications/Smoke maps 2.0.app" ] && [ ! -d "/Applications/Smoke maps 1.0.app" ] || fail "not the new app alone"

phase "the daily run"
ask on schedule set --save-changes on
check on 'd["daily"]["registered"]'
launchctl print "$JOB" | grep -E "state|last exit"
plutil -lint "$PLIST"
ask status schedule status
check status 'd.get("lastRun") is None' # it starts at its time, not at the switch

phase "a day later it saves a new app"
mkdir -p "$NEW_APP/Contents/MacOS"
printf '#!/bin/sh\n' > "$NEW_APP/Contents/MacOS/smoke"; chmod +x "$NEW_APP/Contents/MacOS/smoke"
cat > "$NEW_APP/Contents/Info.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>org.example.endstate-smoke</string><key>CFBundleName</key><string>Endstate Smoke</string><key>CFBundleExecutable</key><string>smoke</string><key>CFBundlePackageType</key><string>APPL</string><key>CFBundleShortVersionString</key><string>1.0</string></dict></plist>
PLIST
CONFIG="$(find "$ROOT/state" "$HOME/.local" "$HOME/Library/Application Support" -path "*schedule/config.json" 2>/dev/null | head -1)"
[ -f "$CONFIG" ] || fail "the choice of the person is nowhere"
python3 - "$CONFIG" <<'PY'
import json, sys
c = json.load(open(sys.argv[1])); c["registeredAt"] = "2026-01-01T00:00:00Z"; json.dump(c, open(sys.argv[1], "w"))
PY
last() { ask status schedule status; python3 -c 'import json,sys; r=json.load(open(sys.argv[1]))["data"].get("lastRun") or {}; print(r.get("status",""), r.get("runId",""))' "$WORK/status.json"; }
launchctl kickstart "$JOB"
for _ in $(seq 60); do sleep 3; case "$(last)" in completed*) break;; esac; done
check status 'd["lastRun"]["status"] == "completed" and d["lastRun"]["save"]["status"] == "saved"'
FIRST="$(last)"
ask list saves list
check list 'd["history"][0]["kind"] == "automatic" and "Endstate Smoke" in str(d["history"][0]["changes"])'

phase "a second login on the same day changes nothing"
launchctl kickstart "$JOB"; sleep 8
[ "$(last)" = "$FIRST" ] || fail "it ran again: $(last)"

phase "the undo takes the app out of the save"
ID="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["data"]["history"][0]["id"])' "$WORK/list.json")"
ask undo saves undo --id "$ID"
ask scan saves list
check scan 'any(h.get("undoneAt") and "Endstate Smoke" in str(h["changes"]) for h in d["history"])'

phase "the switch goes off"
ask off schedule set --save-changes off
[ ! -e "$PLIST" ] || fail "the file of the job is still there"
launchctl print "$JOB" >/dev/null 2>&1 && fail "the job is still there"
echo "OK: a Mac keeps its save, its apps and its history"
