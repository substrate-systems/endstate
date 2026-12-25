#!/usr/bin/env bash
# Install system packages with the Endstate of this commit, use them, and undo it.
#
# Each step types the line that the step before it printed, exactly so.
#
# Everything here is invented. The script installs and removes programs, so it runs
# only on the test computer that system-packages-computer.sh starts, as a person who
# types a password when a line asks for it. The engine and its catalogue lie where an
# rpm puts them, and both belong to the administrator.
#
# Usage: system-packages.sh <leg>
#   untouched  the image as it is: an engine in a home folder, and keys that are missing
#   packages   Docker, the OpenSSH server and the build tools: install, use and undo
#   ubuntu     the same on Ubuntu
#   debian     the same on Debian
#
# Environment: SYSTEM, PERSON_PASSWORD. The archive of the engine is in ~/endstate-download.
#
# Each finding is one row: works, breaks, or look (a value for the reader).
set -uo pipefail

leg="${1:?Name the leg}"
if [ ! -f /etc/endstate-test-computer ] || [ "$(id -u)" -eq 0 ]; then
  echo 'This installs programs, so it runs on a test computer only, and not as root.' >&2
  exit 1
fi
work="$HOME/move"
said="$work/said" # the full answers
rows="$work/rows.md"
mkdir -p "$said"
cd "$work" || exit 1
unset ENDSTATE_ROOT ENDSTATE_STATE_ROOT

program=/usr/bin/endstate-engine
catalogue=/usr/lib/Endstate/engine
as_packaged="sudo env ENDSTATE_ROOT=$catalogue $program native"
status=0

# --- Writing down --------------------------------------------------------------

row() { # <result> <what> <the words or values that show it>
  local text
  text="$(printf '%s' "$3" | tr '\n\r\t' '   ' | tr -s ' ' | sed 's/|/\\|/g' | cut -c 1-900)"
  printf '| %s | %s: %s | %s |\n' "$1" "$leg" "$2" "$text" >> "$rows"
  printf '[%s] %s: %s\n' "$1" "$2" "$text"
}

held() { # <what> <shown by> <command...>: "works" when the command succeeds
  local what="$1" shown="$2"
  shift 2
  if "$@" > /dev/null 2>&1; then row works "$what" "$shown"; else row breaks "$what" "$shown"; fi
}

show() { # <name> <command>
  echo "::group::$1 (exit $status): $2"
  head -c 6000 "$said/$1.out"
  echo
  echo '--- stderr'
  tail -c 3000 "$said/$1.err"
  echo
  echo '::endgroup::'
}

say() { # <name> <command...>: without a terminal
  local name="$1"
  shift
  timeout -k 10 1800 "$@" < /dev/null > "$said/$name.out" 2> "$said/$name.err"
  status=$?
  show "$name" "$*"
}

cat > "$work/terminal.py" << 'PYTHON_END'
import os
import pty
import re
import select
import sys

out, err, line = sys.argv[1:]
pid, terminal = pty.fork()
if pid == 0:
    for path, stream in ((out, 1), (err, 2)):
        os.dup2(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), stream)
    os.execvp("bash", ["bash", "-lic", line])
seen = b""
answered = {out: 0, err: 0}
while True:
    if not select.select([terminal], [], [], 1)[0]:
        # APT asks on the standard output and DNF on the error output, which are files here.
        # The person agrees.
        for path in (out, err):
            with open(path, "rb") as said:
                text = said.read()
            if len(text) > answered[path] and re.search(rb"\[y/n\]:? *$", text, re.I):
                os.write(terminal, b"y\n")
                answered[path] = len(text)
        continue
    try:
        data = os.read(terminal, 4096)
    except OSError:  # the program closed the terminal
        break
    if not data:
        break
    seen = (seen + data)[-400:]
    if re.search(rb"assword[^\n]*: ?$", seen):
        os.write(terminal, os.environ["PERSON_PASSWORD"].encode() + b"\n")
        seen = b""
sys.exit(os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1]))
PYTHON_END

typed() { # <name> <line>: a person types the line, exactly so, in a new terminal
  if [ -z "$2" ]; then
    : > "$said/$1.out"
    echo 'The step before printed no line.' > "$said/$1.err"
    status=127
    return
  fi
  timeout --foreground -k 10 1800 python3 "$work/terminal.py" "$said/$1.out" "$said/$1.err" "$2" < /dev/null
  status=$?
  show "$1" "$2"
}

words() { cat "$said/$1.err" "$said/$1.out" 2> /dev/null | tr -s ' \n' ' ' | head -c "${2:-700}"; }
as_admin() { printf '%s\n' "$PERSON_PASSWORD" | sudo -S -p '' "$@"; }

packages() {
  # Keys are no packages, and APT also lists removed packages whose settings files stay.
  if command -v rpm > /dev/null; then rpm -qa --qf '%{NEVRA}\n' | grep -v '^gpg-pubkey-'; else dpkg-query -W -f '${db:Status-Abbrev} ${Package}_${Version}_${Architecture}\n' | grep -v '^rc'; fi | sort
}
keep_list() { packages > "$work/$1.list"; }
same_as() { diff <(packages) "$work/$1.list" > "$work/changes.txt"; }
unchanged() { # <what> <list>
  if same_as "$2"; then row works "$1" "$(wc -l < "$2.list") packages, compared by name and version"; else row breaks "$1" "$(cat changes.txt)"; fi
}

# --- The program ---------------------------------------------------------------

archive=endstate-linux-amd64.tar.gz

# The engine where the rpm and the deb of the desktop app put it.
get_endstate() {
  as_admin mkdir -p "$catalogue"
  as_admin tar --no-same-owner -xzf ~/endstate-download/$archive -C "$catalogue"
  as_admin mv "$catalogue/endstate" "$program"
  row look 'the engine and its catalogue' "$("$program" --version); $(ls -ld "$program" "$catalogue" | paste -sd ' ')"
}

# A save with the packages of a developer, and what the person chose for each.
write_save() {
  cat > save.jsonc << 'SAVE_END'
{"version": 1, "name": "example", "captureOs": "linux", "apps": [],
 "sourceInventory": {"apt": ["docker-ce", "docker-ce-cli", "containerd.io", "docker-buildx-plugin",
  "docker-compose-plugin", "openssh-server", "build-essential"]}}
SAVE_END
  cat > choices.json << 'CHOICES_END'
{"version": 1, "target": "linux", "apps": {
 "apt:docker-ce": {"alternative": "moby-engine"},
 "apt:docker-ce-cli": {"alternative": "moby-engine"},
 "apt:containerd.io": {"alternative": "containerd"},
 "apt:docker-buildx-plugin": {"alternative": "docker-buildx"},
 "apt:docker-compose-plugin": {"alternative": "docker-compose"},
 "apt:openssh-server": {"alternative": "openssh-server"},
 "apt:build-essential": {"alternative": "gcc"}}}
CHOICES_END
}

