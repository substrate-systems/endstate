#!/usr/bin/env bash
# Move a whole setup onto a Linux system and write down what happens.
#
# Every setting and every login here is invented. The script installs programs
# and writes settings, so it runs only on a hosted Windows runner and on the test
# computers that linux-computer.sh starts. It runs as an ordinary person, who
# types a password when a step needs the administrator.
#
# Usage: whole-move-linux.sh <leg>
#   first-windows  install apps, make settings, save them
#   prepare        what this test itself needs on a test computer
#   first          a Linux computer in use: list its programs and save it
#   bare           a new Linux computer: what it says without Flatpak and Nix
#   visitor        the same computer, for a person who may not be the administrator
#   second         the same computer: take both saves, check, repeat, undo
#   old            a system with an old C library, or another one than glibc
#
# Environment: ENGINE (release tag, empty for the newest), GITHUB_REPOSITORY,
# SYSTEM (name of the test computer), PERSON_PASSWORD, and for "old" IMAGE, the
# container image of the system.
#
# Each finding is one row:
#   works              the step did what it says
#   breaks             it did not, and no contract promises it
#   breaks a contract  it did not, and a contract promises it: the job turns red
#   cannot be known    this test cannot answer it
#   look               a value for the reader
set -uo pipefail

leg="${1:?Name the leg}"
engine="${ENGINE:-}"
if [ "$leg" = first-windows ] || [ "$leg" = old ]; then
  if [ "${RUNNER_ENVIRONMENT:-}" != github-hosted ]; then
    echo 'This installs programs, so it runs on a hosted runner only.' >&2
    exit 1
  fi
  os=windows work="$RUNNER_TEMP/move"
  [ "$leg" = old ] && os=linux
else
  if [ ! -f /etc/endstate-test-computer ] || [ "$(id -u)" -eq 0 ]; then
    echo 'This installs programs, so it runs on a test computer only, and not as root.' >&2
    exit 1
  fi
  os=linux work="$HOME/move"
fi
if [[ -n "$engine" && ! "$engine" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "Name the release as in v1.2.3, not $engine." >&2
  exit 1
fi

said="$work/said"   # the full answers
saves="$work/saves" # what goes to the next computer
rows="$work/rows.md"
mkdir -p "$said" "$saves"
cd "$work" || exit 1
unset ENDSTATE_ROOT ENDSTATE_STATE_ROOT

login='INVENTED-LOGIN-7c1d'
editor=com.vscodium.codium
status=0
limit=600 # seconds for one step
cli=''

# --- Writing down --------------------------------------------------------------

row() { # <result> <what> <the words or values that show it>
  local text
  text="$(printf '%s' "$3" | tr '\n\r\t' '   ' | tr -s ' ' | sed 's/|/\\|/g' | cut -c 1-900)"
  printf '| %s | %s | %s |\n' "$1" "$2" "$text" >> "$rows"
  printf '[%s] %s: %s\n' "$1" "$2" "$text"
}

# held <yes or no> <result when no> <what> <shown by>
held() { if [ "$1" = yes ]; then row works "$3" "$4"; else row "$2" "$3" "$4"; fi; }

yes_if() { if "$@" > /dev/null 2>&1; then echo yes; else echo no; fi; }
yes_unless() { if "$@" > /dev/null 2>&1; then echo no; else echo yes; fi; }

# say <name> <command...>: run it without a terminal, keep both streams, print the start.
say() {
  local name="$1"
  shift
  timeout -k 10 "$limit" "$@" < /dev/null > "$said/$name.out" 2> "$said/$name.err"
  status=$?
  show "$name" "$*"
}

show() { # <name> <command>
  echo "::group::$1 (exit $status): $2"
  head -c 5000 "$said/$1.out"
  echo
  echo '--- stderr'
  head -c 3000 "$said/$1.err"
  echo
  echo '::endgroup::'
}

ask() { # <name> <endstate arguments...>
  local name="$1"
  shift
  say "$name" "$cli" "$@"
}

# ask_in_a_terminal <name> <endstate arguments...>: a person sits there and answers
# each question for the password. The answer of the program goes to the same files.
ask_in_a_terminal() {
  local name="$1"
  shift
  timeout --foreground -k 10 "$limit" python3 "$work/terminal.py" "$said/$name.out" "$said/$name.err" "$cli" "$@" \
    < /dev/null > "$said/$name.terminal" 2>&1
  status=$?
  show "$name" "in a terminal: $cli $*"
  echo '--- the terminal'
  tail -c 3000 "$said/$name.terminal"
}

terminal_program() {
  cat > "$work/terminal.py" << 'PYTHON_END'
import os
import pty
import re
import sys

out, err, *command = sys.argv[1:]
pid, terminal = pty.fork()
if pid == 0:
    for path, stream in ((out, 1), (err, 2)):
        os.dup2(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), stream)
    os.execvp(command[0], command)
seen = b""
while True:
    try:
        data = os.read(terminal, 4096)
    except OSError:  # the program closed the terminal
        break
    if not data:
        break
    sys.stdout.buffer.write(data)
    sys.stdout.buffer.flush()
    seen = (seen + data)[-400:]
    if re.search(rb"assword[^\n]*: ?$", seen):
        os.write(terminal, os.environ["PERSON_PASSWORD"].encode() + b"\n")
        seen = b""
sys.exit(os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1]))
PYTHON_END
}

as_admin() { printf '%s\n' "$PERSON_PASSWORD" | sudo -S -p '' "$@"; }

# words <name>: what a person reads.
words() { cat "$said/$1.err" "$said/$1.out" 2> /dev/null | head -c 2000; }

