#!/usr/bin/env bash
# scripts/smoke/mac-password-smoke.sh
#
# The password window with the real Homebrew, sudo and macOS: a right password, a wrong one, a no for an installation,
# a removal and an update, and a Mac without Homebrew. Afterwards it looks for the password in everything that Endstate
# wrote, and in the list of processes while the window was open.
#
# It changes the rules of sudo and the password of root, so it runs on a hosted Mac alone.
#
# Usage: CI=true bash scripts/smoke/mac-password-smoke.sh [FOLDER FOR PICTURES]

set -euo pipefail

phase() { echo; echo "==> [mac-password] $*"; }
fail()  { echo "FAIL: $*" >&2; exit 1; }

[ "$(uname)" = Darwin ] || { echo "no Mac, nothing to do"; exit 0; }
[ "${CI:-}" = true ] || fail "this changes the Mac that it runs on, so it runs on a hosted one alone"

export HOMEBREW_NO_AUTO_UPDATE=1 HOMEBREW_NO_ENV_HINTS=1 HOMEBREW_NO_INSTALL_CLEANUP=1
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
WORK="$(mktemp -d)"
SHOTS="${1:-$WORK/shots}"; mkdir -p "$SHOTS"
CASK=blackhole-2ch # a small installer package
ME="$(id -un)"
SECRET="Right-$(openssl rand -hex 8)"
ENGINE="$WORK/endstate"
(cd "$ROOT/go-engine" && go build -o "$ENGINE" ./cmd/endstate)
export ENDSTATE_ROOT="$ROOT"
sudo dscl . -passwd /Users/root "$SECRET"
# A hosted Mac gives its account sudo without a password. From here on sudo wants the one of root, and remembers it
# for five minutes in the same run, as on every Mac.
printf 'Defaults:%s rootpw,timestamp_timeout=5\n%s ALL=(ALL) PASSWD: ALL\n' "$ME" "$ME" > "$WORK/rule"
sudo sh -c "cat '$WORK/rule' > /etc/sudoers.d/zz-smoke; chmod 440 /etc/sudoers.d/zz-smoke"
sudo -k; if sudo -n true 2>/dev/null; then fail "sudo still asks for nothing"; fi

printf '{"version":1,"name":"smoke","apps":[{"id":"blackhole","driver":"brew","refs":{"darwin":"cask:%s"}}]}\n' "$CASK" > "$WORK/setup.jsonc"

