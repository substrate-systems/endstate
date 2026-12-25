#!/bin/bash
# Shows how APT itself treats an update that a distribution gives out in steps, and a held
# package. It runs as root in a new container, with a small repository that it makes here.
set -u
export DEBIAN_FRONTEND=noninteractive LC_ALL=C
apt-get update -qq >/dev/null && apt-get install -y -qq python3-apt dpkg-dev >/dev/null 2>&1
repo=/srv/steps; mkdir -p "$repo"

package() { # name version extra-field
  local folder; folder=$(mktemp -d); chmod 755 "$folder"; mkdir "$folder/DEBIAN"
  printf 'Package: %s\nVersion: %s\nArchitecture: all\nMaintainer: Example <example@example.invalid>\nDescription: An example\n%s' \
    "$1" "$2" "${3:-}" > "$folder/DEBIAN/control"
  dpkg-deb -b "$folder" "$repo/$1_$2_all.deb" >/dev/null
}
package steps-lib 1
package steps-lib 2
package steps-app 1 $'Depends: steps-lib (>= 2)\n'
# The second version is for none of the computers yet.
(cd "$repo" && dpkg-scanpackages -m . 2>/dev/null | awk '/^Version: 2$/ {print; print "Phased-Update-Percentage: 0"; next} {print}' > Packages)
echo "deb [trusted=yes] file:$repo ./" > /etc/apt/sources.list.d/steps.list
# A container counts as a build machine, which gets every update. A desktop is none.
echo 'APT::Get::Never-Include-Phased-Updates "true";' > /etc/apt/apt.conf.d/99steps
apt-get update -qq

. /etc/os-release
version() { dpkg-query -W -f '${Version}' steps-lib; }
row() { echo "$PRETTY_NAME | $1 | $2"; }
back() { apt-get install -y -qq --allow-downgrades steps-lib=1 >/dev/null 2>&1; apt-mark "$1" steps-lib >/dev/null; }
marks() {
  python3 - <<'PY'
import apt
cache = apt.Cache()
cache["steps-app"].mark_install()
print({p.name: ("upgrade" if p.is_installed and p.marked_upgrade else "delete" if p.marked_delete else "install") for p in cache.get_changes()}, "broken", cache.broken_count)
PY
}

back auto
row "the installed version" "$(version)"
row "python3-apt installs the app with" "$(marks)"
apt -y upgrade > /tmp/upgrade 2>&1; status=$?
row "after apt upgrade" "$(version), exit $status; $(grep -i -A2 'phas\|kept\|not upgrad' /tmp/upgrade | tr '\n' ' ')"
back auto
apt -y install --only-upgrade steps-lib > /tmp/only 2>&1; status=$?
row "after apt install --only-upgrade" "$(version), exit $status"
row "marked as installed by hand after it" "$(apt-mark showmanual steps-lib | grep . || echo no)"
row "python3-apt installs the app then with" "$(marks)"
back auto; apt-mark hold steps-lib >/dev/null
row "held: python3-apt installs the app with" "$(marks 2>&1 | tail -1)"
apt -y install --only-upgrade steps-lib > /tmp/held 2>&1; status=$?
row "held: after apt install --only-upgrade" "$(version), exit $status; $(tail -4 /tmp/held | tr '\n' ' ')"

# Which repositories the engine takes for read, with the function of the engine itself.
read_ones() {
  python3 - <<'PY'
import os, re
import apt, apt_pkg
code = open("/engine/transaction.py").read()
exec(re.search(r"^def has_list.*?(?=^def )", code, re.S | re.M)[0])
cache = apt.Cache()
print(*(f"{r.uri} {r.dist}: {'read' if has_list(r) else 'not read'} {[(i.label, i.exists) for i in r.index_files]}" for r in cache._list.list), sep="; ")
PY
}
row "after an update" "$(read_ones 2>&1)"
mkdir -p /srv/vendor; : > /srv/vendor/Packages
echo "deb [trusted=yes] file:/srv/vendor ./" > /etc/apt/sources.list.d/vendor.list
row "with a folder that was just added" "$(read_ones 2>&1)"
apt-get update -qq
row "and after the update (it has no package)" "$(read_ones 2>&1)"
rm /etc/apt/sources.list.d/vendor.list
dpkg --add-architecture i386
row "with a second architecture that was just added" "$(read_ones 2>&1)"
row "the names of a package of each architecture" "$(python3 -c 'import apt
c = apt.Cache()
print([(p.name, p.shortname, p.fullname) for p in c if p.shortname == "dpkg"])' 2>&1 | tail -1)"
apt-get update -qq 2>/dev/null
row "and after the update" "$(read_ones 2>&1); $(python3 -c 'import apt
c = apt.Cache()
print([(p.name, p.shortname, p.fullname) for p in c if p.shortname == "libc6"])' 2>&1 | tail -1)"
dpkg --remove-architecture i386
apt-get update -qq

# What python3-apt knows with and without lists, and without a repository in the settings.
lists() {
  python3 - <<'PY'
import apt
cache = apt.Cache()
name = "gsmartcontrol"
print("repositories", len(cache._list.list), "lists", sum(not f.not_source for f in cache._cache.file_list),
      name, "known" if name in cache else "not known", "candidate", bool(name in cache and cache[name].candidate))
PY
}
row "with lists" "$(lists)"
rm -rf /var/lib/apt/lists/*
row "after the lists are gone" "$(lists); $(read_ones 2>&1)"
mv /etc/apt/sources.list.d /etc/apt/sources.away; mkdir /etc/apt/sources.list.d; rm -f /etc/apt/sources.list
row "without a repository" "$(lists); apt update: $(apt-get update >/dev/null 2>&1; echo exit $?)"
