#!/usr/bin/env bash
# Install every Linux name of linux-names.txt, look for its command, remove it.
#
# A name of Flathub goes into the user's own Flatpak installation. A name of
# Nixpkgs is taken at the revision that Endstate pins. A package that would take
# too much room is only evaluated, and its row says so.
#
# Usage: linux-names.sh group <flathub|nixpkgs> <number of the group> <of how many>
#        linux-names.sh table <folder with the rows of all groups>
set -uo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
list="$here/linux-names.txt"
inputs="$here/../../go-engine/internal/releaseinputs/nix-inputs.json"
work="$RUNNER_TEMP/names"
rows="$work/rows.tsv" # source, name, installed, how, bytes, command, desktop file, processors, removed, remark
mkdir -p "$work/said"

free_gb() { df --output=avail -BG "$HOME" | tail -1 | tr -dc 0-9; }
# said_last <name>: the end of what a step wrote, on one line, without the paint.
said_last() { sed 's/\x1b\[[0-9;?]*[A-Za-z]//g' "$work/said/$1" 2> /dev/null | tr '\r\t' '\n ' | grep -v '^ *$' | tail -3 | tr '\n' ' ' | cut -c 1-300; }

# --- Flathub ---------------------------------------------------------------------

start_flathub() {
  flatpak remote-add --user --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo || return 1
  local processor
  for processor in x86_64 aarch64; do
    flatpak remote-ls --user --app --arch="$processor" --columns=application flathub | sort -u > "$work/$processor" || return 1
    echo "Flathub has $(wc -l < "$work/$processor") apps for $processor"
  done
}

