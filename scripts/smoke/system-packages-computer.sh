#!/usr/bin/env bash
# Start a small virtual computer with one Linux system and run system-packages.sh
# on it as a person who may act as the administrator.
#
# The cloud image of a system has a session, services and D-Bus, which PackageKit
# and Docker need and a container does not have. It has no desktop.
#
# Usage: system-packages-computer.sh <fedora|ubuntu|debian>
# Environment: ENGINE_FOLDER, with the archive of the engine and its checksum.
set -euo pipefail

system="${1:?Name the system}"
if [ "${RUNNER_ENVIRONMENT:-}" != github-hosted ]; then
  echo 'This starts a computer and installs programs, so it runs on a hosted runner only.' >&2
  exit 1
fi
here="$(cd "$(dirname "$0")" && pwd)"
machine="$RUNNER_TEMP/computer" # the disk and the key, which nobody keeps
result="$RUNNER_TEMP/move"      # the rows and the answers
mkdir -p "$machine" "$result/said"
password="invented-$RANDOM$RANDOM"

# --- The image of the system, from the people who make it --------------------------

fetch() { curl -sSfL --retry 3 --retry-delay 5 "$@"; }

image() { # sets url, sum and hash
  local base release version
  hash=sha256sum
  case "$system" in
    ubuntu)
      # The last long-term release that Ubuntu offers as an upgrade.
      version="$(fetch https://changelogs.ubuntu.com/meta-release-lts | awk '/^Version:/ { version = $2 } /^Supported: 1/ { last = version } END { print last }' | cut -d . -f 1,2)"
      base="https://cloud-images.ubuntu.com/releases/server/$version/release"
      url="$base/ubuntu-$version-server-cloudimg-amd64.img"
      sum="$(fetch "$base/SHA256SUMS")"
      ;;
    debian)
      base=https://cloud.debian.org/images/cloud/trixie/latest
      url="$base/debian-13-generic-amd64.qcow2"
      sum="$(fetch "$base/SHA512SUMS")"
      hash=sha512sum
      ;;
    fedora)
      release="$(fetch https://fedoraproject.org/releases.json |
        jq -c '[.[] | select(.arch == "x86_64" and .subvariant == "Cloud_Base" and (.version | test("^[0-9]+$")) and (.link | test("Cloud-Base-Generic.*qcow2$")))] | max_by(.version | tonumber)')"
      url="$(jq -r .link <<< "$release")"
      sum="$(jq -r .sha256 <<< "$release")  $(basename "$url")"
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
  cat > "$machine/user-data" << DATA_END
#cloud-config
hostname: example-$system
users:
  - name: person
    shell: /bin/bash
    lock_passwd: false
    sudo: "ALL=(ALL) ALL"
    ssh_authorized_keys: ["$(cat "$machine/key.pub")"]
chpasswd:
  expire: false
  users:
    - { name: person, password: "$password", type: text }
    - { name: root, password: "$password", type: text }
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

run_leg() { # as the person, in a new sign-in
  on_it "SYSTEM='$system' PERSON_PASSWORD='$password' bash system-packages.sh $1"
}

restart() {
  local boot
  boot="$(on_it cat /proc/sys/kernel/random/boot_id)"
  ssh -p 2222 "${reach[@]}" person@127.0.0.1 "sudo -S -p '' systemctl reboot" <<< "$password" || true
  wait_for_it "$boot"
}

finish() {
  local code=$?
  set +e
  if [ -f "$machine/pid" ]; then
    on_it tar -C move -cf - said rows.md 2> /dev/null | tar -C "$result" -xf - 2> /dev/null
    kill "$(cat "$machine/pid")"
  fi
  if [ ! -s "$result/rows.md" ]; then
    echo '::error::The test did not begin. The log of this job says why.'
    exit 1
  fi
  {
    echo "### $system"
    echo
    echo '| Result | What | Shown by |'
    echo '|---|---|---|'
    cat "$result/rows.md"
  } | tee -a "$GITHUB_STEP_SUMMARY"
  if grep -q '^| breaks' "$result/rows.md"; then code=1; fi
  exit "$code"
}

trap finish EXIT
image
get_image
start
wait_for_it
on_it cloud-init status --wait || true # it also reports small faults of the image
scp -P 2222 "${reach[@]}" "$here/system-packages.sh" person@127.0.0.1:
scp -P 2222 "${reach[@]}" "$here/../../readme.md" person@127.0.0.1:endstate-readme.md
scp -r -P 2222 "${reach[@]}" "${ENGINE_FOLDER:?}" person@127.0.0.1:endstate-download
if [ "$system" != fedora ]; then
  run_leg "$system"
  exit
fi
# An empty package with a name that the gcc of Fedora replaces.
cat > "$machine/old-package.spec" << 'SPEC_END'
Name: libatomic-static
Version: 1
Release: 1
Summary: An older package
License: Apache-2.0
BuildArch: noarch
%description
An older package.
%files
SPEC_END
rpmbuild --quiet -bb --define "_topdir $machine/rpm" "$machine/old-package.spec"
scp -P 2222 "${reach[@]}" "$machine/rpm/RPMS/noarch/libatomic-static-1-1.noarch.rpm" person@127.0.0.1:old-package.rpm
run_leg untouched
restart # into the renewed system
run_leg packages