# answer <name> <filter> [jq arguments...]
answer() {
  local name="$1" filter="$2"
  shift 2
  if ! jq -rc "$@" "$filter" "$said/$name.out" 2> /dev/null | tr -d '\r'; then
    printf 'no JSON answer: %s' "$(words "$name" | head -c 500)"
  fi
}

error_of() { answer "$1" '.error | "\(.code): \(.message) \(.remediation // "")"'; }
succeeded() { [ "$status" -eq 0 ] && [ "$(answer "$1" .success)" = true ]; }

judge() { # <name> <result when it fails> <what> [filter]
  if succeeded "$1"; then
    row works "$3" "$(answer "$1" "${4:-.data | keys}")"
  else
    row "$2" "$3" "exit $status; $(error_of "$1")"
  fi
}

per_app='[.data.actions[]? | "\(.id): \(.status)\(if (.reason // "") != "" then " (" + .reason + ")" else "" end)"] | join("; ")'
warnings='[.data.warnings[]? | "\(.code): \(.message)"] | join("; ")'
settings='[.data.settings[]? | "\(.id): \(.status)\(if (.reason // "") != "" then " (" + .reason + ")" else "" end)"] | join("; ")'
checks='"\(.data.summary | tostring) " + ([.data.results[]? | select(.status != "pass") | "\(.id // .ref // .type): \(.status) \(.reason // "") \(.message // "")"] | join("; "))'

setup_named='if [.data.warnings[]?.code] | any(startswith("backend_setup_")) then "yes" else "no" end'

digest() { if [ -f "$1" ]; then sha256sum "$1" | cut -d ' ' -f 1; else echo none; fi; }

# --- The program, as a person gets it --------------------------------------------

release_address() {
  local base="https://github.com/$GITHUB_REPOSITORY/releases"
  if [ -n "$engine" ]; then echo "$base/download/$engine"; else echo "$base/latest/download"; fi
}

unpack_for_linux() {
  local archive=endstate-linux-amd64.tar.gz base
  base="$(release_address)"
  mkdir -p distribution
  if ! curl -sSfL --retry 3 -o "$archive" "$base/$archive" || ! curl -sSfL --retry 3 -o "$archive.sha256" "$base/$archive.sha256"; then
    row 'cannot be known' 'the release can be downloaded' "$base/$archive"
    return 1
  fi
  held "$(yes_if grep -qi "$(digest "$archive")" "$archive.sha256")" 'breaks a contract' 'the archive has the published checksum' "$archive"
  tar -xzf "$archive" -C distribution
}

get_endstate() {
  local archive base
  base="$(release_address)"
  mkdir -p distribution
  if [ "$os" = windows ]; then
    archive="endstate-windows-amd64.zip"
    curl -sSfL --retry 3 -o "$archive" "$base/$archive" && 7z x -y -odistribution "$archive" > /dev/null
    cli="$work/distribution/endstate.exe"
    if [ ! -f "$cli" ]; then
      row 'cannot be known' 'the release can be downloaded' "$base/$archive"
      return 1
    fi
    ask bootstrap bootstrap --json
    judge bootstrap breaks 'bootstrap' .data
    return 0
  fi

  unpack_for_linux || return 1
  cli="$work/distribution/endstate"
  ask bootstrap bootstrap --json
  judge bootstrap 'breaks a contract' 'bootstrap, without the administrator' .data
  if succeeded bootstrap; then
    held "$(answer bootstrap 'if (.data.catalogInstalled // []) | contains(["modules", "catalog", "bundles"]) then "yes" else "no" end')" \
      'breaks a contract' 'bootstrap installs the catalogue too' "$(answer bootstrap '.data.catalogInstalled')"
  fi
  held "$(yes_if test -x "$HOME/.local/bin/endstate")" 'breaks a contract' 'the command is in ~/.local/bin' "$(ls -l "$HOME/.local/bin" 2>&1)"
  [ -x "$HOME/.local/bin/endstate" ] && cli="$HOME/.local/bin/endstate"

  # The readme says what to do when a terminal does not find it, so that breaks no contract.
  # shellcheck disable=SC2016
  new_terminal finds 'command -v endstate || { echo "not found in $PATH"; exit 1; }'
  held "$(yes_if test "$status" -eq 0)" breaks 'a new terminal after a new sign-in finds endstate' "$(cat "$said/finds.out")"
  say added env "PATH=$HOME/.local/bin:$PATH" bash -c 'endstate capabilities --json'
  held "$(yes_if succeeded added)" 'breaks a contract' 'with ~/.local/bin in PATH, as the readme says, it is found' "$(answer added '.cliVersion // .success')"
  ask capabilities capabilities --json
  judge capabilities 'breaks a contract' 'capabilities' '{version: .cliVersion, platform: .data.platform}'
  ask doctor doctor --json
  judge doctor 'breaks a contract' 'doctor' '[.data.checks[]? | "\(.name): \(.status) \(.message)"] | join("; ")'
  ask doctor-person doctor
  row look 'doctor, for a person' "exit $status; $(words doctor-person)"
}

# new_terminal <name> <line>: the sign-in files of this system, and nothing of this script.
new_terminal() {
  say "$1" env -i HOME="$HOME" USER="$USER" LOGNAME="$USER" SHELL=/bin/bash TERM=dumb /bin/bash -lic "$2"
}

# --- This system ---------------------------------------------------------------

