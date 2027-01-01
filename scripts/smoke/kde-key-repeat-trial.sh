#!/usr/bin/env bash
# scripts/smoke/kde-key-repeat-trial.sh
#
# The trial of the repeat of keys from Windows (task 1.7 of carry-desktop-settings-to-plasma).
# Not wired into CI: it changes the keyboard settings of the account that runs it, so run it only
# in the Plasma session of a disposable machine.
#
# It sets up a save, asks a person to hold a key, undoes the setup and asks again. It checks that
# kcminputrc is the same as before. It also lists each kcminputrc among the system files.
#
# The save is one that a real Windows made and that holds other values than 1 and 31, for example
# 2 for the wait and 20 for the speed. With --fresh the script reads a save of a new Windows and
# checks that it holds 1 and 31. That part changes nothing.
#
# Usage: ENDSTATE_TRIAL_MACHINE=disposable bash scripts/smoke/kde-key-repeat-trial.sh ENDSTATE SAVE
#        bash scripts/smoke/kde-key-repeat-trial.sh --fresh SAVE

set -euo pipefail

phase() { echo; echo "==> [key-repeat] $*"; }
fail()  { echo "FAIL: $*" >&2; exit 1; }
ask()   { local answer; read -r -p "$1 [y/n] " answer; [ "$answer" = y ] || fail "$2"; }

# saved prints the data of one registry value of a save.
saved() {
  unzip -p "$1" 'configs/windows-settings.keyboard/registry-values.json' |
    python3 -c 'import json, sys; print(*[v.get("data", "") for v in json.load(sys.stdin) if v["valueName"] == sys.argv[1] and v["existed"]])' "$2"
}

if [ "${1:-}" = --fresh ]; then
  [ -f "${2:-}" ] || fail "name the save of a fresh Windows"
  [ "$(saved "$2" KeyboardDelay)" = 1 ] || fail "the wait is not 1"
  [ "$(saved "$2" KeyboardSpeed)" = 31 ] || fail "the speed is not 31"
  echo "a fresh Windows starts with 1 and 31"
  exit 0
fi

[ "${ENDSTATE_TRIAL_MACHINE:-}" = disposable ] || fail "set ENDSTATE_TRIAL_MACHINE=disposable, on a disposable machine only"
engine="${1:-}"; save="${2:-}"
[ -x "$engine" ] || fail "name the endstate program"
[ -f "$save" ] || fail "name the save from Windows"
[ "${XDG_CURRENT_DESKTOP:-}" = KDE ] || fail "this is no Plasma session"
echo "session: ${XDG_SESSION_TYPE:-unknown}; $(plasmashell --version)"
echo "saved: wait $(saved "$save" KeyboardDelay), speed $(saved "$save" KeyboardSpeed)"

phase "kcminputrc among the system files (record)"
IFS=: read -r -a folders <<< "${XDG_CONFIG_DIRS:-/etc/xdg}"
found=""
for folder in "${folders[@]}" /etc/xdg; do
  [ ! -f "$folder/kcminputrc" ] || { found=yes; echo "$folder/kcminputrc:"; cat "$folder/kcminputrc"; }
done
[ -n "$found" ] || echo "none"

file="${XDG_CONFIG_HOME:-$HOME/.config}/kcminputrc"
before="$(mktemp)"
trap 'rm -f "$before"' EXIT
[ ! -f "$file" ] || cat "$file" > "$before"

phase "preview"
"$engine" plan --manifest "$save"
ask "Hold a key in a text window now. Ready?" "stopped before the setup"

phase "setup"
filter="desktop.kde-key-repeat-delay,desktop.kde-key-repeat-rate"
"$engine" restore --manifest "$save" --enable-restore --restore-filter "$filter"
cat "$file"
ask "Hold a key again, without a new sign-in. Are the wait and the speed the new ones?" "the setup did not take effect"

phase "undo"
"$engine" revert
ask "Hold a key again. Are the wait and the speed the earlier ones?" "the undo did not take effect"
if [ -f "$file" ]; then
  diff "$before" "$file" || fail "kcminputrc is not as before"
elif [ -s "$before" ]; then
  fail "the undo removed kcminputrc"
fi
phase "done"