# asked <name> <engine> [catalogue]: the plan. message_of and line_of read it without jq.
asked() { say "$1" env ${3:+"ENDSTATE_ROOT=$3"} "$2" plan --manifest save.jsonc --choices choices.json --json; }
state_of() { # <name> <row>
  python3 -c 'import json, sys
for a in json.load(open(sys.argv[1]))["data"]["actions"]:
    if a["id"] == sys.argv[2]: print(a.get("currentStatus"))' "$said/$1.out" "$2" 2> /dev/null
}
preview() { typed "$1" "$as_packaged --ref $2 --dry-run"; } # <name> <refs>
message_of() { # <name> <row>
  python3 -c 'import json, sys
for a in json.load(open(sys.argv[1]))["data"]["actions"]:
    if a["id"] == sys.argv[2]: print(a.get("driver"), a.get("reason", ""), a.get("message", ""))' "$said/$1.out" "$2" 2> /dev/null
}
line_of() { message_of "$1" "$2" | sed -n 's/.*: \(sudo .*\)$/\1/p'; } # <name> <row>
last_line() { sed -n '$s/^  *//p' "$said/$1.out"; }                       # the line that an answer ends with
run_of() { sed -n 's/^Installed as \(native-.*\):$/\1/p' "$said/$1.out"; }
plan_row() { row look "what the plan says about $2" "$(message_of "$1" "$2")"; } # <name> <row>
has() { grep -qF -- "$2" "$said/$1.out" "$said/$1.err"; }                 # <name> <words>

# dnf_itself <name> <refs> [option...]: what DNF says when it stores the same installation
dnf_itself() {
  local name="$1" refs="$2" folder="$work/dnf-$1"
  shift 2
  mkdir -p "$folder"
  # shellcheck disable=SC2086
  say "$name" env -i LANG=C PATH=/usr/sbin:/usr/bin "TMPDIR=$folder" dnf5 --no-plugins --assumeyes \
    "--setopt=logdir=$folder" "$@" install "--store=$folder/stored" $refs
  row look "DNF itself, $name" "exit $status; stderr: $(tail -c 500 "$said/$name.err") stdout: $(tail -c 200 "$said/$name.out")"
}

stored_actions() { # <name>
  python3 - "$work/dnf-$1/stored/transaction.json" << 'PYTHON_END' 2>&1 | tail -1
import collections, json, sys
print(dict(collections.Counter((r["action"], r["reason"]) for r in json.load(open(sys.argv[1]))["rpms"])))
PYTHON_END
}

# apt_itself <packages...>: what APT would do for the installation that the engine asks for
apt_itself() {
  python3 - "$@" << 'PYTHON_END' 2>&1 | tail -3
import sys
import apt
import apt_pkg
apt_pkg.config.set("APT::Install-Recommends", "false")
with apt.Cache(memonly=True) as cache:
    for name in sys.argv[1:]:
        cache[name].mark_install(auto_fix=False, auto_inst=True, from_user=True)
    changes = cache.get_changes()
    new = [p.name for p in changes if p.marked_install and not p.is_installed]
    print(cache.broken_count, "broken,", len(new), "new,",
          "upgrade", [p.name for p in changes if p.marked_upgrade],
          "delete", [p.name for p in changes if p.marked_delete],
          "all", len(changes))
PYTHON_END
}

# --- A package manager that fails, and a system that needs an update ---------------

update_line() { sed -n 's/^Remediation: Update first, then make the preview again: //p' "$said/$1.err"; } # <name>
says_why() { # <what> <name> <words of the package manager>
  held "$1" "exit $status; $(tail -c 700 "$said/$2.err")" bash -c "[ '$status' -ne 0 ] && grep -q '\(DNF5\|APT\) says:' '$said/$2.err' && grep -qi -- '$3' '$said/$2.err'"
}

# would_remove <what> <refs>: the installation would take an installed package away
would_remove() {
  preview removal "$2"
  held "$1: the preview refuses" "exit $status; $(words removal 700)" test "$status" -ne 0
  held "$1: and gives no line to update first" "$(tail -c 500 "$said/removal.err")" bash -c "[ -s '$said/removal.err' ] && ! grep -qE 'pdate first|dnf upgrade|apt update|apt install' '$said/removal.err'"
}

# update_and_install <refs>: every line as the one before printed it
update_and_install() {
  local run
  keep_list old
  preview update-needed "$1"
  if [ "$status" -eq 0 ] && [ "$leg" = debian ]; then
    row look 'this image is new enough, so it needs no update first' "$(words update-needed 200)"
    return
  fi
  held 'not up to date: the preview gives a line that updates first' "exit $status; $(words update-needed 800)" test -n "$(update_line update-needed)"
  unchanged 'not up to date: and it changed no package' old
  if [ "$leg" != untouched ]; then
    held 'not up to date: the line names the packages to update' "$(update_line update-needed)" bash -c "[[ '$(update_line update-needed)' = 'sudo apt update && sudo apt install --only-upgrade '[a-z]*' && sudo env '* ]]"
  fi
  if [ "$leg" != untouched ]; then # only APT writes an architecture
    held 'and a name without the architecture of this system' "$(update_line update-needed)" bash -c "! grep -q ':amd64' <<< '$(update_line update-needed)'"
  fi
  typed update "$(update_line update-needed)"
  held 'the update line updates and ends with the preview' "exit $status; $(tail -c 700 "$said/update.out") $(tail -c 200 "$said/update.err")" bash -c "[ '$status' -eq 0 ] && grep -q '^These packages would be installed' '$said/update.out'"
  same_as old
  row look 'packages that the update line changed' "$(grep -c '^<' changes.txt) new versions or new, $(grep -c '^>' changes.txt) gone"
  keep_list updated
  if [ "$leg" != untouched ]; then
    printf 'Acquire::http::Proxy "http://127.0.0.1:9";\nAcquire::https::Proxy "http://127.0.0.1:9";\n' | as_admin_file /etc/apt/apt.conf.d/99-no-network
    as_admin apt-get clean
    typed no-network "$(last_line update)"
    says_why 'an installation without a network says what APT said' no-network '127.0.0.1'
    unchanged 'and no package changed' updated
    as_admin rm /etc/apt/apt.conf.d/99-no-network
  fi
  typed update-install "$(last_line update)"
  run="$(run_of update-install)"
  held 'after the update, the line of the preview installs' "exit $status; $run; $(tail -c 300 "$said/update-install.err")" test -n "$run"
  typed update-undo-preview "$(last_line update-install)"
  typed update-undo "$(last_line update-undo-preview)"
  unchanged 'the undo leaves the updated system' updated
}

