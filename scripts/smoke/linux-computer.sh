#!/usr/bin/env bash
# Start a small virtual computer with one Linux system and run a leg of
# whole-move-linux.sh on it as an ordinary person.
#
# A container has no session of its own, no services and often no closed spaces
# for Flatpak. The cloud image of a system has all three, and a hosted runner can
# start it. It has no desktop.
#
# Usage: linux-computer.sh <debian|ubuntu|fedora|arch|opensuse> <first|second>
# Environment: ENGINE (release tag, empty for the newest), GITHUB_REPOSITORY, and
# for "second" FROM, the system that the Linux save comes from. The second computer
# has two people: "person" may act as the administrator, "visitor" may not.
set -euo pipefail

system="${1:?Name the system}" leg="${2:?Name the leg}"
if [ "${RUNNER_ENVIRONMENT:-}" != github-hosted ]; then
  echo 'This starts a computer and installs programs, so it runs on a hosted runner only.' >&2
  exit 1
fi
if [[ -n "${ENGINE:-}" && ! "$ENGINE" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "Name the release as in v1.2.3, not $ENGINE." >&2
  exit 1
fi
here="$(cd "$(dirname "$0")" && pwd)"
machine="$RUNNER_TEMP/computer" # the disk and the key, which nobody keeps
result="$RUNNER_TEMP/move"      # the rows, the answers and the save
mkdir -p "$machine" "$result/said" "$result/saves"
password="invented-$RANDOM$RANDOM"
visitor_password="invented-$RANDOM$RANDOM"

# --- The image of the system, from the people who make it --------------------------

fetch() { curl -sSfL --retry 3 --retry-delay 5 "$@"; }

image() { # sets url, sum and hash
  local base release version
  hash=sha256sum
  case "$system" in
    debian)
      release="$(fetch https://deb.debian.org/debian/dists/stable/Release)"
      version="$(sed -n 's/^Version: \([0-9]*\).*/\1/p' <<< "$release")"
      base="https://cloud.debian.org/images/cloud/$(sed -n 's/^Codename: //p' <<< "$release")/latest"
      url="$base/debian-$version-genericcloud-amd64.qcow2"
      hash=sha512sum
      sum="$(fetch "$base/SHA512SUMS")"
      ;;
    ubuntu)
      # The last long-term release that Ubuntu offers as an upgrade.
      version="$(fetch https://changelogs.ubuntu.com/meta-release-lts | awk '/^Version:/ { version = $2 } /^Supported: 1/ { last = version } END { print last }' | cut -d . -f 1,2)"
      base="https://cloud-images.ubuntu.com/releases/server/$version/release"
      url="$base/ubuntu-$version-server-cloudimg-amd64.img"
      sum="$(fetch "$base/SHA256SUMS")"
      ;;
    fedora)
      release="$(fetch https://fedoraproject.org/releases.json |
        jq -c '[.[] | select(.arch == "x86_64" and .subvariant == "Cloud_Base" and (.version | test("^[0-9]+$")) and (.link | test("Cloud-Base-Generic.*qcow2$")))] | max_by(.version | tonumber)')"
      url="$(jq -r .link <<< "$release")"
      sum="$(jq -r .sha256 <<< "$release")  $(basename "$url")"
      ;;
    arch)
      url=https://geo.mirror.pkgbuild.com/images/latest/Arch-Linux-x86_64-cloudimg.qcow2
      sum="$(fetch "$url.SHA256")"
      ;;
    opensuse)
      url=https://download.opensuse.org/tumbleweed/appliances/openSUSE-Tumbleweed-Minimal-VM.x86_64-Cloud.qcow2
      sum="$(fetch "$url.sha256")"
      ;;
    *) echo "Unknown system $system" >&2; exit 1 ;;
  esac
}

get_image() {
  local have
  echo "Image: $url"
  fetch -o "$machine/disk.qcow2" "$url"
  # A checksum file may name the image by its dated name, so the sum alone decides.
  have="$("$hash" "$machine/disk.qcow2" | cut -d ' ' -f 1)"
  if ! grep -qiw "$have" <<< "$sum"; then
    echo "::error::The image $url does not have its published checksum."
    return 1
  fi
  qemu-img resize "$machine/disk.qcow2" 45G
}

# --- The computer --------------------------------------------------------------------

start() {
  # The runner can use the processor's virtualisation, and its user may not yet.
  echo 'KERNEL=="kvm", GROUP="kvm", MODE="0666", OPTIONS+="static_node=kvm"' | sudo tee /etc/udev/rules.d/99-kvm.rules > /dev/null
  sudo udevadm control --reload-rules
  sudo udevadm trigger --name-match=kvm
  sudo udevadm settle
  ssh-keygen -q -t ed25519 -N '' -f "$machine/key"
  # The administrator has the same password as the person, because openSUSE asks for that one.
  cat > "$machine/user-data" << DATA_END
#cloud-config
hostname: example-$system
users:
  - name: person
    shell: /bin/bash
    lock_passwd: false
    sudo: "ALL=(ALL) ALL"
    ssh_authorized_keys: ["$(cat "$machine/key.pub")"]
  - name: visitor
    shell: /bin/bash
    lock_passwd: false
    ssh_authorized_keys: ["$(cat "$machine/key.pub")"]
chpasswd:
  expire: false
  users:
    - { name: person, password: "$password", type: text }
    - { name: root, password: "$password", type: text }
    - { name: visitor, password: "$visitor_password", type: text }
ssh_pwauth: false
write_files:
  - { path: /etc/endstate-test-computer, content: "This computer exists for one test." }
DATA_END
  cloud-localds "$machine/seed.img" "$machine/user-data"
  qemu-system-x86_64 -name "$system" -enable-kvm -cpu host -smp "$(nproc)" -m 8192 \
    -drive "file=$machine/disk.qcow2,if=virtio,cache=unsafe" \
    -drive "file=$machine/seed.img,if=virtio,format=raw,readonly=on" \
    -netdev user,id=net,hostfwd=tcp:127.0.0.1:2222-:22 -device virtio-net-pci,netdev=net \
    -device virtio-rng-pci -display none -serial "file:$result/said/console.log" \
    -daemonize -pidfile "$machine/pid"
}

