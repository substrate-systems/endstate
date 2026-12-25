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
import sys

out, err, line = sys.argv[1:]
pid, terminal = pty.fork()
if pid == 0:
    for path, stream in ((out, 1), (err, 2)):
        os.dup2(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), stream)
    os.execvp("bash", ["bash", "-lic", line])
seen = b""
while True:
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

# --- The legs ------------------------------------------------------------------

# With an engine in a home folder only, the person reads where the steps are. These are the
# steps of the readme, and what a download that broke does.
home_folder() {
  local own=~/.local/bin/endstate steps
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

  steps="$(python3 - ~/endstate-readme.md << 'PYTHON_END'
import re, sys
section = open(sys.argv[1]).read().split("### System packages on Linux\n")[1]
print(re.search(r"```bash\ncd endstate-download\n(.*?)```", section, re.S)[1].strip())
PYTHON_END
)"
  cp -r ~/endstate-download broken
  head -c 1000000 ~/endstate-download/$archive > broken/$archive
  typed steps-broken "cd ~/move/broken && $steps"
  held 'readme: a download that broke stops before the administrator does anything' "exit $status; $(words steps-broken 400)" test "$status" -ne 0 -a ! -e /opt/endstate
  typed steps "cd ~/endstate-download && $steps"
  held 'readme: the steps make a copy for the administrator' "exit $status; $(words steps 300); $(ls -ld /opt/endstate/endstate /opt/endstate | paste -sd ' ')" test "$status" -eq 0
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

  as_admin dnf -y upgrade --refresh > "$said/upgrade.out" 2>&1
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
}

ubuntu() {
  as_admin apt-get update -qq > "$said/apt-update.out" 2>&1
  as_admin env DEBIAN_FRONTEND=noninteractive apt-get install -y -qq jq packagekit > "$said/apt-jq.out" 2>&1
  get_endstate
  # The names that Ubuntu has.
  cat > save.jsonc << 'SAVE_END'
{"version": 1, "name": "example", "captureOs": "linux", "apps": [],
 "sourceInventory": {"apt": ["containerd.io", "build-essential"]}}
SAVE_END
  cat > choices.json << 'CHOICES_END'
{"version": 1, "target": "linux", "apps": {
 "apt:containerd.io": {"alternative": "containerd"},
 "apt:build-essential": {"alternative": "gcc"}}}
CHOICES_END
  # shellcheck disable=SC1091
  row look 'the system' "$(. /etc/os-release && echo "$PRETTY_NAME"); $(dpkg-query -W python3-apt gcc g++ make 2>&1 | paste -sd ' ')"
  asked plan-old "$program" "$catalogue"
  typed old-preview "$(line_of plan-old gcc)"
  row look 'the preview when the system is not up to date' "exit $status; $(words old-preview 300)"
  row look 'APT itself on a system that is not up to date' "$(apt_itself containerd build-essential)"
  as_admin env DEBIAN_FRONTEND=noninteractive apt-get full-upgrade -y -qq > "$said/apt-upgrade.out" 2>&1
  row look 'the system is up to date' "$(tail -2 "$said/apt-upgrade.out")"
  row look 'APT itself on a system that is up to date' "$(apt_itself containerd build-essential)"
  watch='containerd gcc'
  # Headers that stay would keep a part of the build tools, so they come with the test and go again.
  use_them() {
    compiler_works env DEBIAN_FRONTEND=noninteractive apt-get install -y -qq zlib1g-dev
    as_admin env DEBIAN_FRONTEND=noninteractive apt-get purge -y -qq zlib1g-dev > "$said/headers-back.out" 2>&1
  }
  follow use_them
}

case "$leg" in
  untouched) untouched ;;
  packages) packages_leg ;;
  ubuntu) ubuntu ;;
  *) echo "Unknown leg $leg" >&2; exit 1 ;;
esac
exit 0