# one_missing <ref> <its package>: next to a ref that no repository has
one_missing() {
  local run rest
  keep_list one
  preview missing "netbird,$1"
  held 'a package that no repository has is a final answer that names it' "exit $status; $(words missing 900)" bash -c "[ '$status' -ne 0 ] && grep -q 'No repository of this system has netbird' '$said/missing.err'"
  held 'and nobody is asked to update for it' "$(tail -c 400 "$said/missing.err")" bash -c "[ -s '$said/missing.err' ] && ! grep -qE 'pdate first|apt update|dnf upgrade' '$said/missing.err'"
  rest="$(sed -n 's/^Remediation: Leave it out\. The preview of the others: //p' "$said/missing.err")"
  held 'the other package keeps its line' "$rest" test "$rest" = "$as_packaged --ref $1 --dry-run"
  typed missing-rest "$rest"
  typed missing-install "$(last_line missing-rest)"
  run="$(run_of missing-install)"
  held 'and that line leads to its installation' "exit $status; $(words missing-install 500)" bash -c "[ -n '$run' ] && (rpm -q '$2' || dpkg-query -W '$2')"
  typed missing-undo-preview "$(last_line missing-install)"
  typed missing-undo "$(last_line missing-undo-preview)"
  unchanged 'and its undo leaves the packages from before' one
  preview missing-only netbird
  held 'without another package there is no line' "exit $status; $(words missing-only 500)" bash -c "[ '$status' -ne 0 ] && ! grep -q 'sudo ' '$said/missing-only.err'"
}

# just_added: a repository that the person added, whose list APT has not read. It has an invented
# package that no other repository has, and it is on this computer.
just_added() {
  local run list=/etc/apt/sources.list.d/just-added.list
  rm -rf vendor
  mkdir -p vendor/netbird/DEBIAN
  printf 'Package: netbird\nVersion: 1\nArchitecture: all\nMaintainer: Example <example@example.invalid>\nDescription: An invented package\n' > vendor/netbird/DEBIAN/control
  dpkg-deb --build vendor/netbird vendor/netbird.deb > /dev/null
  { cat vendor/netbird/DEBIAN/control
    printf 'Filename: ./netbird.deb\nSize: %s\nSHA256: %s\n' "$(stat -c %s vendor/netbird.deb)" "$(sha256sum vendor/netbird.deb | cut -d ' ' -f 1)"
  } > vendor/Packages
  python3 -m http.server --bind 127.0.0.1 --directory vendor 8009 > "$said/vendor.out" 2>&1 &
  local server=$!
  keep_list added
  echo 'deb [trusted=yes] http://127.0.0.1:8009/ ./' | as_admin_file "$list"
  preview added netbird
  held 'a repository was just added: the line reads the lists' "exit $status; $(words added 700)" bash -c "[ '$status' -ne 0 ] && [[ '$(update_line added)' = 'sudo apt update && sudo env '* ]]"
  held 'and nobody is told to add a repository' "$(tail -c 300 "$said/added.err")" bash -c "[ -s '$said/added.err' ] && ! grep -q 'No repository' '$said/added.err'"
  typed added-update "$(update_line added)"
  held 'that line ends with a preview that has the package and its place' "exit $status; $(tail -c 500 "$said/added-update.out")" bash -c "[ '$status' -eq 0 ] && grep -q '^ *netbird:.* from 127.0.0.1' '$said/added-update.out'"
  typed added-install "$(last_line added-update)"
  run="$(run_of added-install)"
  held 'and its line installs the package' "exit $status; $run" test -n "$run"
  typed added-undo-preview "$(last_line added-install)"
  typed added-undo "$(last_line added-undo-preview)"
  unchanged 'and its undo leaves the packages from before' added

  # The same package from a folder, which has no host. APT cannot read the home folder.
  as_admin cp -r vendor /srv/vendor
  echo 'deb [trusted=yes] file:/srv/vendor ./' | as_admin_file "$list"
  as_admin apt-get update -qq > "$said/folder-update.out" 2>&1
  preview folder netbird
  held 'a package from a folder says which folder' "exit $status; $(words folder 400)" grep -q "netbird:.* from file:/srv/vendor" "$said/folder.out"
  as_admin sed -i '1s/.*/Package: something-else/' /srv/vendor/Packages
  as_admin apt-get update -qq >> "$said/folder-update.out" 2>&1
  preview folder-without netbird
  held 'a folder whose list is read and lacks the package gives a final answer' "exit $status; $(words folder-without 400)" grep -q 'No repository of this system has netbird' "$said/folder-without.err"

  # A repository that never answers.
  kill "$server"
  echo 'deb [trusted=yes] http://127.0.0.1:9/ ./' | as_admin_file "$list"
  preview silent netbird
  held 'a repository that never answers: the preview names the package' "exit $status; $(words silent 500)" grep -q 'do not have netbird' "$said/silent.err"
  typed silent-update "$(update_line silent)"
  held 'a repository that never answers: the words of the update name it' "exit $status; $(words silent-update 700)" grep -q 'http://127.0.0.1:9' "$said/silent-update.out" "$said/silent-update.err"
  as_admin rm "$list"
  as_admin apt-get update -qq > "$said/added-back.out" 2>&1
}

as_admin_file() { # <path>: the standard input goes in a file of the administrator
  cat > "$work/file"
  as_admin install -m 644 "$work/file" "$1"
}

# old_package_deb <packages...>: an installed package that a package of this installation replaces
old_package_deb() {
  local name
  name="$(python3 - "$@" << 'PYTHON_END'
import sys
import apt
import apt_pkg
apt_pkg.config.set("APT::Install-Recommends", "false")
with apt.Cache(memonly=True) as cache:
    for name in sys.argv[1:]:
        cache[name].mark_install(auto_fix=False, auto_inst=True, from_user=True)
    new = [p for p in cache.get_changes() if not p.is_installed]
    names = {p.name for p in new}
    # A package that an installed one does not allow would break the system before the test.
    for p in cache:
        if p.is_installed:
            names.update(one.name for d in p.installed.get_dependencies("Conflicts", "Breaks") for one in d)
    # APT would update a package that a repository has. This one can only go away.
    for p in new:
        for dependency in p.candidate.get_dependencies("Conflicts", "Breaks"):
            for one in dependency:
                there = one.name in cache
                if one.relation in ("", "<", "<<", "<=") and one.name not in names and not there and not cache.is_virtual_package(one.name):
                    print(one.name)
                    sys.exit()
PYTHON_END
)"
  mkdir -p old-package/DEBIAN
  printf 'Package: %s\nVersion: 0\nArchitecture: all\nMaintainer: Example <example@example.invalid>\nDescription: An older package\n' "$name" > old-package/DEBIAN/control
  dpkg-deb --build old-package old-package.deb > /dev/null
  as_admin dpkg -i old-package.deb > "$said/old-package.out" 2>&1
  held 'test: an older package that this installation replaces is there' "$(dpkg-query -W "$name" 2>&1); $(as_admin apt-get check 2>&1 | tail -2)" as_admin apt-get check
  row look 'what APT itself would do with it' "$(apt_itself "$@")"
  old_name="$name"
}

