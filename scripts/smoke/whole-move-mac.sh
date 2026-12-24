#!/usr/bin/env bash
# Move a whole setup between hosted computers and write down what happens.
#
# This is a measurement, not a gate: a step that fails is a row in the table and
# the next step runs all the same. Every setting and every login here is invented.
# It installs programs and writes settings, so it runs on hosted runners only.
#
# Usage: whole-move-mac.sh <leg>
#   first-mac      install apps, make settings, capture
#   first-linux    the same on Linux
#   first-windows  the same on Windows
#   second-mac     bootstrap, preview, apply, verify, change, undo
#   received       take the saves of the other systems (Mac and Linux)
#   first-opening  what macOS says about the unsigned program
#   desktop        what a build of the desktop app is, and whether it starts
#
# Written for bash 3.2, which is the bash of macOS.
set -uo pipefail

leg="${1:?Name the leg}"
if [ "${RUNNER_ENVIRONMENT:-}" != github-hosted ]; then
  echo "This installs programs, so it runs on a hosted runner only." >&2
  exit 1
fi

work="$RUNNER_TEMP/move"
said="$work/said"        # the full answers
saves="$work/saves"      # what goes to the next computer
incoming="$RUNNER_TEMP/incoming"
rows="$work/rows.md"
mkdir -p "$said" "$saves"
: > "$rows"
cd "$work" || exit 1
unset ENDSTATE_ROOT ENDSTATE_STATE_ROOT
export HOMEBREW_NO_AUTO_UPDATE=1 HOMEBREW_NO_ENV_HINTS=1 HOMEBREW_NO_INSTALL_CLEANUP=1

login='INVENTED-LOGIN-7c1d'
# The home folder in the form that this system's own programs write.
case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) os=windows ;;
esac

# --- Writing down ----------------------------------------------------------

# row <works|breaks|look> <what> <the words or values that show it>
row() {
  local text
  text="$(printf '%s' "$3" | tr '\n\r\t' '   ' | tr -s ' ' | sed 's/|/\\|/g' | cut -c 1-900)"
  printf '| %s | %s | %s |\n' "$1" "$2" "$text" >> "$rows"
  printf '[%s] %s: %s\n' "$1" "$2" "$text"
}

finish() {
  {
    echo "### $leg on $(uname -sm)"
    echo
    echo '| Result | What | Shown by |'
    echo '|---|---|---|'
    cat "$rows"
  } >> "$GITHUB_STEP_SUMMARY"
  echo '===== rows ====='
  cat "$rows"
  # The answers go to the next reader. Nothing in them is private.
  echo "breaks: $(grep -c '^| breaks' "$rows")"
}
trap finish EXIT

# say <name> <command...>: run it without input, keep both streams, print the end.
say() {
  local name="$1"
  shift
  "$@" < /dev/null > "$said/$name.out" 2> "$said/$name.err"
  status=$?
  echo "::group::$name (exit $status): $*"
  head -c 6000 "$said/$name.out"
  echo
  echo '--- stderr'
  head -c 3000 "$said/$name.err"
  echo '::endgroup::'
  return 0
}

# ask <name> <endstate arguments...>: once for a person and nothing else changed.
ask() {
  local name="$1"
  shift
  say "$name" "$cli" "$@"
}

# words <name>: what a person reads.
words() { cat "$said/$1.err" "$said/$1.out" 2> /dev/null | head -c 2000; }

# unpack <zip> <folder>: hosted Windows has 7z and no unzip.
unpack() {
  if [ "$os" = windows ]; then 7z x -y -o"$2" "$1" > /dev/null; else unzip -q "$1" -d "$2"; fi
}

# answer <name> <filter>: a value of a JSON answer, or a short word for "not JSON".
answer() { jq -rc "$2" "$said/$1.out" 2> /dev/null || printf 'no JSON answer: %s' "$(words "$1" | head -c 500)"; }

error_of() { answer "$1" '.error | "\(.code): \(.message) \(.remediation // "")"'; }

# judge <name> <what> [filter]: works when the answer succeeded.
judge() {
  local filter="${3:-.data | keys}"
  if [ "$status" -eq 0 ] && [ "$(answer "$1" .success)" = true ]; then
    row works "$2" "$(answer "$1" "$filter")"
  else
    row breaks "$2" "exit $status; $(error_of "$1")"
  fi
}

