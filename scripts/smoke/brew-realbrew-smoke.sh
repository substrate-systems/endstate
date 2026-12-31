#!/usr/bin/env bash
# scripts/smoke/brew-realbrew-smoke.sh
#
# Real-Homebrew integration smoke test for Endstate's two-lane darwin apply.
#
# Exercises the brew driver lane end-to-end ALONGSIDE the Nix realizer:
#   build engine → write manifest with a driver:"brew" formula (and a tiny cask)
#   → apply --json (assert the formula installed/present) → capture --json
#   (assert the manifest inside the captured bundle round-trips an app with
#   "driver":"brew" and ref "hello"; that an app without a package has a row with
#   the source "other"; and that a cask with an app has one row and not two)
#   → brew uninstall in the cleanup trap.
#
# This is the ONLY place brew's real-output anchors (brew leaves / list --cask /
# list --versions columns, install idempotency exit codes) are confirmed — the
# hermetic Go tests only lock the ASSUMED shapes (the winget lesson).
#
# REQUIREMENTS: brew (macOS). The `command -v brew` guard makes the linux matrix
# leg a no-op (exit 0) so this script can live in a cross-OS CI job.
# SAFE: throwaway HOME + ENDSTATE_ROOT; cleans up on exit (trap), including a
# `brew uninstall hello`. The two apps and the tap for the capture phase are made here.
#
# Usage: bash scripts/smoke/brew-realbrew-smoke.sh

set -euo pipefail

# ---------------------------------------------------------------------------
# Helpers
# ---------------------------------------------------------------------------

phase() { echo; echo "==> [brew-smoke] $*"; }
fail()  { echo "FAIL: $*" >&2; exit 1; }

# ---------------------------------------------------------------------------
# Guard: brew must be present. On the linux matrix leg it is absent → no-op.
# ---------------------------------------------------------------------------

if ! command -v brew >/dev/null 2>&1; then
  echo "==> [brew-smoke] brew absent on this host, skipping (no-op)."
  exit 0
fi

# Formula and cask under test. `hello` is a tiny, dependency-light GNU formula.
# The cask leg is BEST-EFFORT (warn-only) since cask installs can require
# privileges / network that a runner may lack; the formula leg is STRICT.
FORMULA="hello"
CASK="cask:gnu-typist" # tiny; cask leg is warn-only regardless of outcome
# A second tiny formula, installed in a LATER generation, so the rollback phase
# (below) has a generation to roll back PAST. Its install is best-effort: if it
# does not take, the rollback phase is skipped with a warning.
FORMULA2="tree"
# Two invented apps, which this script makes, for the capture phase. The first lies in
# the folder of apps as from a web page. The second comes from a cask in a tap of our own.
NOTES_ID="org.example.endstate-smoke-notes"
VIEWER_ID="org.example.endstate-smoke-viewer"
VIEWER_TAP="endstate-smoke/local"
VIEWER_CASK="${VIEWER_TAP}/endstate-smoke-viewer"
VIEWER_TAP_DIR="$(brew --repository)/Library/Taps/endstate-smoke/homebrew-local"

# ---------------------------------------------------------------------------
# Temp dirs — isolated HOME and ENDSTATE_ROOT; cleaned on exit.
# ---------------------------------------------------------------------------

TMP_ROOT="$(mktemp -d)"
TMP_ROOT="$(cd "$TMP_ROOT" && pwd -P)"
SMOKE_HOME="${TMP_ROOT}/home"
SMOKE_STATE="${TMP_ROOT}/endstate-root"
SMOKE_BIN="${TMP_ROOT}/bin"
SMOKE_MANIFEST="${TMP_ROOT}/manifest.jsonc"
CAPTURE_OUT="${TMP_ROOT}/captured.zip"
CAPTURE_MANIFEST="${TMP_ROOT}/captured-manifest.jsonc"

mkdir -p "${SMOKE_HOME}" "${SMOKE_STATE}" "${SMOKE_BIN}"