# window gives the number of the process that shows a window of Endstate, or nothing
window() { pgrep -f 'osascript window.applescript' | tail -1 || true; }
LAST=""
# no_window N: everything that says why
no_window() {
  screencapture -x "$SHOTS/$1-none.png" || true
  echo "session $(launchctl managername), groups $(id -Gn)"; find "${TMPDIR:-/tmp}" -maxdepth 1 -name "*endstate*" -ls
  ps -Axww -o pid=,ppid=,etime=,command= | grep -i -E "brew|sudo|osascript|installer|endstate" | grep -v grep | cut -c1-300 || true
  cat "$WORK"/*.json "$WORK"/*.err 2>/dev/null | cut -c1-3000
  SUDO_ASKPASS=/usr/bin/false limited 300 brew install --cask "$CASK" --verbose < /dev/null 2>&1 | tail -30 || true
}
limited() { perl -e 'alarm shift; exec @ARGV' "$@"; } # macOS has no timeout
# type_in N KEYS...: waits for window N of this run, takes its picture, and presses what KEYS say: skip, or a password
type_in() {
  local n="$1" what="$2" now=""
  for _ in $(seq 120); do
    sleep 1; now="$(window)"
    if [ -n "$now" ] && [ "$now" != "$LAST" ]; then break; fi
  done
  [ -n "$now" ] && [ "$now" != "$LAST" ] || { no_window "$n"; fail "no window came for $n"; }
  LAST="$now"
  for _ in $(seq 20); do # the program runs a moment before its window is there
    if [ "$(osascript -e 'tell application "System Events" to exists window 1 of (first process whose unix id is '"$now"')' 2>/dev/null)" = true ]; then break; fi
    sleep 1
  done
  sleep 2; screencapture -x "$SHOTS/$n.png"
  ps -Axww -o command= > "$WORK/processes-$n.txt"; ps -Axwwe -o command= >> "$WORK/processes-$n.txt"
  if [ -n "${SLOW:-}" ] && [ "$n" = new-1 ]; then sleep "$SLOW"; screencapture -x "$SHOTS/$n-later.png"; fi
  if [ "$what" = skip ]; then osascript -e 'tell application "System Events" to key code 53'
  else osascript - "$what" <<'AS'
on run argv
  tell application "System Events"
    keystroke (item 1 of argv)
    key code 36
  end tell
end run
AS
  fi
  # The end looks into this copy. After a no, the run can be over and its folder gone.
  cp -R "${TMPDIR:-/tmp}"/*endstate-ask-* "$WORK/folder-$n" 2>/dev/null || [ "$what" = skip ] || fail "$n: no folder to look into"
  for _ in 1 2 3 4 5 6; do # sudo has the password now, and nobody else may
    ps -Axww -o command= >> "$WORK/processes-$n.txt"; ps -Axwwe -o command= >> "$WORK/processes-$n.txt"; sleep 0.3
  done
  cp -R "${TMPDIR:-/tmp}"/*endstate-ask-* "$WORK/folder-$n" 2>/dev/null || true # once more, a moment later
}
# run NAME ANSWERS... -- COMMAND...: the engine without a terminal, while somebody answers the windows
run() {
  local name="$1" n=0; shift; local answers=()
  while [ "$1" != -- ]; do answers+=("$1"); shift; done; shift
  python3 -c 'import os,sys; os.setsid(); os.execv(sys.argv[1], sys.argv[1:])' "$ENGINE" "$@" --json > "$WORK/$name.json" 2> "$WORK/$name.err" < /dev/null &
  local engine=$!
  for answer in "${answers[@]}"; do n=$((n + 1)); type_in "$name-$n" "$answer"; done
  for _ in $(seq 900); do kill -0 "$engine" 2>/dev/null || break; sleep 1
    if [ -n "$(window)" ] && [ "$(window)" != "$LAST" ]; then
      sleep 3; screencapture -x "$SHOTS/$name-more.png"
      tail -v -n +1 "${TMPDIR:-/tmp}"/*endstate-ask-*/{text,last,said} 2>/dev/null || true
      ps -Axww -o pid=,ppid=,etime=,command= | grep -E "sudo|osascript|ask.sh|/bin/bash" | grep -v grep | cut -c1-200; tail -20 "$WORK/$name.err"; fail "$name: one more window than expected"; fi
  done
  wait "$engine" || true
  python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print(json.dumps({"error": d.get("error"), "rows": [{k: r.get(k) for k in ("ref","status","reason","message","canRetry")} for k2 in ("actions","apps") for r in (d.get("data") or {}).get(k2) or []]}, indent=1))' "$WORK/$name.json"
}
has() { grep -q "\"reason\": *\"$2\"" "$WORK/$1.json" || { cat "$WORK/$1.json"; fail "$1 does not say $2"; }; }
there() { brew list --cask --versions "$CASK" 2>/dev/null | grep -q .; }

# The version that the undo goes back to
printf '{"version":1,"name":"smoke","apps":[{"id":"hello","driver":"brew","refs":{"darwin":"hello"}}]}\n' > "$WORK/first.jsonc"
"$ENGINE" apply --manifest "$WORK/first.jsonc" --json > "$WORK/first.json" < /dev/null
brew list --versions hello || fail "the first app did not come"