per_app='[.data.actions[]? | "\(.id): \(.status)\(if (.reason // "") != "" then " (" + .reason + ")" else "" end)"] | join("; ")'
app_words='[.data.actions[]? | select((.message // "") != "") | "\(.id): \(.message)"] | join("; ")'
settings_words='[.data.settings[]? | "\(.id): \(.status)\(if (.reason // "") != "" then " (" + .reason + ")" else "" end)"] | join("; ")'
checks='"\(.data.summary | tostring) " + ([.data.results[]? | select(.status != "pass") | "\(.id // .ref // .type): \(.status) \(.reason // "") \(.message // "")"] | join("; "))'

digest() {
  if command -v shasum > /dev/null 2>&1; then shasum -a 256 "$1" | cut -d ' ' -f 1; else sha256sum "$1" | cut -d ' ' -f 1; fi
}
digest_or_none() { if [ -f "$1" ]; then digest "$1"; else echo none; fi; }

# same <what> <file> <digest before>
same() {
  local now
  now="$(digest_or_none "$2")"
  if [ "$now" = "$3" ]; then row works "$1" "same bytes: $now"; else row breaks "$1" "was $3, is $now"; fi
}

# --- The program, as a person gets it ---------------------------------------

get_endstate() {
  local arch archive base
  case "$(uname -m)" in arm64 | aarch64) arch=arm64 ;; *) arch=amd64 ;; esac
  base="https://github.com/$GITHUB_REPOSITORY/releases/latest/download"
  mkdir -p distribution
  if [ "$os" = windows ]; then
    archive=endstate-windows-amd64.zip
    curl -sSfL -o "$archive" "$base/$archive" && unpack "$archive" distribution
    cli="$work/distribution/endstate.exe"
  else
    archive="endstate-$os-$arch.tar.gz"
    curl -sSfL -o "$archive" "$base/$archive"
    curl -sSfL -o "$archive.sha256" "$base/$archive.sha256"
    if [ "$(digest "$archive")" = "$(cat "$archive.sha256")" ]; then
      row works 'the archive has the published checksum' "$archive"
    else
      row breaks 'the archive has the published checksum' "$archive"
    fi
    tar -xzf "$archive" -C distribution
    cli="$work/distribution/endstate"
  fi
  if [ "$os" = darwin ]; then
    # The readme names sha256sum for Linux. Does a Mac have it, too?
    row look 'sha256sum, which the Linux part of the readme names' "$(command -v sha256sum || echo 'not there; a Mac has shasum')"
  fi
  ask bootstrap bootstrap --json
  judge bootstrap 'bootstrap' '.data'
  if [ "$os" != windows ]; then
    cli="$(answer bootstrap '.data.shimPath')"
    [ -x "$cli" ] || cli="$work/distribution/endstate"
    ask bootstrap-person bootstrap
    row look 'bootstrap, for a person' "exit $status; $(words bootstrap-person)"
    # A new terminal has the login files and nothing of this job.
    # shellcheck disable=SC2016
    say fresh-shell env -i HOME="$HOME" "$([ "$os" = darwin ] && echo /bin/zsh || echo /bin/bash)" -lic 'command -v endstate || { echo "endstate: not found"; echo "$PATH"; exit 1; }'
    if [ "$status" -eq 0 ]; then row works 'a new terminal finds endstate' "$(words fresh-shell)"; else row breaks 'a new terminal finds endstate' "$(words fresh-shell)"; fi
  fi
  ask capabilities capabilities --json
  judge capabilities 'capabilities' '.data | {platform, features: (.features // {} | with_entries(select(.value | type == "boolean")))}'
  ask doctor doctor --json
  judge doctor 'doctor' '.data'
}

# --- Settings that one can recognise -----------------------------------------

editor_settings() { # <file> <size>
  mkdir -p "$(dirname "$1")"
  printf '{\n  // written by the test\n  "editor.fontSize": %s,\n  "editor.wordWrap": "on",\n  "editor.tabSize": 3,\n  "workbench.colorTheme": "Example Dusk",\n  "http.proxyAuthorization": "Basic %s"\n}\n' "$2" "$login" > "$1"
}

# A database of the editor holds sign-ins. The bytes are invented.
sign_in_store() { # <folder of the editor's user files>
  mkdir -p "$1/globalStorage"
  printf 'SQLite format 3\000 example.auth %s' "$login" > "$1/globalStorage/state.vscdb"
}