cleanup() {
  echo
  echo "==> [brew-smoke] cleanup: uninstalling ${FORMULA}/${FORMULA2} and removing ${TMP_ROOT}"
  brew uninstall --formula "${FORMULA}" >/dev/null 2>&1 || true
  brew uninstall --formula "${FORMULA2}" >/dev/null 2>&1 || true
  brew uninstall --cask --force "${VIEWER_CASK}" >/dev/null 2>&1 || true
  brew untap --force "${VIEWER_TAP}" >/dev/null 2>&1 || true
  rm -rf "${VIEWER_TAP_DIR}" "${TMP_ROOT}"
}
trap cleanup EXIT

# Ensure a clean starting point (neither formula may be pre-installed).
brew uninstall --formula "${FORMULA}" >/dev/null 2>&1 || true
brew uninstall --formula "${FORMULA2}" >/dev/null 2>&1 || true

# ---------------------------------------------------------------------------
# Phase 1: Build the engine binary
# ---------------------------------------------------------------------------

phase "Building engine binary"

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
ENGINE_BIN="${SMOKE_BIN}/endstate"

(cd "${REPO_ROOT}/go-engine" && go build -o "${ENGINE_BIN}" ./cmd/endstate)
echo "    built: ${ENGINE_BIN}"

# ---------------------------------------------------------------------------
# Phase 2: Write a manifest with a driver:"brew" formula + a tiny cask
#
# The realizer (nix) lane is exercised by hm-realnix-smoke.sh; here apps: is
# brew-only so the brew lane is the focus. The engine routes each by its
# driver field: the realizer owns the (empty) default lane, the brew driver
# owns these two apps.
# ---------------------------------------------------------------------------

phase "Writing smoke manifest"

cat > "${SMOKE_MANIFEST}" << MANIFEST
{
  "version": 1,
  "name": "brew-smoke",
  "apps": [
    { "id": "${FORMULA}", "displayName": "${FORMULA}", "driver": "brew", "refs": { "darwin": "${FORMULA}" } },
    { "id": "gnu-typist", "displayName": "gnu-typist", "driver": "brew", "refs": { "darwin": "${CASK}" } }
  ]
}
MANIFEST

echo "    manifest: ${SMOKE_MANIFEST}"

export HOME="${SMOKE_HOME}"
export ENDSTATE_ROOT="${SMOKE_STATE}"

# ---------------------------------------------------------------------------
# Phase 3: apply --json (formula leg STRICT, cask leg best-effort)
# ---------------------------------------------------------------------------

phase "Running: endstate apply --manifest ... --json"

APPLY_OUT="${TMP_ROOT}/apply-out.json"

# The cask leg may fail in a sandboxed runner; we do NOT let that fail the whole
# apply assertion — we assert the FORMULA specifically below.
"${ENGINE_BIN}" apply --manifest "${SMOKE_MANIFEST}" --json 2>&1 | tee "${APPLY_OUT}" || {
  echo "    apply exited non-zero (cask leg may have failed); inspecting formula result below."
}

echo "    apply output written to ${APPLY_OUT}"

# STRICT: the formula must be installed or present after apply.
if grep -q "\"id\":\"${FORMULA}\"" "${APPLY_OUT}" && grep -Eq "\"status\":\"(installed|present)\"" "${APPLY_OUT}"; then
  echo "    PASS: ${FORMULA} reported installed/present by apply"
else
  echo "    --- apply output ---"; cat "${APPLY_OUT}"; echo "    --- end ---"
  fail "Formula ${FORMULA} was not reported installed/present by apply."
fi

# Cross-check with brew directly (the real-output anchor).
if brew list --formula "${FORMULA}" >/dev/null 2>&1; then
  echo "    PASS: brew list confirms ${FORMULA} is installed"
else
  fail "brew list does not show ${FORMULA} after apply — install did not take."
fi

# ---------------------------------------------------------------------------
# Phase 4: capture --json (round-trip — the bundle's manifest must carry the
# brew app with driver:"brew" and the formula ref).
# ---------------------------------------------------------------------------

phase "Making an app without a package, and a cask with an app"