# --- The legs ------------------------------------------------------------------

# The steps of the readme as they are written, and what a download that broke does.
readme_steps() {
  local steps
  steps="$(python3 - ~/endstate-readme.md << 'PYTHON_END'
import re, sys
section = open(sys.argv[1]).read().split("### System packages on Linux\n")[1]
print(re.search(r"```bash\ncd endstate-download\n(.*?)```", section, re.S)[1].strip())
PYTHON_END
)"
  cp -r ~/endstate-download broken
  head -c 1000000 ~/endstate-download/$archive > broken/$archive
  typed steps-broken "cd ~/move/broken && $steps"
  held 'readme: a download that broke unpacks nothing' "exit $status; $(words steps-broken 400)" test "$status" -ne 0 -a ! -e /opt/endstate/endstate
  typed steps "cd ~/endstate-download && $steps"
  held 'readme: the steps make a copy for the administrator' "exit $status; $(words steps 300); $(ls -ld /opt/endstate/endstate /opt/endstate | paste -sd ' ')" test "$status" -eq 0 -a -x /opt/endstate/endstate
}

# With an engine in a home folder only, the person reads where the steps are. These are the
# steps of the readme.
home_folder() {
  local own=~/.local/bin/endstate
  mkdir -p distribution && tar -xzf ~/endstate-download/$archive -C distribution
  say home-bootstrap distribution/endstate bootstrap --json
  asked home-plan "$own"
  plan_row home-plan moby-engine
  held 'home folder: the plan links to the readme' "exit $status" has home-plan '#system-packages-on-linux'
  held 'home folder: the plan has no line and no download' "exit $status" bash -c "! grep -E 'sudo env|curl' '$said/home-plan.out'"
  typed home-native "$own native --ref docker-buildx --dry-run"
  local preview_status=$status
  if [ "$preview_status" -ne 0 ]; then dnf_itself dnf-after-failure docker-buildx; fi
  status=$preview_status
  held 'home folder: the preview without sudo links to the readme' "$(tail -4 "$said/home-native.out")" has home-native '#system-packages-on-linux'
  typed home-sudo "sudo $own native --ref docker-buildx --dry-run"
  held 'home folder: the administrator refuses its catalogue and links to the readme' "exit $status; $(words home-sudo 500)" has home-sudo '#system-packages-on-linux'

  readme_steps
  asked opt-plan "$own"
  plan_row opt-plan moby-engine
  typed opt-preview "$(line_of opt-plan moby-engine)"
  row look 'the line of the next plan, typed (the image is not up to date)' "exit $status; $(tail -c 700 "$said/opt-preview.out") $(tail -c 300 "$said/opt-preview.err")"
  held 'that line uses the copy in /opt/endstate' "$(line_of opt-plan moby-engine)" bash -c "[[ '$(line_of opt-plan moby-engine)' = 'sudo env ENDSTATE_ROOT=/opt/endstate /opt/endstate/endstate native '* ]]"
  as_admin rm -rf /opt/endstate
}

# key_is_named <name of the rows>: the preview and the approval without the key of Fedora
key_is_named() {
  local what="$1" key=/usr/share/pki/rpm-gpg/RPM-GPG-KEY-fedora-45-x86_64 line
  keep_list "$leg-key"
  row look "$what: the keys that the system has" "$(rpmkeys --list 2>&1 | head -5)"
  preview key-preview docker-buildx
  held "$what: the preview names the missing key" "exit $status; $(tail -c 700 "$said/key-preview.out")" has key-preview 'a key that this system does not have'
  line="$(last_line key-preview)"
  held "$what: the line starts with the key file of Fedora" "$line" bash -c "[[ '$line' = 'sudo rpmkeys --import $key && '* ]]"
  typed key-refused "${line#*&& }"
  held "$what: an approval without the key says which one is missing" "exit $status; $(words key-refused 600)" has key-refused 'a key that this system does not have'
  held "$what: and it is not uncertain" "exit $status" bash -c "[ -s '$said/key-refused.err' ] && ! grep -q uncertain '$said/key-refused.out' '$said/key-refused.err'"
  unchanged "$what: and no package changed" "$leg-key"
}