make_settings() {
  case "$os" in
    darwin)
      support="$HOME/Library/Application Support"
      code="$support/Code/User" codium="$support/VSCodium/User"
      ;;
    linux)
      code="$HOME/.config/Code/User" codium="$HOME/.var/app/com.vscodium.codium/config/VSCodium/User"
      ;;
    windows)
      code="$APPDATA/Code/User" codium="$APPDATA/VSCodium/User"
      ;;
  esac
  editor_settings "$code/settings.json" 17
  editor_settings "$codium/settings.json" 18
  sign_in_store "$code"
  sign_in_store "$codium"
  printf '[\n  { "key": "ctrl+alt+j", "command": "workbench.action.togglePanel" }\n]\n' > "$codium/keybindings.json"
  if [ "$os" != windows ]; then
    mkdir -p "$HOME/.config/zed"
    printf '{\n  "buffer_font_size": 19,\n  "soft_wrap": "editor_width",\n  "tab_size": 3\n}\n' > "$HOME/.config/zed/settings.json"
  fi
  git config --global user.name 'Example Person'
  git config --global alias.example-alias 'status --short'
  printf 'https://example:%s@example.invalid\n' "$login" > "$HOME/.git-credentials"
  if [ "$os" = darwin ]; then
    # Two apps for which the catalogue has no place on a Mac.
    defaults write com.knollsoft.Rectangle gapSize -float 11
    mkdir -p "$support/obsidian"
    printf '{"vaults":{"example":{"path":"/Users/Shared/Example","open":true}}}\n' > "$support/obsidian/obsidian.json"
  fi
}

# look_into <save> <label>: what a save holds, and that the login is not in it.
look_into() {
  local name="$2" folder="$work/open-$2" found
  if [ ! -s "$1" ]; then
    row breaks "$name: there is a save" 'no file'
    return
  fi
  rm -rf "$folder"
  mkdir "$folder"
  unpack "$1" "$folder"
  (cd "$folder" && find . -type f | sort) > "$said/$name.files"
  echo "::group::$name holds"
  cat "$said/$name.files"
  head -c 9000 "$folder/manifest.jsonc"
  echo '::endgroup::'
  if grep -rqaF "$login" "$folder"; then
    row breaks "$name: the invented login is not in the save" "$(cd "$folder" && grep -rlaF "$login" .)"
  else
    row works "$name: the invented login is not in the save" "$(wc -l < "$said/$name.files" | tr -d ' ') files searched"
  fi
  # The engine writes a readable JSON, so the settings can be read as text here.
  found="$(grep -Eo '"(editor.fontSize|editor.wordWrap|editor.tabSize|buffer_font_size)"' "$folder/manifest.jsonc" | sort | uniq -c | tr -s ' ' | tr '\n' ';')"
  if [ -n "$found" ]; then
    row works "$name: it has values of the editors" "$found"
  else
    row breaks "$name: it has values of the editors" "none of the font size, wrap and tab size; files: $(grep -v manifest "$said/$name.files" | head -20)"
  fi
  if [ -d "$folder/configs" ]; then
    row works "$name: it has settings files" "$(cd "$folder" && find configs -type f | head -40)"
  else
    row look "$name: it has settings files" 'no configs folder'
  fi
}

# captures <label> <arguments...>: one save, for a person and for a program.
capture_as() {
  local label="$1"
  shift
  ask "$label" capture "$@" --out "$saves/$label.endstate" --json
  judge "$label" "$label: capture $*" '{apps: (.data.appsIncluded | length), warnings: [.data.warnings[]? | "\(.code): \(.message)"]}'
  if [ -s "$saves/$label.endstate" ]; then look_into "$saves/$label.endstate" "$label"; fi
}

# --- Commands that are switched off on a Mac ----------------------------------

switched_off() {
  local file="$1" command name
  while IFS= read -r command; do
    name="off-$(printf '%s' "$command" | tr -c 'a-z\n' '-' | cut -c 1-40)"
    # The words are split on purpose: each line is one command without quotes.
    # shellcheck disable=SC2086
    ask "$name" ${command/FILE/$file}
    row look "endstate $command, for a person" "exit $status; $(words "$name")"
    # shellcheck disable=SC2086
    ask "$name-json" ${command/FILE/$file} --json
    row look "endstate $command, for the app" "exit $status; $(error_of "$name-json")"
  done << 'COMMANDS_END'
schedule status
schedule enable --manifest FILE
schedule run
schedule disable
updates
install-updates
saves list
saves keep --manifest FILE
COMMANDS_END
}