reach=(-i "$machine/key" -o BatchMode=yes -o ConnectTimeout=5 -o ServerAliveInterval=30 -o LogLevel=ERROR
  -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null)
on_it() { ssh -n -p 2222 "${reach[@]}" person@127.0.0.1 "$@"; }

wait_for_it() { # [boot that is over]
  local boot
  for _ in $(seq 90); do
    boot="$(on_it cat /proc/sys/kernel/random/boot_id 2> /dev/null || true)"
    if [ -n "$boot" ] && [ "$boot" != "${1:-}" ]; then return; fi
    sleep 5
  done
  echo '::error::The computer does not answer.'
  tail -60 "$result/said/console.log"
  return 1
}

as_visitor() { ssh -n -p 2222 "${reach[@]}" visitor@127.0.0.1 "$@"; }

run_leg() { # as the person, in a new sign-in
  on_it "SYSTEM='$system' FROM='${FROM:-}' ENGINE='${ENGINE:-}' GITHUB_REPOSITORY='$GITHUB_REPOSITORY' PERSON_PASSWORD='$password' bash whole-move-linux.sh $1"
}

run_visitor() {
  as_visitor mkdir -p move/incoming
  scp -P 2222 "${reach[@]}" "$here/whole-move-linux.sh" visitor@127.0.0.1:
  if [ -f "$RUNNER_TEMP/incoming/from-windows.endstate" ]; then
    scp -P 2222 "${reach[@]}" "$RUNNER_TEMP/incoming/from-windows.endstate" visitor@127.0.0.1:move/incoming/
  fi
  as_visitor "SYSTEM='$system' ENGINE='${ENGINE:-}' GITHUB_REPOSITORY='$GITHUB_REPOSITORY' PERSON_PASSWORD='$visitor_password' bash whole-move-linux.sh visitor"
}

finish() {
  local code=$?
  set +e
  if [ -f "$machine/pid" ]; then
    on_it tar -C move -cf - said saves rows.md 2> /dev/null | tar -C "$result" -xf - 2> /dev/null
    if [ "$leg" = second ]; then
      mkdir -p "$result/visitor"
      as_visitor tar -C move -cf - said rows.md 2> /dev/null | tar -C "$result/visitor" -xf - 2> /dev/null
      cat "$result/visitor/rows.md" >> "$result/rows.md"
    fi
    kill "$(cat "$machine/pid")"
  fi
  {
    echo "### $leg computer: $system"
    echo
    if [ -s "$result/rows.md" ]; then
      echo '| Result | What | Shown by |'
      echo '|---|---|---|'
      cat "$result/rows.md"
    else
      echo 'The test did not begin. The log of this job says why.'
      code=1
    fi
  } >> "$GITHUB_STEP_SUMMARY"
  if grep -q '^| breaks a contract ' "$result/rows.md"; then
    grep '^| breaks a contract ' "$result/rows.md"
    echo '::error::A contract is broken. The summary of this job has the rows.'
    code=1
  fi
  exit "$code"
}

trap finish EXIT
image
get_image
start
wait_for_it
on_it cloud-init status --wait || true # it also reports small faults of the image
scp -P 2222 "${reach[@]}" "$here/whole-move-linux.sh" person@127.0.0.1:
if [ "$leg" = second ]; then
  on_it mkdir -p move/incoming
  for save in "$RUNNER_TEMP"/incoming/*.endstate; do
    [ -f "$save" ] || continue
    case "$(basename "$save")" in from-windows.endstate) name=from-windows.endstate ;; *) name=from-linux.endstate ;; esac
    scp -P 2222 "${reach[@]}" "$save" "person@127.0.0.1:move/incoming/$name"
  done
fi
run_leg prepare
# A system that renewed its kernel can load no part of the old one before a restart.
boot="$(on_it cat /proc/sys/kernel/random/boot_id)"
ssh -p 2222 "${reach[@]}" person@127.0.0.1 "sudo -S -p '' systemctl reboot" <<< "$password" || true
wait_for_it "$boot"
if [ "$leg" = second ]; then
  run_leg bare
  # What stops the visitor turns the job red, and the person goes on.
  run_visitor || visitor_stopped=yes
fi
run_leg "$leg"
if [ -n "${visitor_stopped:-}" ]; then
  echo '::error::The part of the person without the right of an administrator stopped.'
  exit 1
fi