untouched() {
  write_save
  # shellcheck disable=SC1091
  row look 'the system' "$(. /etc/os-release && echo "$PRETTY_NAME"); $(rpm -q dnf5 PackageKit openssh-server gcc rpm 2>&1 | paste -sd ' ')"
  home_folder
  get_endstate
  dnf_itself dnf-no-network docker-buildx "--setopt=cachedir=$work/dnf-empty" --setopt=proxy=http://127.0.0.1:9 --setopt=retries=1
  dnf_itself dnf-no-package no-such-package
  dnf_itself dnf-old-system 'moby-engine containerd docker-buildx docker-compose gcc-c++ gcc make'
  row look 'DNF itself on a system that is not up to date, the actions' "$(stored_actions dnf-old-system)"
  printf '[main]\nproxy=http://127.0.0.1:9\nretries=1\n' | as_admin_file /etc/dnf/libdnf5.conf.d/90-no-network.conf
  as_admin dnf5 clean all > "$said/clean.out" 2>&1
  preview dnf-preview-fails docker-buildx
  says_why 'a preview without a network says what DNF said' dnf-preview-fails '127.0.0.1'
  as_admin rm /etc/dnf/libdnf5.conf.d/90-no-network.conf
  key_is_named 'a new system'
  # Another key of the same package, which signed nothing here.
  as_admin rpmkeys --import /usr/share/pki/rpm-gpg/RPM-GPG-KEY-fedora-44-x86_64
  key_is_named 'a system with another key'
  typed key-first "$(last_line key-preview)"
  held 'the line that adds the key installs' "exit $status; $(words key-first 500)" rpm -q docker-buildx
  row look 'the keys after it' "$(rpmkeys --list 2>&1 | head -5)"
  typed key-undo-preview "$(last_line key-first)"
  typed key-undo "$(last_line key-undo-preview)"
  held 'the two lines of the undo take it back' "exit $status; $(words key-undo 300)" bash -c '! rpm -q docker-buildx'
  unchanged 'after the undo the packages are the ones from before' "$leg-key"
  row look 'the keys after the undo' "$(rpmkeys --list 2>&1 | head -5)"

  # A folder is where a file of the package goes, so RPM cannot write it.
  as_admin mkdir -p /usr/libexec/docker/cli-plugins/docker-buildx/in-the-way
  preview dnf-install docker-buildx
  typed dnf-install-fails "$(last_line dnf-install)"
  says_why 'an installation that RPM refuses says what DNF said' dnf-install-fails 'docker-buildx'
  held 'and its outcome is uncertain' "exit $status" grep -q uncertain "$said/dnf-install-fails.err"
  as_admin rm -r /usr/libexec/docker/cli-plugins/docker-buildx/in-the-way
  as_admin rmdir /usr/libexec/docker/cli-plugins/docker-buildx
  # RPM keeps the other packages of an installation that failed.
  # shellcheck disable=SC2046
  as_admin rpm -e $(comm -13 "$work/$leg-key.list" <(packages)) > "$said/dnf-install-back.out" 2>&1
  unchanged 'after the cleaning the packages are the ones from before' "$leg-key"

  as_admin rpm -i --nosignature ~/old-package.rpm > "$said/old-package.out" 2>&1
  row look 'an older package that gcc replaces' "$(rpm -q libatomic-static 2>&1)"
  would_remove 'not up to date, and a package would go' build-essential
  as_admin rpm -e libatomic-static
  update_and_install moby-engine,containerd,docker-buildx,docker-compose,build-essential

  as_admin dnf -y upgrade --refresh > "$said/upgrade.out" 2>&1
  as_admin rpm -i --nosignature ~/old-package.rpm >> "$said/old-package.out" 2>&1
  would_remove 'up to date, and a package would go' build-essential
  as_admin rpm -e libatomic-static
  row look 'the system is up to date' "$(tail -3 "$said/upgrade.out")"
  # A desktop has PackageKit, and the cloud image does not.
  as_admin dnf -y install PackageKit jq > "$said/packagekit.out" 2>&1
  held 'test: PackageKit is there' "$(rpm -q PackageKit)" rpm -q PackageKit
}

# The image has only the engine, so a busy registry cannot fail this test.
docker_works() {
  typed docker-start 'sudo systemctl start docker'
  mkdir -p build
  cp "$program" build/endstate
  cat > build/Dockerfile << 'IMAGE_END'
FROM scratch
COPY endstate /endstate
RUN ["/endstate", "capabilities", "--json"]
CMD ["/endstate", "capabilities", "--json"]
IMAGE_END
  typed docker-build "cd ~/move/build && sudo docker buildx build --load -t example ."
  held 'Buildx builds a container' "exit $status; $(tail -c 300 "$said/docker-build.err")" test "$status" -eq 0
  typed docker-run 'sudo docker run --rm example'
  held 'a container runs' "exit $status; $(words docker-run 200)" grep -q '"command":"capabilities"' "$said/docker-run.out"
}

compiler_works() { # <how to install the headers>
  mkdir -p c
  printf '#include <stdio.h>\n#include <zlib.h>\nint main(void) { printf("zlib-%%s\\n", zlibVersion()); return 0; }\n' > c/z.c
  printf '#include <iostream>\nint main() { std::cout << "hello-from-cpp\\n"; }\n' > c/hello.cpp
  printf 'all:\n\tcc -o z z.c -lz\n\tg++ -o hello hello.cpp\n' > c/Makefile
  as_admin "$@" > "$said/headers.out" 2>&1
  # shellcheck disable=SC2016
  typed compile 'cd ~/move/c && command -v gcc g++ make && make && ./z && ./hello'
  held 'make builds C and C++ with a library of the distribution' "exit $status; $(words compile 400)" bash -c "grep -q zlib- '$said/compile.out' && grep -q hello-from-cpp '$said/compile.out'"
}

# follow <headers command...>: from the plan to the undo, each time with the line that was printed
follow() {
  local run
  asked plan "$program" "$catalogue"
  for name in $watch; do plan_row plan "$name"; done
  held 'one line names all packages' "$(line_of plan gcc)" bash -c "[ -n '$(line_of plan gcc)' ] && [ '$(line_of plan gcc)' = '$(line_of plan "${watch%% *}")' ]"
  keep_list before
  typed preview "$(line_of plan gcc)"
  held 'the line of the plan makes the preview' "exit $status; $(grep -v 'which the others need' "$said/preview.out" | tr '\n' ' ' | head -c 600) $(tail -c 300 "$said/preview.err")" test "$status" -eq 0
  held 'the preview has the build tools' "$(grep -E '^ *(gcc|make|g\+\+|build-essential)' "$said/preview.out" | paste -sd ' ')" grep -qE '^ *(gcc-c\+\+|build-essential)' "$said/preview.out"
  unchanged 'the preview changed no package' before
  typed install "$(last_line preview)"
  run="$(run_of install)"
  held 'the line of the preview installs' "exit $status; $run; $(tail -c 300 "$said/install.err")" test -n "$run"
  same_as before
  row look 'packages that came' "$(grep -c '^<' changes.txt) new, $(grep -c '^>' changes.txt) gone"
  keep_list installed
  asked plan-after "$program" "$catalogue"
  held 'the next plan has the build tools' "$(state_of plan-after gcc) $(message_of plan-after gcc)" test "$(state_of plan-after gcc)" = present
  typed again "$as_packaged --ref build-essential --dry-run"
  row look 'the build tools once more, typed by hand' "exit $status; $(words again 400)"
  "$@"
  typed undo-preview "$(last_line install)"
  held 'the line of the installation makes the preview of the undo' "exit $status; $(words undo-preview 200)" test "$status" -eq 0
  typed undo "$(last_line undo-preview)"
  held 'the line of that preview undoes it' "exit $status; $(words undo 200)" grep -q '^Removed:' "$said/undo.out"
  unchanged 'after the undo the packages are the ones from before' before
  if command -v dpkg-query > /dev/null; then
    row look 'removed packages whose settings files stay' "$(dpkg-query -W -f '${db:Status-Abbrev} ${Package}\n' | sed -n 's/^rc *//p' | paste -sd ' ')"
  fi
}