# --- A catalogue that names the Mac packages ----------------------------------

# The four editors have a place for their settings on a Mac, but no Mac package.
# This copy of the catalogue names it, so that one run also shows what comes after.
name_mac_packages() {
  local id cask file
  named="$work/named"
  [ -d "$named" ] && return
  cp -R distribution "$named"
  while read -r id cask; do
    file="$named/modules/apps/$id/module.jsonc"
    sed "s|^  \"platforms\": {|  \"platforms\": { \"darwin\": { \"class\": \"exact\", \"install\": { \"driver\": \"brew\", \"ref\": \"cask:$cask\" } },|" "$file" > "$file.new"
    mv "$file.new" "$file"
    grep -q "cask:$cask" "$file" || row breaks "test: name the Mac package of $id" 'the module has another form'
  done << 'CASKS_END'
vscode visual-studio-code
vscodium vscodium
zed zed
cursor cursor
CASKS_END
}
with_named() { ENDSTATE_ROOT="$named" ENDSTATE_STATE_ROOT="$work/named-state" "$cli" "$@"; }

# --- Legs ----------------------------------------------------------------------

first_mac() {
  row look 'the computer' "$(sw_vers -productVersion) $(uname -m); $(brew --version | head -1)"
  row look 'casks that the runner has already' "$(brew list --cask | tr '\n' ' ')"
  row look 'apps that the runner has already' "$(ls /Applications | tr '\n' ' ')"
  row look 'Nix on the runner' "$(command -v nix || echo 'not there')"
  get_endstate

  local app
  for app in hello tree; do
    say "brew-$app" brew install --formula "$app"
    [ "$status" -eq 0 ] || row breaks "test: brew installs $app" "$(tail -3 "$said/brew-$app.err")"
  done
  for app in visual-studio-code vscodium zed rectangle obsidian; do
    say "brew-$app" brew install --cask "$app"
    [ "$status" -eq 0 ] || row breaks "test: brew installs $app" "$(tail -3 "$said/brew-$app.err")"
  done
  make_settings

  # The plain command is the one that a person types.
  ask plain-person capture --out "$saves/plain-person.endstate"
  row look 'capture, for a person' "exit $status; $(words plain-person)"
  capture_as plain
  capture_as brew-only --driver brew
  capture_as brew-portable --driver brew --portable
  capture_as brew-share --driver brew --share
  # The save that goes on is the best that this release makes.
  cp "$saves/brew-only.endstate" "$saves/from-mac.endstate" 2> /dev/null

  name_mac_packages
  say named-capture with_named capture --driver brew --out "$saves/from-mac-named.endstate" --json
  judge named-capture 'with the Mac packages named: capture' '{apps: (.data.appsIncluded | length), warnings: [.data.warnings[]? | "\(.code): \(.message)"]}'
  look_into "$saves/from-mac-named.endstate" named-save

  switched_off "$saves/from-mac.endstate"
}

first_linux() {
  get_endstate
  sudo apt-get update -q > /dev/null
  sudo apt-get install -y -q --no-install-recommends flatpak ripgrep > /dev/null
  cat > setup.jsonc << 'SETUP_END'
{ "version": 1, "name": "example", "apps": [
  { "id": "vscodium", "driver": "flatpak", "refs": { "linux": "com.vscodium.codium" } },
  { "id": "obsidian", "driver": "flatpak", "refs": { "linux": "md.obsidian.Obsidian" } }
] }
SETUP_END
  ask install apply --manifest setup.jsonc --bootstrap-backends --json
  judge install 'install two Flatpaks' "$per_app"
  make_settings
  capture_as from-linux
}

first_windows() {
  get_endstate
  cat > setup.jsonc << 'SETUP_END'
{ "version": 1, "name": "example", "apps": [
  { "id": "vscodium", "refs": { "windows": "VSCodium.VSCodium" } },
  { "id": "notepad", "refs": { "windows": "Notepad++.Notepad++" } },
  { "id": "obsidian", "refs": { "windows": "Obsidian.Obsidian" } }
] }
SETUP_END
  ask install apply --manifest setup.jsonc --no-bootstrap --json
  judge install 'install three apps with WinGet' "$per_app"
  make_settings
  capture_as from-windows --exclude-store-apps
}

