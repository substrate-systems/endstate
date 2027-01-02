#!/usr/bin/env bash
# scripts/smoke/kde-kconfig-native.sh
#
# Native-isolated run for the KDE KConfig value boundary (task 10.9). Not wired
# into CI: it needs a Plasma machine, and the hermetic tests only prove the wiring.
#
# It confirms five things that no fake can:
#   1. The engine's classifier never states a value that kreadconfig reads differently,
#      including after the parse-error limit and under a lock in a system file.
#   2. A lock in each system file the engine scans hides the user's value from kreadconfig.
#   3. kwriteconfig, run with the engine's own environment, keeps co-resident entries
#      and survives concurrent writers.
#   4. Whether KWin's /proc environment is readable here (file capability record).
#   5. On Plasma 6, the writer stores the two keyboard settings of kcminputrc as whole numbers,
#      with --notify and the bare file name, and removes one again.
# Everything runs in a throwaway HOME. It exits non-zero when no tool pair ran, and prints
# the KConfig majors it exercised. Run it once per installed KConfig major version.
#
# Usage: bash scripts/smoke/kde-kconfig-native.sh

set -euo pipefail

phase() { echo; echo "==> [kde-native] $*"; }
fail()  { echo "FAIL: $*" >&2; exit 1; }

repo="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
ran=""