packages_leg() {
  # The test's own connection stays. A new one needs the server that Endstate installs.
  as_admin dnf -y remove --no-autoremove openssh-server > "$said/remove-sshd.out" 2>&1
  row look 'what PackageKit finds by itself' "$(pkcon -p resolve moby-engine 2>&1 | tail -4); $(ls /var/cache/PackageKit/*/metadata 2>&1 | head -5)"
  watch='moby-engine containerd docker-buildx docker-compose openssh-server gcc'
  use_them() {
    docker_works
    # The headers stay outside the packages of the undo.
    compiler_works dnf -y install zlib-ng-compat-devel
    as_admin dnf -y history undo last > "$said/headers-back.out" 2>&1
  }
  follow use_them
  one_missing docker-buildx docker-buildx

  # A person who has a part of the build tools, and one who has a compiler from Nix.
  as_admin dnf -y install gcc > "$said/only-gcc.out" 2>&1
  keep_list part
  asked plan-part "$program" "$catalogue"
  plan_row plan-part gcc
  typed part-preview "$(line_of plan-part gcc)"
  held 'with only gcc there, the preview asks for the rest' "exit $status; $(grep -vE 'which the others need' "$said/part-preview.out" | tr '\n' ' ' | head -c 600) $(tail -c 300 "$said/part-preview.err")" grep -q '^  gcc-c++' "$said/part-preview.out"
  held 'and it leaves gcc alone' '' bash -c "[ -s '$said/part-preview.out' ] && ! grep -qE '^  gcc-[0-9]' '$said/part-preview.out'"
  as_admin dnf -y history undo last > "$said/only-gcc-back.out" 2>&1
  mkdir -p ~/.nix-profile/bin && touch ~/.nix-profile/bin/g++
  asked plan-nix "$program" "$catalogue"
  held 'a compiler from Nix counts, so no line has a second one' "$(state_of plan-nix gcc) $(message_of plan-nix gcc); $(line_of plan-nix moby-engine)" bash -c "[ '$(state_of plan-nix gcc)' = present ] && [[ '$(line_of plan-nix moby-engine)' = sudo* && '$(line_of plan-nix moby-engine)' != *build-essential* ]]"
  rm -r ~/.nix-profile

  # What a person reads for names that Endstate does not install like this.
  typed docker-cli "$as_packaged --ref docker-cli --dry-run"
  row look 'docker-cli, typed by hand' "exit $status; $(words docker-cli 400)"
  typed one-there "$as_packaged --ref openssh-server,docker-buildx --dry-run"
  row look 'before: openssh-server is gone, so both are new' "exit $status; $(words one-there 200)"
  as_admin dnf -y install openssh-server > "$said/sshd-back.out" 2>&1
  as_admin systemctl enable --now sshd
  typed one-there "$as_packaged --ref openssh-server,docker-buildx --dry-run"
  row look 'one package is there already, typed by hand' "exit $status; $(words one-there 400)"
  own_profile
}