# receive <save> <label> [named]: preview, install with settings, check.
receive() {
  local save="$1" label="$2" run=(ask) how='' counts
  if [ ! -s "$save" ]; then
    row breaks "$label: the save arrived" 'no file'
    return
  fi
  if [ "${3:-}" = named ]; then
    run=(named_ask)
    how=' (Mac packages named)'
  fi
  "${run[@]}" "$label-plan-person" plan --manifest "$save"
  row look "$label$how: plan, for a person" "exit $status; $(words "$label-plan-person")"
  "${run[@]}" "$label-plan" plan --manifest "$save" --show-left-out --json
  judge "$label-plan" "$label$how: plan" '.data | del(.manifest) | tostring | .[0:850]'
  "${run[@]}" "$label-preview" apply --manifest "$save" --no-bootstrap --enable-restore --dry-run --json
  judge "$label-preview" "$label$how: preview" "$per_app"
  "${run[@]}" "$label-apply" apply --manifest "$save" --no-bootstrap --enable-restore --json
  judge "$label-apply" "$label$how: apply with settings, by app" "$per_app"
  # A run that brings nothing still succeeds, so count what arrived.
  counts="$(answer "$label-apply" '[.data.actions[]?.status] | group_by(.) | map("\(length) \(.[0])") | join(", ")')"
  case "$counts" in
    *installed* | *present*) row works "$label$how: something arrived" "$counts; $(answer "$label-apply" '[.data.actions[]? | select(.status == "installed") | .id] | join(", ")')" ;;
    *) row breaks "$label$how: something arrived" "$counts" ;;
  esac
  row look "$label$how: apply, its words about apps" "$(answer "$label-apply" "$app_words")"
  row look "$label$how: apply, its answer about settings" "$(answer "$label-apply" "$settings_words")"
  row look "$label$how: apply, warnings" "$(answer "$label-apply" '[.data.warnings[]? | "\(.code): \(.message)"] | join("; ")')"
  "${run[@]}" "$label-verify" verify --manifest "$save" --json
  judge "$label-verify" "$label$how: verify" "$checks"
}
named_ask() {
  local name="$1"
  shift
  say "$name" with_named "$@"
}

value_of() { # <settings file> <key>
  if [ -f "$1" ]; then grep -Eo "\"$2\": *[^,}]*" "$1" | head -1 || echo 'the file is there, without the value'; else echo 'no file'; fi
}

second_mac() {
  local support="$HOME/Library/Application Support" run_id person_code codium_file before_code
  codium_file="$support/VSCodium/User/settings.json"
  person_code="$support/Code/User/settings.json"
  # The person has used one editor on this computer already.
  mkdir -p "$(dirname "$person_code")"
  printf '{\n  // my own words\n  "editor.fontSize": 11,\n  "editor.minimap.enabled": false\n}\n' > "$person_code"
  before_code="$(digest "$person_code")"
  get_endstate

  # 1. The save as this release makes it.
  receive "$incoming/from-mac.endstate" mac-save
  local app
  for app in 'Visual Studio Code' VSCodium Zed Rectangle Obsidian; do
    if [ -d "/Applications/$app.app" ]; then row works "$app is installed" "/Applications/$app.app"; else row breaks "$app is installed" 'not in /Applications'; fi
  done
  row look 'font size of VSCodium after apply (18 was saved)' "$(value_of "$codium_file" editor.fontSize)"
  row look 'font size of VS Code after apply (17 was saved, 11 was here)' "$(value_of "$person_code" editor.fontSize)"
  row look 'Rectangle after apply (11 was saved)' "$(defaults read com.knollsoft.Rectangle gapSize 2>&1)"
  run_id="$(answer mac-save-apply .data.stateRunId)"
  ask mac-again apply --manifest "$incoming/from-mac.endstate" --no-bootstrap --enable-restore --json
  judge mac-again 'apply a second time changes nothing' '.data.summary'
  undo_run "$run_id" mac-save "$incoming/from-mac.endstate"
  for app in VSCodium Rectangle; do
    if [ -d "/Applications/$app.app" ]; then row breaks "undo removed $app" 'still in /Applications'; else row works "undo removed $app" 'gone'; fi
  done
  same 'the settings of VS Code after undo' "$person_code" "$before_code"

  # 2. The same with the Mac packages named in a copy of the catalogue.
  name_mac_packages
  receive "$incoming/from-mac-named.endstate" named-save named
  row look 'named: font size of VSCodium after apply (18 was saved)' "$(value_of "$codium_file" editor.fontSize)"
  row look 'named: font size of VS Code after apply (17 was saved, 11 was here)' "$(value_of "$person_code" editor.fontSize)"
  if grep -q 'my own words' "$person_code"; then row works 'named: the comment of the person is still there' 'yes'; else row breaks 'named: the comment of the person is still there' 'no'; fi
  # The person changes one value after the move.
  if [ -f "$codium_file" ]; then
    sed 's/"editor.fontSize": *18/"editor.fontSize": 25/' "$codium_file" > changed.json && cp changed.json "$codium_file"
    named_ask named-changed verify --manifest "$incoming/from-mac-named.endstate" --json
    row look 'named: verify after a change by hand (25)' "$(answer named-changed "$checks")"
  fi
  run_id="$(answer named-save-apply .data.stateRunId)"
  named_ask named-undo-preview rollback --run-id "$run_id" --enable-restore --dry-run --json
  judge named-undo-preview 'named: preview of the undo' '.data'
  named_ask named-undo rollback --run-id "$run_id" --enable-restore --confirm --json
  judge named-undo 'named: undo' '.data'
  same 'named: the settings of VS Code after undo' "$person_code" "$before_code"
  row look 'named: VSCodium after undo, which has a change by hand' "$(value_of "$codium_file" editor.fontSize)"
  named_ask named-after verify --manifest "$incoming/from-mac-named.endstate" --json
  row look 'named: verify after undo' "$(answer named-after "$checks")"

  # 3. Whole files, which a setup can name itself.
  whole_files
}