# make_app FOLDER NAME IDENTIFIER
make_app() {
  mkdir -p "$1/$2.app/Contents"
  cat > "$1/$2.app/Contents/Info.plist" << PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>$3</string>
<key>CFBundleName</key><string>$2</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>1.0</string>
</dict></plist>
PLIST
}

SMOKE_APPS="${SMOKE_HOME}/Applications"
make_app "${SMOKE_APPS}" "Endstate Smoke Notes" "${NOTES_ID}"
make_app "${TMP_ROOT}/viewer" "Endstate Smoke Viewer" "${VIEWER_ID}"
(cd "${TMP_ROOT}/viewer" && zip -qr "${TMP_ROOT}/viewer.zip" .)
mkdir -p "${VIEWER_TAP_DIR}/Casks"
cat > "${VIEWER_TAP_DIR}/Casks/endstate-smoke-viewer.rb" << CASKFILE
cask "endstate-smoke-viewer" do
  version "1.0"
  sha256 "$(shasum -a 256 "${TMP_ROOT}/viewer.zip" | cut -d' ' -f1)"
  url "file://${TMP_ROOT}/viewer.zip"
  name "Endstate Smoke Viewer"
  desc "Invented app of the smoke test"
  homepage "https://example.org/"
  app "Endstate Smoke Viewer.app"
end
CASKFILE

# A Homebrew that trusts only known taps has to trust this one. An older one has no such command.
brew trust --cask "${VIEWER_CASK}" >/dev/null 2>&1 || true
VIEWER_INSTALLED=no
if brew install --cask --appdir="${SMOKE_APPS}" "${VIEWER_CASK}" && [[ -d "${SMOKE_APPS}/Endstate Smoke Viewer.app" ]]; then
  VIEWER_INSTALLED=yes
else
  # The runner decides whether a cask can be installed, so this part alone is best-effort.
  echo "::warning::brew-smoke: the cask ${VIEWER_CASK} was not installed, so its row is not checked."
fi

phase "Running: endstate capture --json"

CAPTURE_STDOUT="${TMP_ROOT}/capture-out.json"

"${ENGINE_BIN}" capture --out "${CAPTURE_OUT}" --json 2>&1 | tee "${CAPTURE_STDOUT}" || {
  fail "endstate capture exited non-zero. Output above."
}

if [[ ! -f "${CAPTURE_OUT}" ]]; then
  fail "capture did not write ${CAPTURE_OUT}."
fi

if ! unzip -p "${CAPTURE_OUT}" manifest.jsonc > "${CAPTURE_MANIFEST}"; then
  fail "capture bundle does not contain a readable manifest.jsonc."
fi

echo "    --- captured manifest ---"; cat "${CAPTURE_MANIFEST}"; echo "    --- end ---"

# The captured manifest MUST contain an app with "driver":"brew" and the formula
# ref — proving the brew capture lane ran and the round-trip survives.
if grep -q '"driver": *"brew"' "${CAPTURE_MANIFEST}" && grep -q "\"darwin\": *\"${FORMULA}\"" "${CAPTURE_MANIFEST}"; then
  echo "    PASS: captured manifest round-trips ${FORMULA} as a driver:brew app"
else
  fail "Captured manifest does not contain the brew-driver ${FORMULA} app — capture round-trip failed."
fi

# An app without a package has its row, and the app of a cask stands there once, as the cask.
python3 - "${CAPTURE_MANIFEST}" "${NOTES_ID}" "${VIEWER_ID}" "${VIEWER_CASK}" "${VIEWER_INSTALLED}" << 'CHECK' || fail "The captured manifest does not have the apps of this Mac as expected."
import json, sys

path, notes, viewer, cask, installed = sys.argv[1:]
with open(path, encoding="utf-8") as file:
    apps = json.load(file)["apps"]
found = [app for app in apps if app["id"] == notes]
if len(found) != 1 or found[0].get("seenSource") != "other" or found[0]["manual"]["verifyPath"] != "${home}/Applications/Endstate Smoke Notes.app":
    sys.exit("the app without a package has the rows %s" % found)
