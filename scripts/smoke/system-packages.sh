#!/usr/bin/env bash
# Install system packages with a released Endstate, use them, and undo it.
#
# Everything here is invented. The script installs and removes programs, so it runs
# only on the test computer that system-packages-computer.sh starts, as a person who
# types a password when a line asks for it. The engine and its catalogue lie where an
# rpm puts them, and both belong to the administrator.
#
# Usage: system-packages.sh <leg>
#   untouched  the image as it is, then bring the system up to date
#   packages   preview, approve, use and undo Docker and the OpenSSH server
#   updated    undo after one of the packages was updated
#   compiler   GCC as Endstate installs it, through Nix
#   ubuntu     the same names on Ubuntu
#
# Environment: ENGINE (release tag), GITHUB_REPOSITORY, SYSTEM, PERSON_PASSWORD.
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
docker=moby-engine,containerd,docker-buildx,docker-compose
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
  timeout --foreground -k 10 1800 python3 "$work/terminal.py" "$said/$1.out" "$said/$1.err" "$2" < /dev/null
  status=$?
  show "$1" "$2"
}

words() { cat "$said/$1.err" "$said/$1.out" 2> /dev/null | tr -s ' \n' ' ' | head -c "${2:-700}"; }
value() { jq -r "$2" "$said/$1.out" 2> /dev/null; } # <name> <filter>
# The image has no jq.
digest_of() { python3 -c 'import json, sys; print(json.load(open(sys.argv[1]))["digest"])' "$said/$1.out" 2> /dev/null; }
as_admin() { printf '%s\n' "$PERSON_PASSWORD" | sudo -S -p '' "$@"; }

packages() {
  if command -v rpm > /dev/null; then rpm -qa --qf '%{NEVRA}\n'; else dpkg-query -W -f '${Package}_${Version}_${Architecture} ${db:Status-Abbrev}\n'; fi | sort
}
keep_list() { packages > "$work/$1.list"; }
same_as() { diff <(packages) "$work/$1.list" > "$work/changes.txt"; }
unchanged() { # <what> <list>
  if same_as "$2"; then row works "$1" "$(wc -l < "$2.list") packages, compared by name and version"; else row breaks "$1" "$(cat changes.txt)"; fi
}

# --- The program ---------------------------------------------------------------