undo_run() { # <run> <label> <save>
  ask "$2-undo-preview" rollback --run-id "$1" --enable-restore --dry-run --json
  judge "$2-undo-preview" "$2: preview of the undo" '.data'
  ask "$2-undo" rollback --run-id "$1" --enable-restore --confirm --json
  judge "$2-undo" "$2: undo" '.data'
  ask "$2-after" verify --manifest "$3" --json
  row look "$2: verify after undo" "$(answer "$2-after" "$checks")"
}

whole_files() {
  local place="$HOME/Library/Application Support/Example Viewer" plist="$HOME/Library/Preferences/org.example.viewer.plist" before_file before_list saved
  mkdir -p "$place" files-setup/files
  printf 'mode = mine\n' > "$place/viewer.conf"
  before_file="$(digest "$place/viewer.conf")"
  printf 'mode = saved\nname = "Grüße, 你好"\n' > files-setup/files/viewer.conf
  printf 'extra\n' > files-setup/files/extra.conf
  # The preferences system of macOS keeps values in memory beside the file.
  defaults write org.example.viewer size -int 1
  saved="$work/other.plist"
  defaults write "$saved" size -int 2
  sleep 2
  cp "$saved" files-setup/files/viewer.plist 2> /dev/null || row breaks 'test: make a preference list' 'no file'
  before_list="$(digest_or_none "$plist")"
  cat > files-setup/manifest.jsonc << 'SETUP_END'
{ "version": 1, "name": "example-files", "apps": [], "restore": [
  { "type": "copy", "source": "./files/viewer.conf", "target": "~/Library/Application Support/Example Viewer/viewer.conf", "backup": true },
  { "type": "copy", "source": "./files/extra.conf", "target": "~/Library/Application Support/Example Viewer/new folder/extra.conf", "backup": true },
  { "type": "copy", "source": "./files/viewer.plist", "target": "~/Library/Preferences/org.example.viewer.plist", "backup": true }
] }
SETUP_END
  ask files-preview apply --manifest files-setup/manifest.jsonc --no-bootstrap --enable-restore --dry-run --json
  judge files-preview 'files: preview' '.data | {summary, restoreEntries, warnings}'
  same 'files: the preview changed nothing' "$place/viewer.conf" "$before_file"
  ask files-apply apply --manifest files-setup/manifest.jsonc --no-bootstrap --enable-restore --json
  judge files-apply 'files: apply' '.data | {summary, outcome, warnings}'
  same 'files: a file with a space in its path and letters of other scripts' "$place/viewer.conf" "$(digest files-setup/files/viewer.conf)"
  same 'files: a new file in a new folder' "$place/new folder/extra.conf" "$(digest files-setup/files/extra.conf)"
  same 'files: a preference list' "$plist" "$(digest_or_none files-setup/files/viewer.plist)"
  row look 'files: what the preferences system answers after the copy (2 was restored, 1 was here)' "$(defaults read org.example.viewer size 2>&1)"
  ask files-verify verify --manifest files-setup/manifest.jsonc --json
  row look 'files: verify' "$(answer files-verify "$checks")"
  ask files-revert-preview revert --dry-run --json
  judge files-revert-preview 'files: preview of revert' '.data'
  ask files-revert revert --json
  judge files-revert 'files: revert' '.data'
  same 'files: the old file is back' "$place/viewer.conf" "$before_file"
  same 'files: the new file is gone' "$place/new folder/extra.conf" none
  if [ -d "$place/new folder" ]; then row look 'files: the new folder' 'stays, empty'; else row works 'files: the new folder' 'gone'; fi
  same 'files: the old preference list is back' "$plist" "$before_list"
}