print("    PASS: the app without a package has one row with the source other")
if installed == "yes":
    rows = [app for app in apps if app.get("refs", {}).get("darwin") == "cask:" + cask]
    beside = [app for app in apps if app["id"].startswith(viewer) or "Endstate Smoke Viewer" in app.get("manual", {}).get("verifyPath", "")]
    if len(rows) != 1 or beside:
        sys.exit("the cask has the rows %s, and beside it there is %s" % (rows, beside))
    print("    PASS: the cask with an app has one row, and its app has none")
CHECK

# ---------------------------------------------------------------------------
# Phase 5: best-effort brew rollback composed with the native (Nix) rollback.
#
# The macOS runner has BOTH brew and Nix, so RunRollback takes the realizer path
# and the brew uninstall lane runs alongside it. Generations (fresh
# ENDSTATE_ROOT): apply (Phase 3) wrote brew generation 1 (${FORMULA}); this
# apply writes brew generation 2 (${FORMULA2}). `rollback --to 1 --confirm`
# uninstalls generation 2's additions (${FORMULA2}) and leaves generation 1
# (${FORMULA}) intact.
#
# The second install is BEST-EFFORT: if ${FORMULA2} does not install, the
# rollback assertion is skipped with a warning rather than failing the smoke.
# ---------------------------------------------------------------------------

phase "Installing a second formula (${FORMULA2}) in a later generation"

ROLLBACK_MANIFEST="${TMP_ROOT}/manifest-rollback.jsonc"
cat > "${ROLLBACK_MANIFEST}" << MANIFEST2
{
  "version": 1,
  "name": "brew-smoke-rollback",
  "apps": [
    { "id": "${FORMULA}", "displayName": "${FORMULA}", "driver": "brew", "refs": { "darwin": "${FORMULA}" } },
    { "id": "${FORMULA2}", "displayName": "${FORMULA2}", "driver": "brew", "refs": { "darwin": "${FORMULA2}" } }
  ]
}
MANIFEST2

"${ENGINE_BIN}" apply --manifest "${ROLLBACK_MANIFEST}" --json >/dev/null 2>&1 || true

if ! brew list --formula "${FORMULA2}" >/dev/null 2>&1; then
  echo "    WARN: ${FORMULA2} did not install; skipping the rollback assertion (best-effort)."
else
  phase "Running: endstate rollback --to 1 --confirm --json (brew lane composed with native)"

  ROLLBACK_OUT="${TMP_ROOT}/rollback-out.json"
  "${ENGINE_BIN}" rollback --to 1 --confirm --json 2>&1 | tee "${ROLLBACK_OUT}" || {
    echo "    --- rollback output ---"; cat "${ROLLBACK_OUT}"; echo "    --- end ---"
    fail "endstate rollback exited non-zero."
  }

  # STRICT: the later formula must be uninstalled; the target-generation formula must remain.
  if brew list --formula "${FORMULA2}" >/dev/null 2>&1; then
    fail "${FORMULA2} is still installed after 'rollback --to 1' — the brew rollback lane did not uninstall it."
  fi
  echo "    PASS: ${FORMULA2} was uninstalled by rollback"

  if brew list --formula "${FORMULA}" >/dev/null 2>&1; then
    echo "    PASS: ${FORMULA} (generation 1) survived the rollback"
  else
    fail "${FORMULA} was uninstalled by 'rollback --to 1' — generation 1 should have survived."
  fi

  # The rollback envelope should report the removed ref.
  if grep -q "\"${FORMULA2}\"" "${ROLLBACK_OUT}"; then
    echo "    PASS: rollback output reports ${FORMULA2} among the removed refs"
  else
    echo "    --- rollback output ---"; cat "${ROLLBACK_OUT}"; echo "    --- end ---"
    fail "rollback output does not report ${FORMULA2} as a removed ref."
  fi
fi

# ---------------------------------------------------------------------------
# Done
# ---------------------------------------------------------------------------

phase "Brew smoke PASSED"