manager() {
  # shellcheck disable=SC1091
  case "$(. /etc/os-release && echo " $ID ${ID_LIKE:-} ")" in
    *' debian '* | *' ubuntu '*) echo apt ;;
    *' fedora '*) echo dnf ;;
    *' arch '*) echo pacman ;;
    *suse*) echo zypper ;;
    *) echo none ;;
  esac
}

install_packages() { # as the administrator, with the program of the system
  case "$(manager)" in
    apt) as_admin env DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends -o DPkg::Lock::Timeout=300 "$@" ;;
    dnf) as_admin dnf install -y "$@" ;;
    pacman) as_admin pacman -S --needed --noconfirm "$@" ;;
    zypper) as_admin zypper --non-interactive install --no-recommends "$@" ;;
  esac > "$said/packages-$1.out" 2>&1 || {
    row 'cannot be known' "test: install $* from this system" "$(tail -5 "$said/packages-$1.out")"
    return 1
  }
}

refresh_packages() {
  case "$(manager)" in
    apt) as_admin apt-get update -q -o DPkg::Lock::Timeout=300 ;;
    pacman) as_admin pacman -Syu --noconfirm ;; # Arch has no partial updates
    zypper) as_admin zypper --non-interactive refresh ;;
  esac > "$said/refresh.out" 2>&1 || row 'cannot be known' 'test: refresh the packages of this system' "$(tail -5 "$said/refresh.out")"
}

nix_programs="$HOME/.local/state/endstate/nix-profile/bin"

here() { # <program>: whether it is on this computer, without asking Endstate
  case "$1" in
    editor) flatpak info "$editor" > /dev/null 2>&1 ;;
    rg) command -v rg > /dev/null || [ -x "$nix_programs/rg" ] ;;
    *) command -v "$1" > /dev/null ;;
  esac
}

all_here() {
  local program
  for program in editor flatpak git rg flameshot nix; do
    if here "$program"; then printf '%s ' "$program"; else printf 'no-%s ' "$program"; fi
  done
}

# The program getenforce is missing on some systems that have SELinux.
selinux() {
  case "$(cat /sys/fs/selinux/enforce 2> /dev/null)" in
    1) echo Enforcing ;;
    0) echo Permissive ;;
    *) echo 'not there' ;;
  esac
}

describe_system() {
  # shellcheck disable=SC1091
  row look 'the system' "$(. /etc/os-release && echo "$PRETTY_NAME ${VERSION_ID:-rolling}"); $(uname -sr)"
  row look 'the C library and SELinux' "$(getconf GNU_LIBC_VERSION 2>&1); SELinux: $(selinux)"
  row look 'the session' "bus: ${DBUS_SESSION_BUS_ADDRESS:-none}; runtime folder: ${XDG_RUNTIME_DIR:-none}; services: $(systemctl --user is-system-running 2>&1)"
  row look 'programs that the system comes with' "$(all_here)"
}

# --- Settings that one can recognise ---------------------------------------------

editor_settings() { # <file> <size>
  mkdir -p "$(dirname "$1")/globalStorage"
  printf '{\n  // written by the test\n  "editor.fontSize": %s,\n  "editor.wordWrap": "on",\n  "editor.tabSize": 3\n}\n' "$2" > "$1"
  # A database of the editor holds sign-ins. The bytes are invented.
  printf 'SQLite format 3\000 example.auth %s' "$login" > "$(dirname "$1")/globalStorage/state.vscdb"
}

picture_settings() { # <file> <thickness>
  mkdir -p "$(dirname "$1")"
  printf '[General]\nshowHelp=false\ndrawThickness=%s\n' "$2" > "$1"
}

editor_file="$HOME/.var/app/$editor/config/VSCodium/User/settings.json"
picture_file="$HOME/.config/flameshot/flameshot.ini"
search_file="$HOME/.ripgreprc"

# look_into <save> <label>: what a save holds, and that the login is not in it.
look_into() {
  local folder="$work/open-$2" found
  rm -rf "$folder"
  mkdir "$folder"
  if [ "$os" = windows ]; then 7z x -y -o"$folder" "$1" > /dev/null; else unzip -q "$1" -d "$folder"; fi
  if [ ! -f "$folder/manifest.jsonc" ]; then
    row 'breaks a contract' "$2: the save can be opened" "$(ls "$folder")"
    return
  fi
  (cd "$folder" && find . -type f | sort) > "$said/$2.files"
  echo "::group::$2 holds"
  head -80 "$said/$2.files"
  head -c 6000 "$folder/manifest.jsonc"
  echo '::endgroup::'
  if grep -rqaF "$login" "$folder"; then
    row 'breaks a contract' "$2: the invented login is not in the save" "$(cd "$folder" && grep -rlaF "$login" .)"
  else
    row works "$2: the invented login is not in the save" "$(wc -l < "$said/$2.files" | tr -d ' ') files searched"
  fi
  sed 's/^[[:space:]]*\/\/.*$//' "$folder/manifest.jsonc" > "$said/$2-manifest.out"
  found="$(answer "$2-manifest" '[.settings[]? | "\(.id)=\(.value)"] | sort | join("; ")')"
  held "$(yes_if test "$found" = 'capture.help=false; draw.thickness=7; editor.fontSize=18; editor.tabSize=3; editor.wordWrap=on')" \
    'breaks a contract' "$2: it has the settings of the editor and of the screenshot program" "$found"
}

# --- The first computers ---------------------------------------------------------