phase "an installation that the person skips"
run skipped skip -- apply --manifest "$WORK/setup.jsonc"
has skipped cancelled_by_user; if there; then fail "it is installed"; fi

phase "three wrong passwords"
run wrong one two three -- apply --manifest "$WORK/setup.jsonc"
has wrong needs_administrator; if there; then fail "it is installed"; fi

phase "a wrong password and then the right one"
run right no "$SECRET" -- apply --manifest "$WORK/setup.jsonc"
there || { cat "$WORK/right.json"; fail "it is not installed"; }

phase "an undo that the person skips, and then not"
run undo-no skip -- rollback --to 1 --confirm
grep -q "needed the password of this Mac" "$WORK/undo-no.json" || { cat "$WORK/undo-no.json"; fail "the undo does not say that the password is missing"; }
there || fail "the app is gone although the person said no"
run undo "$SECRET" -- rollback --to 1 --confirm
if there; then cat "$WORK/undo.json"; fail "the app is still there"; fi
run back "$SECRET" -- apply --manifest "$WORK/setup.jsonc"
there || { cat "$WORK/back.json"; fail "it is not installed again"; }

phase "an update that the person skips, and then not"
now="$(ls "$(brew --caskroom)/$CASK" | head -1)"
mv "$(brew --caskroom)/$CASK/$now" "$(brew --caskroom)/$CASK/0.1"
[ ! -d "$(brew --caskroom)/$CASK/.metadata/$now" ] || mv "$(brew --caskroom)/$CASK/.metadata/$now" "$(brew --caskroom)/$CASK/.metadata/0.1"
"$ENGINE" updates --json > "$WORK/updates.json"
run keep skip -- install-updates --from "$WORK/updates.json" --only "brew:cask:$CASK"
has keep cancelled_by_user; brew list --cask --versions "$CASK" | grep -q ' 0.1$' || fail "the skipped update changed the version"
run update "$SECRET" -- install-updates --from "$WORK/updates.json" --only "brew:cask:$CASK"
brew list --cask --versions "$CASK" | grep -q " $now\$" || fail "the update did not come"

phase "a new Mac without Homebrew: its installer gets a no, and then the password"
PREFIX="$(brew --prefix)"
printf '%s\n' "$SECRET" | sudo -S sh -c "mv '$PREFIX' '$PREFIX-before'"; sudo -k
printf '{"version":1,"name":"smoke","apps":[{"id":"tree","driver":"brew","refs":{"darwin":"tree"}}]}\n' > "$WORK/new.jsonc"
run new-no skip -- apply --manifest "$WORK/new.jsonc" --bootstrap-backends
[ ! -e "$PREFIX/bin/brew" ] || fail "Homebrew came although the person said no"
# sudo gives up after five minutes in a terminal, and here the person is away for longer.
# The installer writes its path from a shell of its own at the end, and sudo asks there again, also when the third
# password was the right one.
SLOW=330 run new one two "$SECRET" "$SECRET" -- apply --manifest "$WORK/new.jsonc" --bootstrap-backends
"$PREFIX/bin/brew" list --versions tree || { cat "$WORK/new.json"; tail -20 "$WORK/new.err"; fail "the new Mac has no app"; }

phase "nobody else has the password"
for place in "$WORK" "$ROOT" "$HOME/.local" "$HOME/Library/Logs" "$HOME/Library/Caches/Homebrew" "${TMPDIR:-/tmp}"; do
  [ -d "$place" ] || continue
  # Only files: a pipe in the folder for temporary files would never end.
  found="$(find "$place" -type f -print0 2>/dev/null | xargs -0 grep -lF -- "$SECRET" 2>/dev/null || true)"
  [ -z "$found" ] || fail "the password is in $found"
done
if ls -d "${TMPDIR:-/tmp}"/*endstate-ask-* 2>/dev/null; then fail "the folder of a window is still there"; fi
echo "OK: the person decides for each app, and nobody else has the password"