# own_profile: the compiler came from Nix through Endstate, and the distribution offers one too.
# It stays wanted, so a prune takes only what the setup does not name.
own_profile() {
  # With ENDSTATE_ROOT alone the state would go in the folder of the administrator.
  local own=~/.local/state/endstate/nix-profile
  local engine="env ENDSTATE_ROOT=$catalogue ENDSTATE_STATE_ROOT=$HOME/.local/state/endstate $program"
  cat > first.jsonc << 'SAVE_END'
{"version": 1, "name": "first", "apps": [{"id": "gcc", "refs": {"linux": "gcc"}},
 {"id": "figlet", "refs": {"linux": "figlet"}}, {"id": "hello", "refs": {"linux": "hello"}}]}
SAVE_END
  cat > second.jsonc << 'SAVE_END'
{"version": 1, "name": "second", "apps": [{"id": "figlet", "refs": {"linux": "figlet"}}],
 "sourceInventory": {"apt": ["build-essential", "docker-ce"]}}
SAVE_END
  local second='--manifest second.jsonc --choices choices.json --json'
  pruned_by() { python3 -c 'import json, sys; print(*json.load(open(sys.argv[1]))["data"].get("pruned", []))' "$said/$1.out" 2>&1 | tail -1; }
  typed nix-first "cd ~/move && $engine apply --manifest first.jsonc --bootstrap-backends --json"
  held 'test: Endstate set up Nix and installed a compiler in its own profile' "exit $status; $(ls "$own/bin" 2>&1 | head -40 | paste -sd ' ')" test -x "$own/bin/g++" -a -x "$own/bin/hello"
  # The answer has the names that the profile uses, so look up the one of hello there.
  local name_of_hello
  name_of_hello="$(python3 -c 'import json, sys
print(*(name for name, e in json.load(open(sys.argv[1]))["elements"].items() if any("-hello-" in path for path in e["storePaths"])))' "$own/manifest.json" 2>&1 | tail -1)"
  row look 'the name of hello in the profile' "$name_of_hello"
  # shellcheck disable=SC2086
  say plan-own $engine plan $second
  held 'a compiler in the profile of Endstate counts, and the row is the one from Nix' "$(state_of plan-own gcc) $(message_of plan-own gcc); $(line_of plan-own moby-engine)" bash -c "[ '$(state_of plan-own gcc)' = present ] && [[ '$(message_of plan-own gcc)' = nix* && '$(line_of plan-own moby-engine)' = sudo* && '$(line_of plan-own moby-engine)' != *build-essential* ]]"
  # shellcheck disable=SC2086
  say prune-preview $engine apply $second --prune --dry-run
  held 'the preview of a prune names only what the setup lacks' "exit $status; $(pruned_by prune-preview)" test "$(pruned_by prune-preview)" = "$name_of_hello" -a -n "$name_of_hello"
  # shellcheck disable=SC2086
  say prune $engine apply $second --prune --confirm
  held 'the prune removes only that' "exit $status; $(pruned_by prune); $(ls "$own/bin" 2>&1 | grep -xE 'g[+][+]|figlet|hello' | paste -sd ' ')" bash -c "[ '$(pruned_by prune)' = '$name_of_hello' ] && [ ! -e '$own/bin/hello' ] && [ -x '$own/bin/g++' ] && [ -x '$own/bin/figlet' ]"
  # shellcheck disable=SC2086
  say own-verify $engine verify $second
  held 'verify finds the compiler' "exit $status; $(words own-verify 500)" python3 -c 'import json, sys
sys.exit(not any(r.get("id") == "gcc" and r["status"] == "pass" for r in json.load(open(sys.argv[1]))["data"]["results"]))' "$said/own-verify.out"
  # shellcheck disable=SC2086
  say own-rebuild $engine rebuild --from second.jsonc --choices choices.json --confirm --json
  held 'a rebuild installs with the same set and keeps it' "exit $status; $(words own-rebuild 300)" python3 -c 'import json, os, sys
data = json.load(open(sys.argv[1]))["data"]
found = any(r.get("id") == "gcc" and r["status"] == "pass" for r in data["verify"]["results"])
sys.exit(not (data["apply"]["actions"] and found and os.path.exists(sys.argv[2])))' "$said/own-rebuild.out" "$own/bin/g++"
  # shellcheck disable=SC2086
  say own-rollback $engine rollback --to 1 --confirm --json
  held 'a rollback of the prune brings back the first set' "exit $status; $(words own-rollback 400)" test -x "$own/bin/g++" -a -x "$own/bin/hello"

  # Another package that has the compiler. Two compilers cannot be in one profile, so the first goes.
  cat > without.jsonc << 'SAVE_END'
{"version": 1, "name": "without", "apps": [{"id": "figlet", "refs": {"linux": "figlet"}}, {"id": "hello", "refs": {"linux": "hello"}}]}
SAVE_END
  cat > other.jsonc << 'SAVE_END'
{"version": 1, "name": "other", "apps": [{"id": "gcc14", "refs": {"linux": "gcc14"}},
 {"id": "figlet", "refs": {"linux": "figlet"}}, {"id": "hello", "refs": {"linux": "hello"}}]}
SAVE_END
  python3 -c 'import json
setup = json.load(open("other.jsonc")); setup["sourceInventory"] = {"apt": ["build-essential"]}
json.dump(setup, open("other-tools.jsonc", "w"))'
  local other='--manifest other-tools.jsonc --choices choices.json --json' compilers added
  in_profile() { python3 -c 'import json, sys
print(*sorted(path.split("-", 1)[1] for e in json.load(open(sys.argv[1]))["elements"].values() for path in e["storePaths"] if "-gcc" in path))' "$own/manifest.json" 2>&1 | tail -1; }
  say other-without $engine apply --manifest without.jsonc --prune --confirm --json
  held 'without the build tools in the setup, a prune removes the compiler' "exit $status; $(in_profile)" test ! -e "$own/bin/g++" -a -x "$own/bin/hello"
  say other-first $engine apply --manifest other.jsonc --json
  compilers="$(in_profile)"
  added="$(readlink -f "$own/bin/g++")"
  held 'another version of the compiler is in the profile' "exit $status; $compilers; $("$own/bin/g++" --version 2>&1 | head -1)" bash -c "[ -x '$own/bin/g++' ] && [[ '$compilers' = *14.* ]]"
  # shellcheck disable=SC2086
  say other-plan $engine plan $other
  held 'plan: the other version is the build tools' "$(state_of other-plan gcc) $(message_of other-plan gcc)" test "$(state_of other-plan gcc)" = present
  # shellcheck disable=SC2086
  say other-verify $engine verify $other
  held 'verify: the other version passes' "exit $status; $(words other-verify 500)" python3 -c 'import json, sys
sys.exit(not any(r.get("id") == "gcc" and r["status"] == "pass" for r in json.load(open(sys.argv[1]))["data"]["results"]))' "$said/other-verify.out"
  # shellcheck disable=SC2086
  say other-apply $engine apply $other
  held 'apply: no second compiler' "exit $status; $(in_profile)" bash -c "[ $status = 0 ] && [ '$(in_profile)' = '$compilers' ] && [ '$(readlink -f "$own/bin/g++")' = '$added' ]"
  # The second setup does not name this package, and it chooses the build tools.
  # shellcheck disable=SC2086
  say other-prune-preview $engine apply $second --prune --dry-run
  held 'the preview of a prune leaves the other version out' "exit $status; $(pruned_by other-prune-preview)" bash -c "[ $status = 0 ] && [ $(pruned_by other-prune-preview | wc -w) = 1 ]"
  # shellcheck disable=SC2086
  say other-prune $engine apply $second --prune --confirm
  held 'the prune keeps the other version' "exit $status; $(pruned_by other-prune); $(in_profile)" bash -c "[ ! -e '$own/bin/hello' ] && [ '$(in_profile)' = '$compilers' ] && [ '$(readlink -f "$own/bin/g++")' = '$added' ]"

  # A setup that names another compiler than the one in the profile. The first run makes the place.
  named_setup() { python3 -c 'import json, sys
json.dump({"version": 1, "name": "named", "sourceInventory": {"apt": ["build-essential"]}, "apps": [
    {"id": name, "refs": {"linux": name}} for name in ("figlet", sys.argv[1])]}, open("named.jsonc", "w"))' "$1"; }
  reasons() { python3 -c 'import json, sys
print(*(f"{a["id"]}={a["status"]}/{a.get("reason", "")}" for a in json.load(open(sys.argv[1]))["data"]["actions"]))' "$said/$1.out" 2>&1 | tail -1; }
  local own_words=() one
  for one in gcc14 gcc; do
    nix --extra-experimental-features 'nix-command flakes' profile add --profile "$PWD/two-compilers" "nixpkgs#$one" > /dev/null 2> two-compilers.err || own_words+=("$(tail -14 two-compilers.err | paste -sd ' ')")
  done
  row look 'Nix itself about a second compiler' "${own_words[*]}"
  local named='--manifest named.jsonc --choices choices.json --json' swapped
  named_setup gcc
  # shellcheck disable=SC2086
  say named-plan $engine plan $named
  # The package and the build tools are two rows with one name.
  held 'plan: the compiler that the setup names is the build tools' "$(state_of named-plan gcc)" test "$(state_of named-plan gcc | paste -sd ' ')" = 'missing missing'
  # shellcheck disable=SC2086
  say named-preview $engine apply $named --prune --dry-run
  held 'the preview of the prune names the old compiler' "exit $status; $(pruned_by named-preview)" bash -c "[ $status = 0 ] && [ $(pruned_by named-preview | wc -w) = 1 ]"
  # shellcheck disable=SC2086
  say named-first $engine apply $named --prune --confirm
  held 'the first run removes the old compiler and says to run again' "exit $status; $(reasons named-first); $(in_profile)" bash -c "[ ! -e '$own/bin/g++' ] && [ -x '$own/bin/figlet' ] && grep -q 'Run the same command again' '$said/named-first.out'"
  # shellcheck disable=SC2086
  say named-second $engine apply $named --prune --confirm
  swapped="$(in_profile)"
  held 'the second run installs the named compiler' "exit $status; $(reasons named-second); $swapped" bash -c "[ $status = 0 ] && [ -x '$own/bin/g++' ] && [ '$(readlink -f "$own/bin/g++")' != '$added' ] && [[ '$swapped' != *14.* ]]"
  # shellcheck disable=SC2086
  say named-third $engine apply $named --prune --confirm
  held 'a third run changes nothing' "exit $status; $(reasons named-third)" bash -c "[ $status = 0 ] && [ '$(in_profile)' = '$swapped' ] && [ -z '$(pruned_by named-third)' ]"
  # shellcheck disable=SC2086
  say named-verify $engine verify $named
  held 'verify: the named compiler passes' "exit $status; $(words named-verify 500)" python3 -c 'import json, sys
sys.exit(json.load(open(sys.argv[1]))["data"]["summary"]["fail"] != 0)' "$said/named-verify.out"

  # The name of this package does not say that it needs the place of the compiler.
  named_setup gfortran
  # shellcheck disable=SC2086
  say unknown-first $engine apply $named --prune --confirm
  held 'a package that needs the place of an unnamed compiler gets it' "exit $status; $(reasons unknown-first); $(in_profile)" test ! -e "$own/bin/g++"
  # shellcheck disable=SC2086
  say unknown-second $engine apply $named --prune --confirm
  held 'and the second run installs it' "exit $status; $(reasons unknown-second); $(ls "$own/bin" 2>&1 | grep -xE 'g[+][+]|gcc|gfortran' | paste -sd ' ')" test -x "$own/bin/gfortran"
  # The compiler counts when this package has it too.
  local tools=skipped
  [ -e "$own/bin/g++" ] && tools=present
  # shellcheck disable=SC2086
  say unknown-third $engine apply $named --prune --confirm
  held 'a third run changes nothing here either' "exit $status; $(reasons unknown-third), build tools $tools" bash -c "[ -z '$(pruned_by unknown-third)' ] && [ -x '$own/bin/gfortran' ] && [[ '$(reasons unknown-third)' = *gfortran=present* && '$(reasons unknown-third)' = *gcc=$tools* ]]"
}

with_apt() {
  as_admin apt-get update -qq > "$said/apt-update.out" 2>&1
  row look 'the APT library of Python before the test adds anything' "$(dpkg-query -W python3-apt 2>&1)"
  as_admin env DEBIAN_FRONTEND=noninteractive apt-get install -y -qq jq packagekit python3-apt > "$said/apt-jq.out" 2>&1
  get_endstate
  write_save
  # shellcheck disable=SC1091
  row look 'the system' "$(. /etc/os-release && echo "$PRETTY_NAME"); $(dpkg-query -W python3-apt gcc g++ make 2>&1 | paste -sd ' ')"
  readme_steps
  asked opt-plan /opt/endstate/endstate /opt/endstate
  held 'the plan of that copy names it in its line' "$(line_of opt-plan gcc)" bash -c "[[ '$(line_of opt-plan gcc)' = 'sudo env ENDSTATE_ROOT=/opt/endstate /opt/endstate/endstate native '* ]]"
  as_admin rm -rf /opt/endstate
  asked plan-old "$program" "$catalogue"
  typed old-preview "$(line_of plan-old gcc)"
  row look 'the preview when the system is not up to date' "exit $status; $(words old-preview 300)"
  row look 'APT itself on a system that is not up to date' "$(apt_itself containerd build-essential)"
  echo 'deb nothing' | as_admin_file /etc/apt/sources.list.d/broken.list
  preview apt-preview-fails containerd
  says_why 'a preview with a broken list of sources says what APT said' apt-preview-fails 'broken.list'
  as_admin rm /etc/apt/sources.list.d/broken.list
  old_package_deb containerd build-essential
  would_remove 'not up to date, and a package would go' containerd,build-essential
  as_admin dpkg --purge "$old_name" > "$said/old-package-back.out" 2>&1
  update_and_install containerd,build-essential
  as_admin env DEBIAN_FRONTEND=noninteractive apt-get full-upgrade -y -qq > "$said/apt-upgrade.out" 2>&1
  row look 'the system is up to date' "$(tail -2 "$said/apt-upgrade.out")"
  row look 'APT itself on a system that is up to date' "$(apt_itself containerd build-essential)"
  watch='moby-engine containerd docker-buildx docker-compose gcc'
  # Headers that stay would keep a part of the build tools, so they come with the test and go again.
  use_them() {
    docker_works
    compiler_works env DEBIAN_FRONTEND=noninteractive apt-get install -y -qq zlib1g-dev
    as_admin env DEBIAN_FRONTEND=noninteractive apt-get purge -y -qq zlib1g-dev > "$said/headers-back.out" 2>&1
  }
  follow use_them
  held 'the preview has the names of this distribution' "$(grep -E '^ *docker' "$said/preview.out" | paste -sd ' ')" bash -c "grep -q '^ *docker.io:' '$said/preview.out' && grep -qE '^ *docker-compose(-v2)?:' '$said/preview.out'"
  held 'the preview says where each package comes from' "$(grep -E ', from ' "$said/preview.out" | head -2 | tr '\n' ' ')" bash -c "grep -q ', from ' '$said/preview.out' && ! grep -q ', from /' '$said/preview.out'"
  just_added
  one_missing containerd containerd

  old_package_deb containerd build-essential
  would_remove 'up to date, and a package would go' containerd,build-essential
  as_admin dpkg --purge "$old_name" >> "$said/old-package-back.out" 2>&1
  as_admin find /var/lib/apt/lists -type f -delete
  preview no-list containerd
  held 'without a list of packages, the line only reads it again' "exit $status; $(words no-list 600)" bash -c "[[ '$(update_line no-list)' = 'sudo apt update && sudo env '* ]]"
  typed list "$(update_line no-list)"
  held 'that line ends with the preview' "exit $status; $(tail -c 500 "$said/list.out")" test "$status" -eq 0
  preview no-list-other build-essential
  row look 'the same without a list, for build-essential' "exit $status; $(words no-list-other 600)"
  as_admin apt-get update -qq > "$said/apt-update-again.out" 2>&1
  preview apt-install containerd
  # The program of the package is there already and nobody may change it, so dpkg cannot replace it.
  as_admin touch /usr/bin/containerd
  as_admin chattr +i /usr/bin/containerd
  typed apt-install-fails "$(last_line apt-install)"
  says_why 'an installation that dpkg refuses says what it said' apt-install-fails 'not permitted\|error processing'
  held 'and its outcome is uncertain' "exit $status" grep -q uncertain "$said/apt-install-fails.err"
  as_admin chattr -i /usr/bin/containerd
}

case "$leg" in
  untouched) untouched ;;
  packages) packages_leg ;;
  ubuntu | debian) with_apt ;;
  *) echo "Unknown leg $leg" >&2; exit 1 ;;
esac
exit 0