received() {
  get_endstate
  if [ "$os" = linux ]; then
    sudo apt-get update -q > /dev/null
    sudo apt-get install -y -q --no-install-recommends flatpak > /dev/null
    receive "$incoming/from-mac.endstate" mac-to-linux
    name_mac_packages
    receive "$incoming/from-mac-named.endstate" mac-to-linux-named named
    row look 'font size of VSCodium on Linux (18 was saved)' "$(value_of "$HOME/.var/app/com.vscodium.codium/config/VSCodium/User/settings.json" editor.fontSize)"
    return
  fi
  receive "$incoming/from-linux.endstate" linux-to-mac
  receive "$incoming/from-windows.endstate" windows-to-mac
  row look 'font size of VSCodium on the Mac (18 was saved)' "$(value_of "$HOME/Library/Application Support/VSCodium/User/settings.json" editor.fontSize)"
  name_mac_packages
  receive "$incoming/from-windows.endstate" windows-to-mac-named named
  receive "$incoming/from-linux.endstate" linux-to-mac-named named
  row look 'named: font size of VSCodium on the Mac (18 was saved)' "$(value_of "$HOME/Library/Application Support/VSCodium/User/settings.json" editor.fontSize)"

  # A Mac without Nix: what does the program offer, and does its own setup work?
  printf '{ "version": 1, "name": "example", "apps": [ { "id": "hello", "refs": { "darwin": "hello" } } ] }\n' > nix.jsonc
  ask nix-person apply --manifest nix.jsonc
  row look 'an app that needs Nix, for a person who gave no answer yet' "exit $status; $(words nix-person)"
  ask nix-yes apply --manifest nix.jsonc --bootstrap-backends --json
  judge nix-yes 'an app that needs Nix, with consent' "$per_app"
  row look 'an app that needs Nix, with consent: warnings' "$(answer nix-yes '[.data.warnings[]? | "\(.code): \(.message)"] | join("; ")')"
  ask nix-capture capture --out "$saves/with-nix.endstate" --json
  judge nix-capture 'plain capture after Nix is there' '{apps: (.data.appsIncluded | length)}'
}

# with_limit <seconds> <command...>: a window that waits for a person must not hold the job.
with_limit() {
  local limit="$1" job watch code
  shift
  "$@" &
  job=$!
  (sleep "$limit" && kill "$job" 2> /dev/null) &
  watch=$!
  wait "$job"
  code=$?
  kill "$watch" 2> /dev/null
  return "$code"
}