first_windows() {
  get_endstate || return 1
  cat > setup.jsonc << 'SETUP_END'
{ "version": 1, "name": "example", "apps": [
  { "id": "editor", "refs": { "windows": "VSCodium.VSCodium" } },
  { "id": "pictures", "refs": { "windows": "Flameshot.Flameshot" } },
  { "id": "search", "refs": { "windows": "BurntSushi.ripgrep.MSVC" } },
  { "id": "history", "refs": { "windows": "Git.Git" } },
  { "id": "notes", "refs": { "windows": "Notepad++.Notepad++" } }
] }
SETUP_END
  limit=1500
  ask install apply --manifest setup.jsonc --no-bootstrap --json
  judge install 'cannot be known' 'test: five apps on Windows' "$per_app"
  editor_settings "$APPDATA/VSCodium/User/settings.json" 18
  picture_settings "$APPDATA/flameshot/flameshot.ini" 7

  # A runner has many programs of its own. The save takes the five.
  ask everything capture --exclude-store-apps --out "$work/everything.endstate" --json
  judge everything breaks 'capture on Windows, to learn the names' '{apps: (.data.appsIncluded | length)}'
  local names
  # shellcheck disable=SC2016
  names="$(answer everything '[.data.appsIncluded[] | select(.id as $id | ["VSCodium.VSCodium", "Flameshot.Flameshot", "BurntSushi.ripgrep.MSVC", "Git.Git", "Notepad++.Notepad++"] | index($id)) | .manifestId] | join(",")')"
  row look 'the apps for the save' "$names"
  ask capture capture --portable --exclude-store-apps --only "$names" --out "$saves/from-windows.endstate" --json
  judge capture breaks 'the save from Windows' '{apps: [.data.appsIncluded[].id], warnings: [.data.warnings[]?.code]}'
  [ -s "$saves/from-windows.endstate" ] || return 1
  look_into "$saves/from-windows.endstate" from-windows
}

prepare() {
  terminal_program
  describe_system
  refresh_packages
  install_packages curl jq unzip tar ca-certificates || return 1
}

first_linux() {
  local source
  get_endstate || return 1
  install_packages flatpak git ripgrep flameshot
  # The person installs one app from Flathub, without Endstate.
  limit=1800
  say remote flatpak remote-add --user --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo
  say editor flatpak install --user --noninteractive flathub "$editor"
  here editor || row 'cannot be known' 'test: the person installs an app from Flathub' "exit $status; $(tail -c 500 "$said/editor.err")"
  limit=600
  row look 'programs before the save' "$(all_here)"
  editor_settings "$editor_file" 18
  picture_settings "$picture_file" 7
  printf -- '--smart-case\n--max-columns=150\n' > "$search_file"
  printf 'https://example:%s@example.invalid\n' "$login" > "$HOME/.git-credentials"

  ask capture-person capture --out "$work/person.endstate"
  row look 'capture, for a person' "exit $status; $(words capture-person)"
  ask capture capture --out "$saves/from-$SYSTEM.endstate" --json
  judge capture 'breaks a contract' 'capture without Nix' '{apps: [.data.appsIncluded[]?.id], packages: .data.sourceInventoryCounts, warnings: [.data.warnings[]? | "\(.code): \(.message)"]}'
  row look 'capture: every source and its state' "$(answer capture '[.data.discovery.sources[]? | "\(.id): \(.state) \(.discovered) \(.message // "")"] | join("; ")')"
  case "$(manager)" in
    apt) source=debian-explicit ;;
    dnf) source=rpm-explicit ;;
    pacman) source=arch-explicit ;;
    zypper) source=zypper-explicit ;;
  esac
  source="$(source_state "$source")"
  held "$(yes_if test "$source" = succeeded)" 'breaks a contract' "capture reads the packages of $(manager)" "$source"
  source="$(source_state endstate-profile)"
  held "$(yes_if test "$source" = not_available)" 'breaks a contract' 'capture says that Nix is not there' "$source"
  [ -s "$saves/from-$SYSTEM.endstate" ] || return 1
  look_into "$saves/from-$SYSTEM.endstate" "from-$SYSTEM"
  if grep -q ripgreprc "$said/from-$SYSTEM.files"; then
    row works 'the save has the settings file of the search program' "$(grep ripgreprc "$said/from-$SYSTEM.files")"
  else
    source="$(answer capture '[.data.discovery.warnings[]? | "\(.itemId // ""): \(.message)"] | join("; ")')"
    held "$(yes_if grep -q ripgrep <<< "$source")" breaks 'the save leaves out the settings file of the search program, and capture says so' "$source"
  fi
  packages_in_the_save
  what_no_run_shows
}

source_state() {
  # shellcheck disable=SC2016
  answer capture '[.data.discovery.sources[]? | select(.id == $id) | .state] | first // "not asked"' --arg id "$1"
}

# The three packages were installed by name, so the save must have them: a package that the
# catalogue knows is an app with its name on each system, any other one is in the inventory.
packages_in_the_save() {
  local saved="from-$SYSTEM-manifest" package kept
  [ -f "$said/$saved.out" ] || return
  for package in git ripgrep flameshot; do
    # shellcheck disable=SC2016
    kept="$(answer "$saved" 'if (.sourceInventory[$m] // []) | index($p) then "in the inventory"
      elif [.apps[]?.equivalents[$m] // [] | index($p)] | any(. != null) then "as an app" else "no" end' --arg m "$(manager)" --arg p "$package")"
    held "$(yes_unless test "$kept" = no)" 'breaks a contract' "the save names the package $package of $(manager)" "$kept"
  done
  if here editor; then
    kept="$(answer "$saved" '[.apps[]? | select(.driver == "flatpak") | .refs.linux] | join(", ")')"
    held "$(yes_if grep -qF "$editor" <<< "$kept")" 'breaks a contract' 'the save names the app from Flathub' "${kept:-none}"
  fi
}

# --- The second computer -----------------------------------------------------------

# The app that a program came from, in the names of a Windows save and of a Linux save.
name_of() {
  case "$1" in
    editor) echo 'vscodium' ;;
    rg) echo 'ripgrep' ;;
    git) echo '(^|[:#])git([-.]git)?$' ;;
    flameshot) echo 'flameshot' ;;
    notes) echo 'notepad' ;;
  esac
}