try_flathub() { # <name>
  local name="$1" installed=no bytes='' command='' wanted folder desktop=no processors removed='' remark=''
  processors="$(for processor in x86_64 aarch64; do grep -qxF "$name" "$work/$processor" && echo "$processor"; done | paste -sd ' ')"
  if ! grep -qxF "$name" "$work/x86_64"; then
    record flathub "$name" no installed '' '' no "$processors" '' 'Flathub has no such app for x86_64'
    return
  fi
  # A download can fail for once. The second time counts.
  for _ in 1 2; do
    timeout 2400 flatpak install --user --noninteractive flathub "app/$name/x86_64" < /dev/null > "$work/said/$name" 2>&1 && break
  done
  if flatpak info --user "$name" > /dev/null 2>&1; then
    installed=yes
    bytes="$(flatpak info --user --show-size "$name" | tr -dc 0-9)"
    folder="$(flatpak info --user --show-location "$name")"
    wanted="$(flatpak info --user --show-metadata "$name" | sed -n '/^\[Application\]/,/^\[Runtime\]/s/^command=//p' | head -1)"
    # A command can be a name or a path inside the app, which the app sees as /app.
    case "$wanted" in
      '') ;;
      /app/*) [ -x "$folder/files/${wanted#/app/}" ] && command="$wanted" ;;
      *) [ -x "$folder/files/bin/$wanted" ] || [ -L "$folder/files/bin/$wanted" ] && command="$wanted" ;;
    esac
    [ -n "$command" ] || remark="the app names the command ${wanted:-(none)}, which is not there"
    [ -n "$(find "$folder/export/share/applications" -name '*.desktop' 2> /dev/null)" ] && desktop=yes
    flatpak uninstall --user --noninteractive "$name" < /dev/null >> "$work/said/$name" 2>&1
    if flatpak info --user "$name" > /dev/null 2>&1; then removed=no; else removed=yes; fi
  else
    remark="$(said_last "$name")"
  fi
  record flathub "$name" "$installed" installed "$bytes" "$command" "$desktop" "$processors" "$removed" "$remark"
  # Apps share their runtimes, so these stay as long as there is room.
  if [ "$(free_gb)" -lt 18 ]; then flatpak uninstall --user --unused --noninteractive < /dev/null; fi
}

# --- Nixpkgs ---------------------------------------------------------------------

start_nixpkgs() {
  flake="$(jq -r .nixpkgs.flakeRef "$inputs")?narHash=$(jq -r '.nixpkgs.narHash | @uri' "$inputs")"
  echo "Nixpkgs: $flake"
  if ! nix flake metadata "$flake" > "$work/said/nixpkgs" 2>&1; then
    said_last nixpkgs
    return 1
  fi
}

# The person agreed to a package without a free licence, as Endstate asks. Nothing else is allowed.
packages() { echo "let pkgs = import (builtins.getFlake \"$flake\") { system = \"x86_64-linux\"; config.allowUnfree = true; }; in"; }

facts='let p = pkgs.lib.attrByPath (pkgs.lib.splitString "." name) null pkgs;
  on = system: pkgs.lib.meta.availableOn (pkgs.lib.systems.elaborate system) p;
  in if p == null then { exists = false; } else {
    exists = true; version = p.version or ""; unfree = p.meta.unfree or false; main = p.meta.mainProgram or ""; outputs = p.outputs or [ "out" ];
    processors = builtins.filter on [ "x86_64-linux" "aarch64-linux" ]; made = p.drvPath; }'

try_nixpkgs() { # <name>
  local name="$1" about how installed=no bytes='' command='' desktop=no processors unfree removed='' remark='' unpacked link parts output other out="$work/result"
  about="$(nix eval --impure --json --expr "$(packages) let name = \"$name\"; in $facts" 2> "$work/said/$name")"
  if [ "$(jq -r .exists <<< "$about" 2> /dev/null)" != true ]; then
    remark="$(grep -m 1 -A 3 'error:' "$work/said/$name" | tr '\n' ' ' | cut -c 1-300)"
    record nixpkgs "$name" no evaluated '' '' no '' '' "${remark:-there is no such package}"
    return
  fi
  processors="$(jq -r '.processors | map(sub("-linux$"; "")) | join(" ")' <<< "$about")"
  unfree="$(jq -r .unfree <<< "$about")"
  nix build --impure --dry-run --expr "$(packages) pkgs.$name" > "$work/said/$name" 2>&1
  unpacked="$(sed -n 's/.*(\([0-9.]*\) \(.\)iB download, \([0-9.]*\) \(.\)iB unpacked).*/\3 \4/p' "$work/said/$name" | awk '{ print int($2 == "G" ? $1 * 1024 : $2 == "K" ? $1 / 1024 : $1) }')"
  if [ "${unpacked:-0}" -gt 9000 ]; then
    record nixpkgs "$name" 'not tried' evaluated "$((unpacked * 1048576))" '' no "$processors" '' 'too large for this test'
    return
  fi
  how='from the cache'
  grep -q 'will be built' "$work/said/$name" && how='built here'
  if timeout 2400 nix build --impure --expr "$(packages) pkgs.$name" --out-link "$out" >> "$work/said/$name" 2>&1; then
    installed=yes
    # A package with several parts gives one link for each, as in result-bin.
    parts=()
    for link in "$out" "$out"-*; do [ -L "$link" ] && parts+=("$link"); done
    bytes="$(nix path-info --closure-size "${parts[@]}" | awk '$2 > most { most = $2 } END { print most }')"
    command="$(jq -r .main <<< "$about")"
    if [ -z "$command" ] || [ -z "$(find -L "${parts[@]/%//bin/$command}" -maxdepth 0 -perm -u+x 2> /dev/null)" ]; then
      [ -z "$command" ] || remark="the package names the command $command, which is not there; "
      command="$(find -L "${parts[@]/%//bin}" -maxdepth 1 -type f -perm -u+x ! -name '.*' -printf '%f\n' 2> /dev/null | sort | head -4 | paste -sd ' ')"
      # The other parts stay out of a plain installation. A program there is a finding too.
      if [ -z "$command" ]; then
        remark="${remark}it has no program in bin"
        for output in $(jq -r '.outputs[]' <<< "$about"); do
          timeout 1200 nix build --impure --expr "$(packages) pkgs.$name.$output" --out-link "$work/output" >> "$work/said/$name" 2>&1 || continue
          other="$(find -L "$work"/output*/bin -maxdepth 1 -type f -perm -u+x ! -name '.*' -printf '%f\n' 2> /dev/null | sort | head -4 | paste -sd ' ')"
          [ -z "$other" ] || remark="$remark, but its output $output has $other"
          rm -f "$work"/output*
        done
      fi
    fi
    [ -n "$(find -L "${parts[@]/%//share/applications}" -name '*.desktop' 2> /dev/null)" ] && desktop=yes
    rm -f "$out" "$out"-*
    removed=yes
  else
    remark="$(said_last "$name")"
  fi
  [ "$unfree" = true ] && remark="licence is not free, so Endstate asks first; $remark"
  record nixpkgs "$name" "$installed" "$how" "$bytes" "$command" "$desktop" "$processors" "$removed" "$remark"
  if [ "$(free_gb)" -lt 25 ]; then nix store gc > /dev/null 2>&1; fi
}

# --- Rows and the table ------------------------------------------------------------

record() {
  local field line=''
  for field in "$@"; do line+="${line:+$'\t'}$(printf '%s' "${field:--}" | tr '\t\n|' '  /')"; done
  printf '%s\n' "$line" | tee -a "$rows"
}

group() { # <source> <number> <of how many>
  local name
  if [ "${RUNNER_ENVIRONMENT:-}" != github-hosted ]; then
    echo 'This installs programs, so it runs on a hosted runner only.' >&2
    return 1
  fi
  "start_$1" || { echo "::error::$1 does not answer."; return 1; }
  while read -r name; do
    echo "::group::$name ($(free_gb) GB free)"
    "try_$1" "$name"
    echo '::endgroup::'
  done < <(awk -v source="$1" -v number="$2" -v count="$3" '$1 == source && n++ % count == number - 1 { print $2 }' "$list")
}

table() { # <folder>: the job is red when a name is missing, or gives nothing that a person can start
  local all="$work/all.tsv" missing bad
  find "$1" -name rows.tsv -exec cat {} + | sort -f > "$all"
  missing="$(grep -v '^#' "$list" | awk 'NF { print $1 "\t" $2 }' | sort | comm -23 - <(cut -f 1,2 "$all" | sort))"
  bad="$(awk -F '\t' '$3 != "yes" && $3 != "not tried" || $3 == "yes" && ($6 == "-" && $7 != "yes" || $9 != "yes")' "$all")"
  {
    echo "## Every Linux name, installed and removed on $(date -u +%F)"
    echo
    awk -F '\t' '{ n[$1]++; if ($3 == "yes") y[$1]++; if ($8 == "x86_64") x[$1]++ }
      END { for (s in n) printf "- %s: %d of %d names installed, %d for x86_64 only\n", s, y[s], n[s], x[s] }' "$all"
    [ -z "$missing" ] || printf '\nNames without a row, because their group stopped:\n\n%s\n' "$missing"
    echo
    echo 'Size: small is under 200 MB, middle under 1 GB, large is more. For Flathub it is the app without its runtime, for Nixpkgs the package with everything that it needs.'
    echo
    echo '| Source | Name | Installed | How | Size | Command | Desktop file | x86_64 only | Removed | Remark |'
    echo '|---|---|---|---|---|---|---|---|---|---|'
    awk -F '\t' '{
      mb = $5 / 1048576
      size = $5 == "-" ? "unknown" : (mb < 200 ? "small" : (mb < 1024 ? "middle" : "large")) sprintf(" (%d MB)", mb)
      only = $8 == "x86_64" ? "yes" : ($8 == "-" ? "unknown" : "no")
      printf "| %s | %s | %s | %s | %s | %s | %s | %s | %s | %s |\n", $1, $2, $3, $4, size, $6 == "-" ? "no" : $6, $7, only, $9, $10 }' "$all"
  } | tee "$work/table.md" >> "$GITHUB_STEP_SUMMARY"
  cat "$work/table.md"
  if [ -n "$missing$bad" ]; then
    printf '%s\n' "$bad"
    echo '::error::A name does not install, has no command and no desktop file, or was not tried. The table has the rows.'
    return 1
  fi
}

case "${1:-}" in
  group) group "$2" "$3" "$4" ;;
  table) table "$2" ;;
  *) echo 'Usage: linux-names.sh group <source> <number> <of how many> | table <folder>' >&2; exit 1 ;;
esac