first_opening() {
  get_endstate
  local program="$work/distribution/endstate" folder="$work/from-a-browser"
  say sign codesign -dv --verbose=2 "$program"
  row look 'signature of the program' "$(words sign)"
  say assess spctl --assess --type execute --verbose=4 "$program"
  row look 'what the system check says about the program' "exit $status; $(words assess)"
  row look 'state of the system check on the runner' "$(spctl --status 2>&1)"
  row look 'marks after a download with curl' "$(xattr "$work"/endstate-darwin-*.tar.gz | tr '\n' ' ')"
  # A browser marks its downloads, and Finder passes the mark to what it unpacks.
  mkdir "$folder"
  cp "$program" "$folder/endstate"
  xattr -w com.apple.quarantine "0083;$(printf '%x' "$(date +%s)");Safari;" "$folder/endstate"
  row look 'the mark is on the program' "$(xattr -p com.apple.quarantine "$folder/endstate" 2>&1)"
  say marked with_limit 25 "$folder/endstate" capabilities --json
  if [ "$status" -eq 0 ]; then
    row look 'the program with the mark of a browser starts' "yes, on this runner: $(answer marked .success)"
  else
    row breaks 'the program with the mark of a browser starts' "exit $status; $(words marked)"
  fi
  say marked-log log show --last 2m --style compact --predicate 'process == "syspolicyd" OR process == "CoreServicesUIAgent"'
  row look 'what the system wrote about it' "$(grep -i 'endstate\|notar\|gatekeeper' "$said/marked-log.out" | tail -5)"
}

# The desktop app was built in $DESKTOP by the steps before this one.
desktop() {
  local bundle="$DESKTOP/src-tauri/target/release/bundle" app copy job
  row look 'what the build made' "$(cd "$bundle" 2> /dev/null && find . -maxdepth 2 -mindepth 2 | tr '\n' ' ')"
  app="$(find "$bundle/macos" -maxdepth 1 -name '*.app' 2> /dev/null | head -1)"
  if [ -z "$app" ]; then
    row breaks 'the build makes an app' 'no .app folder'
    return
  fi
  row works 'the build makes an app' "$(basename "$app") $(du -sh "$app" | cut -f 1)"
  row look 'programs in the app' "$(cd "$app/Contents/MacOS" && file ./* | tr '\n' ';')"
  say app-sign codesign -dv --verbose=2 "$app"
  row look 'signature of the app' "$(words app-sign)"
  say app-seal codesign --verify --deep --strict --verbose=2 "$app"
  if [ "$status" -eq 0 ]; then row works 'the signature is whole' "$(words app-seal)"; else row breaks 'the signature is whole' "exit $status; $(words app-seal)"; fi
  say app-assess spctl --assess --type execute --verbose=4 "$app"
  row look 'what the system check says about the app' "exit $status; $(words app-assess)"
  row look 'file types and links that the app takes' "$(plutil -extract CFBundleDocumentTypes json -o - "$app/Contents/Info.plist" 2>&1) $(plutil -extract CFBundleURLTypes json -o - "$app/Contents/Info.plist" 2>&1)"
  row look 'oldest macOS that the app names' "$(plutil -extract LSMinimumSystemVersion raw -o - "$app/Contents/Info.plist" 2>&1)"
  say app-engine "$app/Contents/MacOS/endstate" capabilities --json
  judge app-engine 'the engine inside the app answers' '.cliVersion'

  say app-open open -n "$app"
  sleep 20
  if pgrep -fl "$app/Contents/MacOS" > "$said/app-running.out"; then
    row works 'the app is running 20 seconds after it was opened' "$(words app-running)"
  else
    row breaks 'the app is running 20 seconds after it was opened' "$(words app-open) $(ls "$HOME/Library/Logs/DiagnosticReports" 2>&1)"
  fi
  if screencapture -x "$said/app.png" 2> "$said/app-picture.err"; then row look 'picture of the screen' 'app.png in the answers of this job'; else row look 'picture of the screen' "$(words app-picture)"; fi
  # The programs that this job started, by their number.
  for job in $(pgrep -f "$app/Contents/MacOS"); do kill "$job"; done

  copy="$work/Downloaded.app"
  cp -R "$app" "$copy"
  xattr -w -r com.apple.quarantine "0083;$(printf '%x' "$(date +%s)");Safari;" "$copy"
  say app-marked with_limit 25 open -n "$copy"
  sleep 10
  if pgrep -fl "$copy/Contents/MacOS" > "$said/app-marked-running.out"; then
    row look 'the app with the mark of a browser' "it runs: $(words app-marked-running)"
  else
    row look 'the app with the mark of a browser' "it does not run: exit $status; $(words app-marked)"
  fi
  screencapture -x "$said/app-marked.png" 2> /dev/null
}

case "$leg" in
  first-mac) first_mac ;;
  first-linux) first_linux ;;
  first-windows) first_windows ;;
  second-mac) second_mac ;;
  received) received ;;
  first-opening) first_opening ;;
  desktop) desktop ;;
  *) echo "Unknown leg $leg" >&2; exit 1 ;;
esac
exit 0