# claim <answer> <list> <program>: "status|reason|words" of the row that the answer has for it.
claim() {
  # shellcheck disable=SC2016
  answer "$1" '[.data[$list][]? | select([.id, .ref, .mapping.sourceId] | map(strings) | any(test($re; "i")))
    | "\(.status)|\(.reason // "")|\(.message // .mapping.note // "")"] | first // "no row||"' --arg list "$2" --arg re "$(name_of "$3")"
}

# agrees <label> <answer> <program> <expected status>: what the program says, beside what is there.
agrees() {
  local said_row state now what="$1: $3"
  said_row="$(claim "$2" actions "$3")"
  state="${said_row%%|*}"
  if here "$3"; then now='it is here'; else now='it is not here'; fi
  case "$state $now" in
    'no row '*) row 'breaks a contract' "$what is named in the answer" "$now" ;;
    'installed it is not here' | 'present it is not here')
      row 'breaks a contract' "$what: what it says is true" "$said_row; $now"
      ;;
    "$4 "*)
      if [ "$4" = skipped ] && [ -z "${said_row##*|}" ] && ! grep -q '[a-z]' <<< "$(answer "$2" "$warnings")"; then
        row breaks "$what: it says in words what is not available" "$said_row"
      else
        row works "$what is $4, and that is true" "$said_row; $now"
      fi
      ;;
    *) row breaks "$what is $4" "$said_row; $now" ;;
  esac
}

# verified <label> <answer> <program>: a check that passes for a program that is not there, or fails for one that is.
verified() {
  local state now
  state="$(claim "$2" results "$3")"
  if here "$3"; then now='it is here'; else now='it is not here'; fi
  case "${state%%|*} $now" in
    'skip it is here') row breaks "$1: verify is right about $3" "$state; $now" ;;
    'pass it is not here' | 'fail it is here') row 'breaks a contract' "$1: verify is right about $3" "$state; $now" ;;
    'no row '*) row breaks "$1: verify names $3" "$now" ;;
    *) row works "$1: verify is right about $3" "$state; $now" ;;
  esac
}

value_of() { # <settings file> <key>
  if [ -f "$1" ]; then grep -Eo "\"?$2\"?[:=] *[^,}]*" "$1" | head -1 | tr -d ' "' || echo 'the file is there, without the value'; else echo 'no file'; fi
}

# The settings as a person would find them, for a comparison before and after a step.
settings_now() { digest "$editor_file"; digest "$picture_file"; digest "$search_file"; }

windows="$work/incoming/from-windows.endstate"

own_picture_settings() { # what the person chose before the save arrives
  mkdir -p "$(dirname "$picture_file")"
  printf '[General]\ndrawColor=#00ff00\ndrawThickness=3\n' > "$picture_file"
}

# Nothing is there yet: no Flatpak, no Nix.
bare_linux() {
  get_endstate || return 1
  if [ -s "$windows" ]; then
    if here flatpak; then
      row 'cannot be known' 'bare system: what it says without Flatpak' 'this image has Flatpak'
    else
      ask bare-person plan --manifest "$windows"
      row look 'bare system: plan, for a person' "exit $status; $(words bare-person)"
      # Nobody agreed to the setup of Nix and nobody can, because there is no terminal.
      ask bare apply --manifest "$windows" --enable-restore --json
      judge bare 'breaks a contract' 'bare system: apply without Flatpak and Nix' "$per_app"
      held "$(answer bare "$setup_named")" 'breaks a contract' 'bare system: it names the setup that is missing' "$(answer bare "$warnings")"
      agrees 'bare system' bare editor skipped
      held "$(yes_if test -n "$(claim bare actions editor | cut -d '|' -f 3)")" 'breaks a contract' \
        'bare system: it says how to install Flatpak' "$(claim bare actions editor)"
      agrees 'bare system' bare rg skipped
    fi
  fi
  native_preview
  # The person gets Flatpak and two programs from the system itself.
  install_packages flatpak git flameshot
  return 0
}

# Somebody else uses this computer too, and may not act as the administrator. Flatpak is
# there and Nix is not.
visitor() {
  local label='no administrator'
  row look "$label: from here on, the rows are of a person who may not be the administrator" "$(id)"
  terminal_program
  get_endstate || return 1
  if [ ! -s "$windows" ]; then
    row 'cannot be known' "$label: the save from Windows" 'the save did not arrive'
    return
  fi
  own_picture_settings
  cp "$picture_file" "$work/visitor-picture.before"
  limit=1800
  ask_in_a_terminal visitor-apply apply --manifest "$windows" --bootstrap-backends --enable-restore --json
  limit=600
  judge visitor-apply 'breaks a contract' "$label: apply, by app" "$per_app"
  row look "$label: apply, outcome and warnings" "$(answer visitor-apply '.data.outcome // "no outcome"'): $(answer visitor-apply "$warnings")"
  row look "$label: what the terminal shows" "$(tail -c 700 "$said/visitor-apply.terminal") $(tail -c 300 "$said/visitor-apply.err")"
  held "$(answer visitor-apply "$setup_named")" 'breaks a contract' "$label: it names the setup that is missing" "$(answer visitor-apply "$warnings")"
  held "$(yes_unless has_nix)" 'cannot be known' "$label: Nix is not there" 'looked for the program'
  agrees "$label" visitor-apply editor installed
  agrees "$label" visitor-apply rg skipped
  agrees "$label" visitor-apply notes skipped
  arrived "$label" visitor-apply editor.fontSize "$editor_file" 'editor.fontSize:18'
  arrived "$label" visitor-apply draw.thickness "$picture_file" 'drawThickness=7'
  undo "$label" visitor
}