get_endstate() {
  local base="https://github.com/$GITHUB_REPOSITORY/releases/download/$ENGINE" archive=endstate-linux-amd64.tar.gz
  curl -sSfL --retry 3 -o "$archive" "$base/$archive"
  curl -sSfL --retry 3 -o "$archive.sha256" "$base/$archive.sha256"
  if [ "$(sha256sum "$archive" | cut -d ' ' -f 1)" != "$(cat "$archive.sha256")" ]; then
    row breaks 'the archive has the published checksum' "$archive"
    exit 1
  fi
  as_admin mkdir -p "$catalogue"
  as_admin tar --no-same-owner -xzf "$archive" -C "$catalogue"
  as_admin mv "$catalogue/endstate" "$program"
  mkdir -p distribution
  tar -xzf "$archive" -C distribution
  row look 'the engine and its catalogue' "$("$program" --version); $(ls -ld "$program" "$catalogue")"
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

plan_of_the_save() { # <name>
  say "$1" env "ENDSTATE_ROOT=$catalogue" "$program" plan --manifest save.jsonc --choices choices.json --json
  row look 'what the plan says' "$(value "$1" '[.data.actions[]? | "\(.id): \(.plannedAction) \(.reason // "") \(.message // "")"] | join("; ")' | head -c 850)"
}

# preview <name> <refs>: both names of one line, as a person types it
preview() { typed "$1" "$as_packaged --ref $2 --dry-run"; }

# --- The legs ------------------------------------------------------------------

untouched() {
  get_endstate
  write_save
  # shellcheck disable=SC1091
  row look 'the system' "$(. /etc/os-release && echo "$PRETTY_NAME"); $(rpm -q dnf5 PackageKit openssh-server gcc docker-cli podman selinux-policy 2>&1)"
  preview untouched-preview "$docker"
  held 'the preview on the image as it is' "exit $status; $(words untouched-preview)" test "$status" -eq 0
  # Nothing was installed with dnf yet, so the package database can lack the keys of Fedora.
  row look 'the keys that the package database has' "$(rpmkeys --list 2>&1 | head -5)"
  keep_list image
  preview first-preview docker-buildx
  typed first "$as_packaged --ref docker-buildx --approve $(digest_of first-preview)"
  held 'the first installation on a new system' "exit $status; $(words first 500)" rpm -q docker-buildx
  row look 'the packages after it' "$(same_as image; cat changes.txt)"
  if ! rpm -q docker-buildx > /dev/null; then
    # The same two steps with dnf itself, for the words that the engine leaves out.
    typed first-dnf "sudo dnf -y --no-plugins '--setopt=*.gpgkey=' --setopt=pkg_gpgcheck=1 install --store=/root/stored docker-buildx > /dev/null 2>&1; sudo dnf -y --no-plugins --setopt=localpkg_gpgcheck=1 '--disable-repo=*' replay /root/stored"
    row look 'what dnf says about it' "exit $status; $(tail -c 600 "$said/first-dnf.out" "$said/first-dnf.err")"
    typed first-key "sudo rpmkeys --import /etc/pki/rpm-gpg/RPM-GPG-KEY-fedora-\$(rpm -E %fedora)-\$(uname -m)"
    row look 'the keys after an import by hand' "exit $status; $(rpmkeys --list 2>&1 | head -5)"
    preview first-again-preview docker-buildx
    typed first-again "$as_packaged --ref docker-buildx --approve $(digest_of first-again-preview)"
    held 'the first installation after the import' "exit $status; $(words first-again 500)" rpm -q docker-buildx
  fi
  as_admin dnf -y remove docker-buildx > "$said/first-back.out" 2>&1

  as_admin dnf -y upgrade --refresh > "$said/upgrade.out" 2>&1
  row look 'the system is up to date' "$(tail -3 "$said/upgrade.out")"
  # A desktop has PackageKit, and the cloud image does not.
  as_admin dnf -y install PackageKit jq > "$said/packagekit.out" 2>&1
  held 'test: PackageKit is there' "$(rpm -q PackageKit)" rpm -q PackageKit
}

which_line_works() {
  local digest
  typed line-1 "endstate-engine native --ref $docker --dry-run"
  row look 'line: endstate-engine alone, without sudo' "exit $status; $(words line-1 300)"
  typed line-2 "sudo endstate-engine native --ref $docker --dry-run"
  row look 'line: sudo endstate-engine' "exit $status; $(words line-2 300)"
  typed line-3 "sudo ENDSTATE_ROOT=$catalogue endstate-engine native --ref $docker --dry-run"
  row look 'line: sudo ENDSTATE_ROOT=… endstate-engine' "exit $status; $(words line-3 300)"
  typed line-4 "sudo env ENDSTATE_ROOT=$catalogue endstate-engine native --ref $docker --dry-run"
  row look 'line: sudo env ENDSTATE_ROOT=… endstate-engine' "exit $status; digest $(value line-4 .digest)"
  typed line-5 "ENDSTATE_ROOT=$catalogue endstate-engine native --ref $docker --dry-run"
  row look 'line: ENDSTATE_ROOT=… endstate-engine, without sudo' "exit $status; digest $(value line-5 .digest); $(words line-5 300)"
  preview line-6 "$docker"
  digest="$(value line-6 .digest)"
  held 'line: sudo env ENDSTATE_ROOT=… /usr/bin/endstate-engine' "exit $status; digest $digest" test "$status" -eq 0
  held 'the preview is the same with and without sudo' "$(value line-5 .digest) and $digest" test "$(value line-5 .digest)" = "$digest"
}

# The administrator refuses a catalogue in a home folder. What a person can do then.
from_the_home_folder() {
  say home-bootstrap distribution/endstate bootstrap --json
  typed home-preview "~/.local/bin/endstate native --ref docker-buildx --dry-run"
  row look 'engine in the home folder: preview without sudo' "exit $status; $(words home-preview 300)"
  typed home-sudo "sudo ~/.local/bin/endstate native --ref docker-buildx --dry-run"
  held 'engine in the home folder: the administrator refuses its catalogue' "exit $status; $(words home-sudo 300)" test "$status" -ne 0
  typed opt-unpack "sudo install -d -m 755 /opt/endstate && curl -fL https://github.com/$GITHUB_REPOSITORY/releases/latest/download/endstate-linux-amd64.tar.gz | sudo tar -xz --no-same-owner -C /opt/endstate && sudo env ENDSTATE_ROOT=/opt/endstate /opt/endstate/endstate native --ref docker-buildx --dry-run"
  held 'one line makes a copy for the administrator in /opt/endstate and the preview' "exit $status; $(ls -ld /opt/endstate /opt/endstate/endstate 2>&1); $(words opt-unpack 300)" test "$status" -eq 0
  typed opt-preview "sudo /opt/endstate/endstate native --ref docker-buildx --dry-run"
  held 'the copy in /opt/endstate makes the preview' "exit $status; $(words opt-preview 300)" test "$status" -eq 0
  typed opt-again "sudo /opt/endstate/endstate native --ref docker-buildx --dry-run"
  held 'two previews are the same' "$(value opt-preview .digest) and $(value opt-again .digest)" test "$(value opt-preview .digest)" = "$(value opt-again .digest)"
}

old_approval() {
  local digest
  preview old-preview "$docker"
  digest="$(value old-preview .digest)"
  as_admin dnf -y install iptables-legacy > "$said/old-change.out" 2>&1 # the system changes after the preview
  keep_list old
  typed old-approve "$as_packaged --ref $docker --approve $digest"
  held 'the approval of an old preview is refused' "exit $status; $(words old-approve 400)" test "$status" -ne 0
  unchanged 'the refusal changed no package' old
  as_admin dnf -y history undo last > "$said/old-back.out" 2>&1
  same_as before || row look 'test: the packages after the test took its own change back' "$(cat changes.txt)"
  keep_list before
}

offline_update() {
  local digest
  as_admin dnf -y install --offline tree > "$said/offline.out" 2>&1
  preview offline-preview docker-buildx
  digest="$(value offline-preview .digest)"
  typed offline-approve "$as_packaged --ref docker-buildx --approve $digest"
  row look 'approve while an update waits for a restart' "exit $status; $(words offline-approve 400)"
  as_admin dnf -y offline clean > "$said/offline-clean.out" 2>&1
  same_as before || row look 'approve while an update waits: packages changed' "$(cat changes.txt)"
}

docker_works() {
  local image=public.ecr.aws/docker/library/busybox:stable
  row look 'what the installation started by itself' "$(systemctl is-active docker.service docker.socket containerd.service sshd.service 2>&1 | paste -sd ' ') / $(systemctl is-enabled docker.service docker.socket containerd.service sshd.service 2>&1 | paste -sd ' ')"
  typed docker-start 'sudo systemctl start docker'
  held 'Docker starts by hand' "exit $status; $(systemctl is-active docker) $(words docker-start 300)" systemctl is-active docker
  typed docker-run "sudo docker run --rm $image echo container-runs"
  held 'a container runs' "$(words docker-run 300)" grep -q container-runs "$said/docker-run.out"
  mkdir -p build
  printf 'FROM %s\nRUN echo built-here > /built\nCMD ["cat", "/built"]\n' "$image" > build/Dockerfile
  typed docker-build "cd ~/move/build && sudo docker buildx build --load -t example ."
  typed docker-built 'sudo docker run --rm example'
  held 'Buildx builds a container' "$(words docker-built 300); $(tail -c 200 "$said/docker-build.err")" grep -q built-here "$said/docker-built.out"
  cat > build/compose.yaml << COMPOSE_END
services:
  web:
    image: $image
    command: sh -c 'mkdir /www && echo compose-answers > /www/index.html && httpd -f -p 80 -h /www'
    ports: ["127.0.0.1:8081:80"]
COMPOSE_END
  typed docker-compose 'cd ~/move/build && sudo docker compose up -d --wait'
  say docker-answer curl -sS --retry 10 --retry-delay 1 --retry-all-errors http://127.0.0.1:8081/
  held 'Compose starts a container that answers' "$(words docker-answer 200); $(tail -c 200 "$said/docker-compose.err")" grep -q compose-answers "$said/docker-answer.out"
  typed docker-group 'docker ps'
  row look 'docker without sudo' "exit $status; $(words docker-group 300)"
}

ssh_works() {
  typed sshd-start 'sudo systemctl start sshd'
  held 'the SSH server starts by hand' "exit $status; $(systemctl is-active sshd) $(words sshd-start 300)" systemctl is-active sshd
  rm -f ssh-key ssh-key.pub
  ssh-keygen -q -t ed25519 -N '' -f ssh-key
  cat ssh-key.pub >> ~/.ssh/authorized_keys
  say ssh-in ssh -i ssh-key -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null 127.0.0.1 echo signed-in
  held 'a sign-in with a new key' "$(words ssh-in 300)" grep -q signed-in "$said/ssh-in.out"
}

packages_leg() {
  local digest run all="$docker,openssh-server"
  plan_of_the_save plan-before
  preview present "$all"
  row look 'one package is there already (openssh-server)' "exit $status; $(words present 500)"
  # The test's own connection stays. A new one needs the server that Endstate installs.
  as_admin dnf -y remove --no-autoremove openssh-server > "$said/remove-sshd.out" 2>&1
  held 'test: the SSH server is gone' "$(rpm -q openssh-server)" bash -c '! rpm -q openssh-server'
  keep_list before
  plan_of_the_save plan-chosen

  which_line_works
  from_the_home_folder
  old_approval
  offline_update

  preview install-preview "$all"
  digest="$(value install-preview .digest)"
  held 'preview of all names in one line' "exit $status; $(value install-preview '[.effects[] | "\(.action) \(.nevra)"] | join(", ")')" test "$status" -eq 0
  unchanged 'the preview changed no package' before
  typed install "$as_packaged --ref $all --approve $digest"
  run="$(value install .stateRunId)"
  held 'approve installs' "exit $status; $(value install .status) $run $(words install 200)" test "$(value install .status)" = installed
  same_as before
  row look 'packages that came' "$(grep -c '^<' changes.txt) new, $(grep -c '^>' changes.txt) gone; the preview named $(value install-preview '.effects | length')"
  held 'exactly the packages of the preview came' "$(cat changes.txt)" \
    diff <(sed -n 's/^< //p' changes.txt | sed 's/-0:/-/' | sort) <(value install-preview '.effects[].nevra' | sed 's/-0:/-/' | sort)
  as_admin ls -l /var/lib/endstate/native > "$said/receipts.out" 2>&1
  row look 'the receipt' "$(cat "$said/receipts.out")"

  keep_list installed
  preview second "$all"
  row look 'the first line again, after the installation' "exit $status; $(words second 400)"
  typed second-approve "$as_packaged --ref $all --approve $digest"
  row look 'the second line again' "exit $status; $(words second-approve 400)"
  unchanged 'a second run changes no package' installed
  plan_of_the_save plan-after

  docker_works
  ssh_works

  typed undo-user "ENDSTATE_ROOT=$catalogue endstate-engine native --run-id $run --dry-run"
  row look 'undo without sudo' "exit $status; $(words undo-user 300)"
  typed undo-preview "$as_packaged --run-id $run --dry-run"
  held 'preview of the undo' "exit $status; $(value undo-preview '[.effects[] | "\(.action) \(.nevra)"] | join(", ")') $(words undo-preview 200)" test "$status" -eq 0
  unchanged 'the preview of the undo changed no package' installed
  typed undo "$as_packaged --run-id $run --approve $(value undo-preview .digest)"
  held 'the undo' "exit $status; $(value undo .status) $(words undo 200)" test "$(value undo .status)" = undone
  unchanged 'after the undo the packages are the ones from before' before
  row look 'what stays after the undo' "$(as_admin ls -d /var/lib/docker /var/lib/containerd /etc/docker /etc/containerd /etc/ssh/sshd_config /etc/ssh/ssh_host_ed25519_key 2>&1); $(getent group docker); $(ip -br link show docker0 2>&1); processes: $(pgrep -l 'dockerd|containerd|sshd' | paste -sd ' ')"
  typed undo-again "$as_packaged --run-id $run --dry-run"
  row look 'the undo again' "exit $status; $(words undo-again 300)"

  # Give the test its own connection back.
  as_admin dnf -y install openssh-server > "$said/sshd-back.out" 2>&1
  as_admin systemctl enable --now sshd
}

updated() {
  local digest run name found=''
  keep_list clean
  # Without the updates the first versions come. Then one package gets its update.
  as_admin dnf config-manager setopt updates.enabled=0 > "$said/updates-off.out" 2>&1
  preview old-versions-preview "$docker"
  digest="$(value old-versions-preview .digest)"
  typed old-versions "$as_packaged --ref $docker --approve $digest"
  run="$(value old-versions .stateRunId)"
  held 'install the first versions' "exit $status; $run; $(words old-versions 200)" test "$(value old-versions .status)" = installed
  as_admin dnf config-manager setopt updates.enabled=1 > "$said/updates-on.out" 2>&1
  as_admin dnf -q check-upgrade --refresh > "$said/upgrades.out" 2>&1
  for name in docker-buildx docker-compose docker-cli containerd moby-engine $(value old-versions '.effects[].nevra' | sed 's/-[^-]*-[^-]*$//'); do
    if grep -q "^$name\." "$said/upgrades.out"; then found="$name" && break; fi
  done
  if [ -n "$found" ]; then
    as_admin dnf -y upgrade "$found" > "$said/one-update.out" 2>&1
    row look 'the package with an update' "$found: $(rpm -q "$found")"
  else
    as_admin dnf -y reinstall docker-buildx > "$said/one-update.out" 2>&1
    row look 'no package has an update, so one is installed again' "$(tail -2 "$said/one-update.out")"
  fi
  keep_list changed
  typed undo-updated "$as_packaged --run-id $run --dry-run"
  held 'the undo after an update refuses' "exit $status; $(words undo-updated 400)" test "$status" -ne 0
  unchanged 'the refused undo changed no package' changed
  # What a person can do then: the names of the packages, with the program of the system.
  value old-versions '.effects[].nevra' | sed 's/-[^-]*-[^-]*$//' > names.txt
  as_admin dnf -y remove --no-autoremove $(cat names.txt) > "$said/by-hand.out" 2>&1
  unchanged 'afterwards dnf removes them by name' clean
}

compiler() {
  local profile="$HOME/.local/state/endstate/nix-profile/bin" zlib
  echo '{"version": 1, "name": "example", "captureOs": "linux", "apps": [], "sourceInventory": {"apt": ["build-essential", "make"]}}' > gcc.jsonc
  echo '{"version": 1, "target": "linux", "apps": {"apt:build-essential": {"alternative": "gcc"}}}' > gcc-choices.json
  typed gcc-install "~/.local/bin/endstate apply --manifest gcc.jsonc --choices gcc-choices.json --bootstrap-backends"
  row look 'Endstate installs GCC and make through Nix' "exit $status; $(value gcc-install '[.actions[]? | "\(.id): \(.status) \(.reason // "")"] | join("; ")') $(tail -c 300 "$said/gcc-install.err")"
  # shellcheck disable=SC2016
  typed gcc-found 'command -v gcc cc g++ make ld pkg-config; gcc --version'
  held 'a new terminal finds gcc' "exit $status; $(words gcc-found 500)" grep -q GCC "$said/gcc-found.out"
  # Go on with the program itself when the terminal does not find it.
  export PATH="$PATH:$profile"
  mkdir -p c && cd c || return
  printf '#include <stdio.h>\nint main(void) { puts("hello-from-c"); return 0; }\n' > hello.c
  printf '#include <iostream>\nint main() { std::cout << "hello-from-cpp\\n"; }\n' > hello.cpp
  printf '#include <stdio.h>\n#include <zlib.h>\nint main(void) { printf("zlib-%%s\\n", zlibVersion()); return 0; }\n' > z.c
  printf '#include <stdio.h>\n#include <curl/curl.h>\nint main(void) { curl_global_init(CURL_GLOBAL_DEFAULT); printf("curl-%%s\\n", curl_version()); return 0; }\n' > c.c
  printf 'hello2: hello.c\n\tcc -o hello2 hello.c\n' > Makefile
  say c-hello bash -c 'gcc -o hello hello.c && ./hello && ldd hello'
  held 'a small C program' "exit $status; $(words c-hello 400)" grep -q hello-from-c "$said/c-hello.out"
  say cpp-hello bash -c 'g++ -o hellopp hello.cpp && ./hellopp'
  held 'a small C++ program' "exit $status; $(words cpp-hello 300)" grep -q hello-from-cpp "$said/cpp-hello.out"
  say c-make bash -c 'make hello2 && ./hello2'
  held 'the same with make' "exit $status; $(words c-make 300)" grep -q hello-from-c "$said/c-make.out"

  # A library from Nix.
  cd "$work" || return
  echo '{"version": 1, "name": "example", "apps": [{"id": "zlib", "refs": {"linux": "nixpkgs#zlib.dev"}}]}' > zlib.jsonc
  typed zlib-install "~/.local/bin/endstate apply --manifest zlib.jsonc --no-bootstrap"
  row look 'Endstate installs the headers of zlib through Nix' "exit $status; $(value zlib-install '[.actions[]? | "\(.id): \(.status) \(.reason // "")"] | join("; ")') $(tail -c 300 "$said/zlib-install.err")"
  cd c || return
  say nix-library bash -c 'gcc -o z1 z.c -lz && ./z1'
  held 'a library from Nix: gcc z.c -lz' "exit $status; $(words nix-library 400)" grep -q zlib- "$said/nix-library.out"
  say nix-shell bash -c 'nix --extra-experimental-features "nix-command flakes" shell nixpkgs#zlib.dev nixpkgs#gcc --command gcc -o z2 z.c -lz && ./z2'
  held 'a library from Nix: nix shell' "exit $status; $(words nix-shell 400)" grep -q zlib- "$said/nix-shell.out"
  say nix-develop bash -c 'nix --extra-experimental-features "nix-command flakes" develop nixpkgs#zlib --command bash -c "gcc -o z3 z.c -I\$(nix --extra-experimental-features \"nix-command flakes\" build --no-link --print-out-paths nixpkgs#zlib.dev)/include -L\$(nix --extra-experimental-features \"nix-command flakes\" build --no-link --print-out-paths nixpkgs#zlib.out)/lib -lz" && LD_LIBRARY_PATH= ./z3'
  row look 'a library from Nix: nix develop with the paths by hand' "exit $status; $(words nix-develop 400)"
  printf 'with import <nixpkgs> {}; mkShell { buildInputs = [ zlib curl ]; nativeBuildInputs = [ pkg-config ]; }\n' > shell.nix
  zlib="$(nix --extra-experimental-features 'nix-command flakes' eval --raw nixpkgs#path 2> "$said/nixpkgs-path.err")"
  # shellcheck disable=SC2016
  say nix-project env "NIX_PATH=nixpkgs=$zlib" nix-shell shell.nix --run 'gcc -o z4 z.c -lz && ./z4 && gcc -o c4 c.c $(pkg-config --cflags --libs libcurl) && ./c4'
  held 'a library from Nix: a shell.nix of the project' "exit $status; $(words nix-project 400)" grep -q curl- "$said/nix-project.out"

  # A library from Fedora.
  as_admin dnf -y install zlib-ng-compat-devel libcurl-devel pkgconf-pkg-config > "$said/devel.out" 2>&1
  row look 'test: headers from Fedora' "$(rpm -q zlib-ng-compat-devel libcurl-devel)"
  as_nix_gcc="$(command -v gcc)"
  say fedora-library bash -c 'gcc -o z5 z.c -lz && ./z5'
  held 'a library from Fedora: gcc z.c -lz' "exit $status; $(words fedora-library 400)" grep -q zlib- "$said/fedora-library.out"
  say fedora-pkgconfig bash -c 'gcc -o c5 c.c $(/usr/bin/pkg-config --cflags --libs libcurl) && ./c5'
  held 'a library from Fedora: with pkg-config' "exit $status; $(words fedora-pkgconfig 400)" grep -q curl- "$said/fedora-pkgconfig.out"
  say fedora-paths bash -c 'gcc -o c6 c.c -idirafter /usr/include -L/usr/lib64 -lcurl && ./c6; ldd c6 | grep -E "libc.so|curl|not found"'
  held 'a library from Fedora: with the folders by hand' "exit $status; $(words fedora-paths 500)" grep -q curl- "$said/fedora-paths.out"

  # The compiler of Fedora, to compare.
  as_admin dnf -y install gcc gcc-c++ make > "$said/fedora-gcc.out" 2>&1
  say own-compiler bash -c '/usr/bin/gcc -o z7 z.c -lz && ./z7 && /usr/bin/gcc -o c7 c.c $(/usr/bin/pkg-config --cflags --libs libcurl) && ./c7'
  held 'to compare: the compiler of Fedora with libraries of Fedora' "exit $status; $(words own-compiler 300)" grep -q curl- "$said/own-compiler.out"
  # shellcheck disable=SC2016
  typed both-compilers 'command -v gcc cc make'
  row look 'which gcc a new terminal finds when both are there' "$(words both-compilers 200); Endstate's is $as_nix_gcc"
  typed gcc-native "$as_packaged --ref gcc --dry-run"
  row look 'gcc as a system package of Endstate' "exit $status; $(words gcc-native 300)"
}

ubuntu() {
  local name digest run
  get_endstate
  write_save
  as_admin apt-get update -qq > "$said/apt-update.out" 2>&1
  as_admin env DEBIAN_FRONTEND=noninteractive apt-get install -y -qq jq packagekit > "$said/apt-jq.out" 2>&1
  # shellcheck disable=SC1091
  row look 'the system' "$(. /etc/os-release && echo "$PRETTY_NAME"); $(dpkg-query -W python3-apt openssh-server jq 2>&1)"
  keep_list before
  plan_of_the_save plan
  preview all "$docker,openssh-server"
  row look 'all names in one line' "exit $status; $(words all 400)"
  for name in ${docker//,/ } openssh-server; do
    preview "one-$name" "$name"
    row look "preview of $name" "exit $status; $(value "one-$name" '[.effects[] | "\(.action) \(.deb)"] | join(", ")') $(cat "$said/one-$name.err" | head -c 300)"
  done
  if [ "$(value one-containerd .status)" = preview ]; then
    digest="$(value one-containerd .digest)"
    typed install "$as_packaged --ref containerd --approve $digest"
    run="$(value install .stateRunId)"
    held 'approve installs containerd' "exit $status; $(value install .status) $run $(words install 300)" test "$(value install .status)" = installed
    row look 'what the installation started by itself' "$(systemctl is-active containerd) $(systemctl is-enabled containerd)"
    typed undo-preview "$as_packaged --run-id $run --dry-run"
    typed undo "$as_packaged --run-id $run --approve $(value undo-preview .digest)"
    held 'the undo' "exit $status; $(value undo .status) $(words undo 300)" test "$(value undo .status)" = undone
    unchanged 'after the undo the packages are the ones from before' before
  fi
}

case "$leg" in
  untouched) untouched ;;
  packages) packages_leg ;;
  updated) updated ;;
  compiler) compiler ;;
  ubuntu) ubuntu ;;
  *) echo "Unknown leg $leg" >&2; exit 1 ;;
esac
exit 0
