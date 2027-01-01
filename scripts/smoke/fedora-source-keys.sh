#!/usr/bin/env bash
# Shows what a system update does on Fedora when the maker of one package source changes its key or lets it end.
# Two sources of our own: "system" stands for the distribution, "maker" for the maker of one program.
# Use: fedora-source-keys.sh            on a machine with Docker, runs every case in a new container
#      fedora-source-keys.sh prepare    in the container
#      fedora-source-keys.sh case BAD SIGNED SKIP    in the container
set -euo pipefail

image=${FEDORA_IMAGE:-fedora:45}

new_key() { # NAME EXPIRY
  gpg --batch --quiet --passphrase '' --quick-gen-key "$1" rsa3072 sign "$2"
}

build() { # SOURCE PACKAGE VERSION KEY
  local top=/work/build
  mkdir -p "$top" "/work/$1"
  cat > "$top/$2.spec" <<SPEC
Name: $2
Version: $3
Release: 1
Summary: A package of this trial
License: Apache-2.0
BuildArch: noarch
%description
A package of this trial.
%files
SPEC
  rpmbuild --quiet --define "_topdir $top" -bb "$top/$2.spec"
  rpmsign --define "_gpg_name $4" --define "_openpgp_sign_id $4" --addsign "$top/RPMS/noarch/$2-$3-1.noarch.rpm" > /dev/null
  mv "$top/RPMS/noarch/$2-$3-1.noarch.rpm" "/work/$1/"
}

lists() { # SOURCE KEY
  createrepo_c --quiet "/work/$1"
  rm -f "/work/$1/repodata/repomd.xml.asc"
  gpg --batch --quiet --local-user "$2" --armor --detach-sign "/work/$1/repodata/repomd.xml"
}

source_file() { # SOURCE SIGNED SKIP
  cat > "/etc/yum.repos.d/trial-$1.repo" <<REPO
[trial-$1]
name=trial $1
baseurl=file:///work/$1
enabled=1
gpgcheck=1
repo_gpgcheck=$2
skip_if_unavailable=$3
gpgkey=file:///work/$1.asc
REPO
}

update() { dnf -y --refresh --disablerepo='*' --enablerepo='trial-*' "$@"; }

case ${1:-all} in
prepare)
  dnf -y install rpm-build rpm-sign createrepo_c gnupg2 > /dev/null
  ;;
case)
  bad=$2 signed=$3 skip=$4
  export GNUPGHOME=/work/keys
  mkdir -p "$GNUPGHOME"
  chmod 0700 "$GNUPGHOME"
  life=1y
  [[ $bad == ended* ]] && life=seconds=60
  new_key system@trial.invalid 1y
  new_key maker@trial.invalid "$life"
  made=$(date +%s)
  gpg --armor --export system@trial.invalid > /work/system.asc
  gpg --armor --export maker@trial.invalid > /work/maker.asc
  build system trial-system 1 system@trial.invalid
  build maker trial-maker 1 maker@trial.invalid
  lists system system@trial.invalid
  lists maker maker@trial.invalid
  source_file system 0 0
  source_file maker "$signed" "$skip"
  update install trial-system trial-maker > /work/install.log 2>&1 || { cat /work/install.log; exit 1; }

  build system trial-system 2 system@trial.invalid
  lists system system@trial.invalid
  package=maker@trial.invalid list=maker@trial.invalid
  case $bad in
  none) ;;
  changed) new_key other@trial.invalid 1y; package=other@trial.invalid list=other@trial.invalid ;;
  changed-package) new_key other@trial.invalid 1y; package=other@trial.invalid ;;
  ended) ;; # signed while the key was good, and read after its end
  ended-longer) # the maker gave the same key a later end, and this computer has the old copy
    sleep $((made + 65 - $(date +%s)))
    gpg --batch --quiet --quick-set-expire "$(gpg --list-keys --with-colons maker@trial.invalid | awk -F: '/^fpr/{print $10; exit}')" 1y
    ;;
  esac
  build maker trial-maker 2 "$package"
  lists maker "$list"
  if [[ $bad == ended ]]; then
    now=$(date +%s)
    ((now < made + 60)) || { echo "the key ended too early for this case"; exit 1; }
    sleep $((made + 65 - now))
  fi

  code=0
  update upgrade > /work/update.log 2>&1 || code=$?
  echo "RESULT bad=$bad signed_lists=$signed skip=$skip exit=$code system=$(rpm -q --qf '%{VERSION}' trial-system) maker=$(rpm -q --qf '%{VERSION}' trial-maker)"
  tail -n 14 /work/update.log | sed 's/^/    /'
  ;;
all)
  here=$(cd "$(dirname "$0")" && pwd)
  name=endstate-fedora-keys-$$
  trap 'docker rm -f "$name" > /dev/null 2>&1 || true' EXIT
  docker run --name "$name" -v "$here:/trial:ro" "$image" bash /trial/fedora-source-keys.sh prepare
  docker commit "$name" "$name:ready" > /dev/null
  failed=0
  for bad in none changed changed-package ended ended-longer; do
    for lists in "0 1" "1 1" "1 0"; do
      # shellcheck disable=SC2086 # two arguments
      docker run --rm -v "$here:/trial:ro" "$name:ready" bash /trial/fedora-source-keys.sh case "$bad" $lists || { echo "RESULT bad=$bad lists=$lists did not run"; failed=1; }
    done
  done
  exit "$failed"
  ;;
*) echo "unknown: $1" >&2; exit 2 ;;
esac