second_linux() {
  local other="$work/incoming/from-linux.endstate"
  cli="$HOME/.local/bin/endstate"
  [ -x "$cli" ] || cli="$work/distribution/endstate"
  own_picture_settings

  # The save from Windows. Nix comes with the password of the person.
  if [ -s "$windows" ]; then
    ask consent apply --manifest "$windows" --dry-run --json
    judge consent 'breaks a contract' 'from Windows: preview before anyone agreed to Nix' "$per_app"
    held "$(answer consent "$setup_named")" \
      'breaks a contract' 'from Windows: the preview names the setup that is missing' "$(answer consent "$warnings")"
    receive "$windows" 'from Windows' windows --bootstrap-backends installed
    agrees 'from Windows' windows-apply notes skipped
    undo 'from Windows' windows
  else
    row 'cannot be known' 'from Windows: the whole move' 'the save did not arrive'
  fi

  nix_of_the_system

  # The save from another Linux system.
  if [ -s "$other" ]; then
    receive "$other" "from ${FROM:-Linux}" linux --no-bootstrap "$(if has_nix; then echo installed; else echo skipped; fi)"
    held "$(yes_if grep -q -- '--max-columns=150' "$search_file")" look "from ${FROM:-Linux}: the settings file of the search program is there" "$(cat "$search_file" 2>&1)"
    undo "from ${FROM:-Linux}" linux
  else
    row 'cannot be known' "from ${FROM:-Linux}: the whole move" 'the save did not arrive'
  fi
  selinux_refusals
  what_no_run_shows
}

# A setup that stopped half way leaves the program there, so its service has to answer.
has_nix() {
  local nix
  for nix in "$(command -v nix)" /nix/var/nix/profiles/default/bin/nix; do
    [ -x "$nix" ] || continue
    timeout 60 "$nix" --extra-experimental-features nix-command store info --store daemon > /dev/null 2>&1 && return
  done
  return 1
}

# When the setup of Nix failed, a person can still take the package of the system, if it has one.
nix_of_the_system() {
  has_nix && return
  row look 'the setup of Nix failed: its last words' "$(sed 's/\x1b\[[0-9;?]*[A-Za-z]//g' "$said/windows-apply.err" | grep -A 12 '^Error' | head -c 800)"
  row look 'the setup of Nix failed: what it leaves on the computer' "$(ls -d /nix /nix/* /etc/nix 2>&1); $(getent group nixbld | cut -c 1-60)"
  as_admin /nix/nix-installer uninstall --no-confirm > "$said/nix-uninstall.out" 2>&1
  row look 'the setup of Nix failed: what stays after its own uninstall' "$(ls -d /nix /nix/* /etc/nix 2>&1); $(tail -c 300 "$said/nix-uninstall.out")"
  if install_packages nix; then
    as_admin systemctl enable --now nix-daemon.service > "$said/nix-daemon.out" 2>&1
    row look "Nix from $(manager): who may use its service" "$(as_admin find /nix/var/nix /var/lib/nix -maxdepth 3 \( -name 'nix*' -o -name 'daemon-socket' -o -name socket \) -printf '%M %u %g %p; ' 2>&1 | head -c 900)"
    say nix-of-the-system nix --extra-experimental-features nix-command store info --store daemon
    held "$(yes_if test "$status" -eq 0)" 'cannot be known' "test: the person installs Nix from $(manager), after the setup failed" "$(words nix-of-the-system) $(tail -3 "$said/nix-daemon.out")"
  fi
}

# The administrator transaction exists for APT and DNF5 only. A preview changes nothing.
native_preview() {
  ask native native --ref ripgrep --dry-run --json
  case "$(manager)" in
    apt | dnf) judge native breaks "preview of a package of $(manager)" '.data | {status, effects: (.effects | length)}' ;;
    *) held "$(yes_unless succeeded native)" 'breaks a contract' "a package of $(manager) is refused in words" "$(error_of native)" ;;
  esac
}