for major in 6 5; do
  read_tool="$(command -v "kreadconfig$major" || true)"
  write_tool="$(command -v "kwriteconfig$major" || true)"
  [ -n "$read_tool" ] && [ -n "$write_tool" ] || continue
  ran="$ran $major"
  home="$work/kf$major"; system="$home/system"; mkdir -p "$home/.config" "$system"
  file="$home/.config/kwinrc"
  # The engine runs the writer with exactly HOME and LC_ALL=C and nothing else.
  write() { env -i HOME="$home" LC_ALL=C "$write_tool" "$@"; }
  # The reader is isolated from this machine's own system files and kderc. Extra
  # arguments follow the fixed ones.
  read_key() { env -i HOME="$home" XDG_CONFIG_DIRS="$system" KDE_SKIP_KDERC=1 LC_ALL=C "$read_tool" --file kwinrc --group Windows --key "$1" --default MISSING "${@:2}"; }
  # kreadconfig reads a --file without the globals unless it gets --include-globals,
  # which KF 6.25 added. kreadconfig5 and older kreadconfig6 cannot read them at all.
  globals=no
  case "$("$read_tool" --help 2>/dev/null || true)" in *--include-globals*) globals=yes ;; esac

  phase "KF$major classifier against $read_tool"
  (cd "$repo/go-engine" && ENDSTATE_KREADCONFIG="$read_tool" \
    go test -count=1 -run TestKConfigAgreesWithKreadconfig ./internal/desktopsettings/kconfig) \
    || fail "the engine states a value that kreadconfig$major reads differently"

  phase "KF$major a lock in each scanned system file hides the user's value"
  for locked in "$system/kwinrc" "$system/kdeglobals" "$system/system.kdeglobals" "$home/.config/kdeglobals" "$home/.config/system.kdeglobals"; do
    rm -f "$system"/* "$home"/.config/*
    printf '[Windows]\nElectricBorderMaximize=false\n' > "$file"
    # shellcheck disable=SC2016 # "[$i]" is KConfig's immutable marker, not a shell variable.
    printf '[Windows][$i]\n' > "$locked"
    case "$locked:$globals" in
      *kwinrc:*) got="$(read_key ElectricBorderMaximize)" ;;
      *:yes) got="$(read_key ElectricBorderMaximize --include-globals)" ;;
      *) echo "note: $(basename "$read_tool") cannot read the globals, so the lock in $locked is not checked"; continue ;;
    esac
    [ "$got" = MISSING ] || fail "kreadconfig$major still reads the user's value under a lock in $locked"
  done
  rm -f "$system"/* "$home"/.config/*

  phase "KF$major kwriteconfig keeps neighbours under concurrent writers"
  printf '[Windows]\nBorderSnapZone=10\n[Other]\nElectricBorderMaximize=true\n' > "$file"
  for i in $(seq 1 20); do
    write --file "$file" --group Windows --key "Key$i" --type bool true &
  done
  write --file "$file" --group Windows --key ElectricBorderMaximize --type bool false &
  wait
  [ "$(read_key ElectricBorderMaximize)" = false ] || fail "concurrent writers lost the target entry"
  for i in $(seq 1 20); do
    [ "$(read_key "Key$i")" = true ] || fail "concurrent writers lost Key$i"
  done
  [ "$(read_key BorderSnapZone)" = 10 ] || fail "BorderSnapZone was lost"
  [ "$(env -i HOME="$home" XDG_CONFIG_DIRS="$system" KDE_SKIP_KDERC=1 LC_ALL=C "$read_tool" --file kwinrc --group Other --key ElectricBorderMaximize --default MISSING)" = true ] || fail "the same key in another group was lost"
  write --file "$file" --group Windows --key ElectricBorderMaximize --delete
  [ "$(read_key ElectricBorderMaximize)" = MISSING ] || fail "--delete left the entry"
  echo "file after the run (record whether comments and blank lines survive):"; cat "$file"

  [ "$major" = 6 ] || continue # the engine writes numbers on Plasma 6 only
  phase "KF$major whole numbers of kcminputrc, written with --notify by the bare name"
  keys="$home/.config/kcminputrc"
  printf '[Keyboard]\nNumLock=0\nRepeatRate=12.5\n' > "$keys"
  # The bus is a socket that does not exist, so that no session hears of this run. The tool then
  # cannot announce the change, and it still has to write the file.
  announce() { env -i HOME="$home" LC_ALL=C XDG_CONFIG_HOME="$home/.config" DBUS_SESSION_BUS_ADDRESS="unix:path=$home/no-bus" "$write_tool" --notify --file kcminputrc --group Keyboard --key "$@"; }
  input_key() { env -i HOME="$home" XDG_CONFIG_DIRS="$system" KDE_SKIP_KDERC=1 LC_ALL=C "$read_tool" --file kcminputrc --group Keyboard --key "$1" --default MISSING; }
  [ "$(input_key RepeatRate)" = 12.5 ] || fail "a speed with a fraction does not read as it is stored"
  for pair in RepeatDelay:250 RepeatDelay:1000 RepeatRate:3 RepeatRate:30; do
    announce "${pair%%:*}" -- "${pair#*:}" || fail "kwriteconfig$major --notify failed for $pair"
    grep -qx "${pair%%:*}=${pair#*:}" "$keys" || fail "$pair is not stored as a plain whole number"
    [ "$(input_key "${pair%%:*}")" = "${pair#*:}" ] || fail "$pair reads back differently"
  done
  announce RepeatRate --delete || fail "kwriteconfig$major --notify --delete failed"
  [ "$(input_key RepeatRate)" = MISSING ] || fail "--notify --delete left RepeatRate"
  [ "$(input_key NumLock)" = 0 ] || fail "NumLock was lost"
done
[ -n "$ran" ] || fail "no kreadconfig and kwriteconfig pair of one major version is installed, so nothing ran"
echo "==> [kde-native] KConfig majors exercised:$ran"

phase "KWin environment readability (record)"
kwin="$(command -v kwin_wayland || true)"
[ -z "$kwin" ] || { echo "capabilities: $(getcap "$kwin" 2>&1 || true)"; }
pid="$(pgrep -u "$(id -u)" -x kwin_wayland || pgrep -u "$(id -u)" -x kwin_x11 || true)"
if [ -n "$pid" ]; then
  if ( : < "/proc/${pid%%$'\n'*}/environ" ) 2>/dev/null; then echo "KWin /proc environ: readable"; else echo "KWin /proc environ: refused (the engine reads the parent's)"; fi
else
  echo "no KWin process for this user"
fi
phase "done"