# receive <save> <label> <name> <bootstrap option> <expected for the command line tool>
receive() {
  local save="$1" label="$2" name="$3" before listed program counts own=look
  ask "$name-plan" plan --manifest "$save" --json
  judge "$name-plan" 'breaks a contract' "$label: plan" '.data | {plan, warnings: [.warnings[]?.code]}'
  cp "$picture_file" "$work/$name-picture.before"
  before="$(settings_now)"
  ask "$name-preview" apply --manifest "$save" --no-bootstrap --enable-restore --dry-run --json
  judge "$name-preview" 'breaks a contract' "$label: preview" "$per_app"
  held "$(yes_if test "$(settings_now)" = "$before")" 'breaks a contract' "$label: the preview changed no setting" 'compared by checksum'

  limit=2700
  ask_in_a_terminal "$name-apply" apply --manifest "$save" "$4" --enable-restore --json
  limit=600
  judge "$name-apply" 'breaks a contract' "$label: apply, by app" "$per_app"
  row look "$label: apply, by setting" "$(answer "$name-apply" "$settings")"
  row look "$label: apply, outcome and warnings" "$(answer "$name-apply" '.data.outcome // "no outcome"'): $(answer "$name-apply" "$warnings")"
  agrees "$label" "$name-apply" editor installed
  agrees "$label" "$name-apply" rg "$5"
  agrees "$label" "$name-apply" git present
  agrees "$label" "$name-apply" flameshot present
  arrived "$label" "$name-apply" editor.fontSize "$editor_file" 'editor.fontSize:18'
  arrived "$label" "$name-apply" draw.thickness "$picture_file" 'drawThickness=7'
  # A save from Windows brings single settings. One from Linux may bring the whole file.
  [ "$name" = windows ] && own='breaks a contract'
  held "$(yes_if grep -q 'drawColor=#00ff00' "$picture_file")" "$own" "$label: a setting of the person that the save does not have stays" "$(tr '\n' ' ' < "$picture_file")"
  if here editor; then
    say "$name-starts" flatpak run --command=true "$editor"
    held "$(yes_if test "$status" -eq 0)" breaks "$label: the app from Flathub can start its closed space" "exit $status; $(words "$name-starts")"
  fi
  if [ -x "$nix_programs/rg" ]; then
    say "$name-rg" "$nix_programs/rg" --version
    held "$(yes_if test "$status" -eq 0)" breaks "$label: the command line tool runs" "$(words "$name-rg")"
    # shellcheck disable=SC2016
    new_terminal "$name-finds-rg" 'command -v rg || { echo "not found in $PATH"; exit 1; }'
    held "$(yes_if test "$status" -eq 0)" breaks "$label: a new terminal finds the command line tool" "$(cat "$said/$name-finds-rg.out")"
  fi

  ask "$name-verify" verify --manifest "$save" --json
  judge "$name-verify" 'breaks a contract' "$label: verify" "$checks"
  for program in editor rg git flameshot; do verified "$label" "$name-verify" "$program"; done

  before="$(settings_now)"
  listed="$(flatpak list --app --columns=application 2>&1)"
  ask "$name-again" apply --manifest "$save" --no-bootstrap --enable-restore --json
  counts="$(answer "$name-again" '[.data.actions[]?.status] | group_by(.) | map("\(length) \(.[0])") | join(", ")')"
  if ! succeeded "$name-again" || grep -q installed <<< "$counts" || [ "$before" != "$(settings_now)" ] || [ "$listed" != "$(flatpak list --app --columns=application 2>&1)" ]; then
    row 'breaks a contract' "$label: a second run changes nothing" "exit $status; $counts; $(error_of "$name-again")"
  else
    row works "$label: a second run changes nothing" "$counts"
  fi
}

# arrived <label> <answer> <setting> <file> <value as value_of writes it>
arrived() {
  local state now
  # shellcheck disable=SC2016
  state="$(answer "$2" '[.data.settings[]? | select(.id | endswith($id)) | "\(.status) \(.reason // "")"] | first // "no row"' --arg id "$3")"
  now="$(value_of "$4" "${5%%[:=]*}")"
  case "$state" in
    applied* | present* | already*) held "$(yes_if test "$now" = "$5")" 'breaks a contract' "$1: the setting $3 arrived, as it says" "$state; the file has $now" ;;
    *) held "$(yes_if test "$now" = "$5")" breaks "$1: the setting $3 arrived" "$state; the file has $now" ;;
  esac
}

# undo <label> <name>: the run of <name>-apply goes back, and what was there before stays.
undo() {
  local label="$1" name="$2" run program
  run="$(answer "$name-apply" '.data.stateRunId // ""')"
  if [ -z "$run" ]; then
    row breaks "$label: the run can be undone" 'the answer has no number for it'
    return
  fi
  ask "$name-undo-preview" rollback --run-id "$run" --enable-restore --dry-run --json
  judge "$name-undo-preview" 'breaks a contract' "$label: preview of the undo" '.data | {backend, removedRefs}'
  limit=1200
  ask "$name-undo" rollback --run-id "$run" --enable-restore --confirm --json
  limit=600
  judge "$name-undo" 'breaks a contract' "$label: undo" '.data | {backend, removedRefs, failedRefs, partial, warning}'
  if [ "$name" = linux ]; then
    # Whole files go back with their own command.
    ask "$name-revert" revert --json
    judge "$name-revert" breaks "$label: undo of whole files" .data
    held "$(yes_if test ! -e "$search_file")" breaks "$label: undo takes the settings file of the search program away" "$(ls -l "$search_file" 2>&1)"
  fi
  held "$(yes_unless here editor)" 'breaks a contract' "$label: undo removes the app from Flathub" "$(flatpak list --app --columns=application 2>&1)"
  held "$(yes_if test ! -x "$nix_programs/rg")" 'breaks a contract' "$label: undo removes the command line tool" "$(find "$nix_programs/" 2>&1 | head -20)"
  for program in git flameshot; do
    held "$(yes_if here "$program")" 'breaks a contract' "$label: undo leaves $program, which was there before" "$(command -v "$program")"
  done
  held "$(yes_if test "$(value_of "$picture_file" drawThickness)" = drawThickness=3)" 'breaks a contract' "$label: undo brings the earlier value back" "$(value_of "$picture_file" drawThickness)"
  held "$(yes_if test "$(digest "$picture_file")" = "$(digest "$work/$name-picture.before")")" breaks "$label: undo gives the settings file its old bytes" "$(tr '\n' ' ' < "$picture_file")"
  held "$(yes_if test ! -e "$editor_file")" breaks "$label: undo takes the new settings file away" "$(ls -l "$editor_file" 2>&1; cat "$editor_file" 2> /dev/null)"
}

# SELinux writes each refusal in the journal of the system.
selinux_refusals() {
  [ "$(selinux)" = Enforcing ] || return
  as_admin journalctl -b --no-pager -o cat > "$said/journal.out" 2>&1
  grep -E 'avc: +denied' "$said/journal.out" | sort -u > "$said/refusals.out"
  row look 'SELinux is on: what it refused since the start' "$(wc -l < "$said/refusals.out") kinds: $(grep -oE 'comm="[^"]*"' "$said/refusals.out" | sort | uniq -c | sort -rn | head -12)"
}

# --- A system with an old C library, or with another one ----------------------------

# The program runs inside the container of that system, as a person without any right. A
# container has no services, so this asks and looks only: nothing is installed.
old_linux() {
  here() { return 1; }
  if ! docker pull -q "$IMAGE" > "$said/image.out" 2>&1; then
    row 'cannot be known' 'test: the image of the system' "$(tail -3 "$said/image.out")"
    return 1
  fi
  mkdir -p "$work/home"
  docker run --rm "$IMAGE" cat /etc/passwd > "$work/passwd"
  echo "person:x:$(id -u):$(id -g)::/home/person:/bin/sh" >> "$work/passwd"
  {
    echo '#!/usr/bin/env bash'
    printf 'inside=(docker run --rm -i --user %q -e HOME=/home/person -v %q -v %q -v %q -w %q %q)\n' \
      "$(id -u):$(id -g)" "$work/home:/home/person" "$work/passwd:/etc/passwd:ro" "$work:$work" "$work" "$IMAGE"
    # shellcheck disable=SC2016
    echo 'exec "${inside[@]}" "$@"'
  } > "$work/inside"
  chmod +x "$work/inside"
  # shellcheck disable=SC2016
  say system "$work/inside" sh -c '. /etc/os-release; echo "$PRETTY_NAME"; ldd --version 2>&1 | head -2'
  row look 'the system and its C library' "$(cat "$said/system.out")"

  unpack_for_linux || return 1
  cli="$work/inside"
  local endstate="$work/distribution/endstate"
  ask bootstrap "$endstate" bootstrap --json
  judge bootstrap 'breaks a contract' 'bootstrap' .data
  held "$(yes_if test -L "$work/home/.local/bin/endstate")" 'breaks a contract' 'the command is in ~/.local/bin' "$(ls -l "$work/home/.local/bin" 2>&1)"
  endstate=/home/person/.local/bin/endstate
  ask capabilities "$endstate" capabilities --json
  judge capabilities 'breaks a contract' 'capabilities' '{version: .cliVersion, platform: .data.platform}'
  ask doctor "$endstate" doctor --json
  judge doctor 'breaks a contract' 'doctor' '[.data.checks[]? | "\(.name): \(.status) \(.message)"] | join("; ")'
  if [ -s "$windows" ]; then
    ask plan "$endstate" plan --manifest "$windows" --json
    judge plan 'breaks a contract' 'plan of the save from Windows' '.data | {plan, warnings: [.warnings[]?.code]}'
    ask apply "$endstate" apply --manifest "$windows" --enable-restore --json
    judge apply 'breaks a contract' 'apply without Flatpak and Nix' "$per_app"
    held "$(answer apply "$setup_named")" 'breaks a contract' 'it names the setup that is missing' "$(answer apply "$warnings")"
    agrees 'without Flatpak' apply editor skipped
    row look 'what it says about Flatpak' "$(claim apply actions editor)"
    agrees 'without Nix' apply rg skipped
  else
    row 'cannot be known' 'the save from Windows' 'the save did not arrive'
  fi
  ask capture "$endstate" capture --out "$work/old.endstate" --json
  judge capture 'breaks a contract' 'capture' '{apps: [.data.appsIncluded[]?.id], packages: .data.sourceInventoryCounts, warnings: [.data.warnings[]? | "\(.code): \(.message)"]}'
  row look 'capture: every source and its state' "$(answer capture '[.data.discovery.sources[]? | "\(.id): \(.state) \(.discovered)"] | join("; ")')"
  row 'cannot be known' 'installs on this system' 'a container has no services, so no program was installed'
}

what_no_run_shows() {
  row 'cannot be known' 'settings of the desktop itself' 'the image of this system has no desktop'
  row 'cannot be known' 'whether an app shows its window and uses the setting' 'there is no screen; the file and the start of its closed space were checked'
  row 'cannot be known' 'a real computer: its hardware, its older packages, ARM' 'this is a fresh virtual computer with an Intel or AMD processor'
}

result=0
case "$leg" in
  first-windows) first_windows || result=1 ;;
  prepare) prepare || result=1 ;;
  first) first_linux || result=1 ;;
  bare) bare_linux || result=1 ;;
  visitor) visitor || result=1 ;;
  second) second_linux || result=1 ;;
  old) old_linux || result=1 ;;
  *) echo "Unknown leg $leg" >&2; exit 1 ;;
esac
if [ "$leg" = first-windows ] || [ "$leg" = old ]; then
  { if [ "$leg" = old ]; then echo "### $IMAGE"; else echo '### The save from Windows'; fi; echo; echo '| Result | What | Shown by |'; echo '|---|---|---|'; cat "$rows"; } >> "$GITHUB_STEP_SUMMARY"
  if grep -q '^| breaks a contract ' "$rows"; then result=1; fi
fi
exit "$result"
