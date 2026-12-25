#!/usr/bin/env bash
# bottles.sh: the same questions to Bottles from Flathub, only through its command line.
set -uo pipefail
app=com.usebottles.bottles
result() { echo "RESULT|bottles|$1|$2|$3|$4"; }
things=$HOME/Things
flatpak remote-add --user --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo
began=$SECONDS
flatpak install --user --noninteractive flathub $app >/tmp/flatpak.log 2>&1 || tail -20 /tmp/flatpak.log
echo "installed in $((SECONDS - began)) s"
flatpak info --user $app | grep -iE 'version|commit|runtime|installed'
get() { curl -sSfL -o "$3" "$1" && echo "$2  $3" | sha256sum -c -; }
get https://github.com/notepad-plus-plus/notepad-plus-plus/releases/download/v8.9.9.1/npp.8.9.9.1.Installer.x64.exe \
  ce3267f5c4e7e42f847e00f4b20234da6150647203033cdde34a69593efc3152 "$things/npp.exe"
head -c 3000000 "$things/npp.exe" > "$things/broken.exe"
cli() { timeout 900 dbus-run-session -- flatpak run --user --filesystem="$things" --command=bottles-cli $app "$@"; }
find "$HOME" -path "$HOME/.local/share/flatpak" -prune -o -type f -print | sort > /tmp/before.txt

began=$SECONDS
cli new --bottle-name trial --environment application; code=$?
result - "3 make a space" "$([ $code = 0 ] && echo look || echo failed)" "exit $code, $((SECONDS - began)) s"
bottle=$(find "$HOME/.var/app/$app" -name bottle.yml | head -1); bottle=$(dirname "${bottle:-/nowhere/x}")
echo "space: $bottle"
grep -iE '^(Runner|DXVK|VKD3D|NVAPI|LatencyFleX|Arch|Windows|Environment|Name|Path):' "$bottle/bottle.yml"
cli info health-check 2>/dev/null | head -20
find "$HOME/.var/app/$app/data/bottles" -maxdepth 2 | sed "s#$HOME#~#" | head -40

there() { [ -f "$bottle/drive_c/Program Files/Notepad++/notepad++.exe" ] && echo True || echo False; }
cli run -b trial -e "$things/broken.exe" -- /S; code=$?
result notepad-plus-plus "1 broken installer" "$([ $code = 0 ] && echo failed || echo passed)" "exit $code, program file there=$(there)"
cli run -b trial -e "$things/npp.exe" -- /S; code=$?
sleep 20
result notepad-plus-plus "1 install without a click" "$([ "$(there)" = True ] && echo passed || echo failed)" "exit $code, program file there=$(there)"
cli --json programs -b trial | head -c 1500; echo
cli reg add -b trial -k 'HKEY_CURRENT_USER\Software\Wine\DllOverrides' -v winemenubuilder.exe -d disabled -t REG_SZ; echo "reg add: exit $?"
sleep 5
grep -n -A6 'Wine\\\\DllOverrides' "$bottle/user.reg" | head
cli new --bottle-name trial --environment application; code=$?
result - "3 make the same space again" look "exit $code, bottles now: $(find "$HOME/.var/app/$app" -name bottle.yml | wc -l)"
cli --help | sed -n '1,40p'
find "$HOME" -path "$HOME/.local/share/flatpak" -prune -o -type f -print | sort > /tmp/after.txt
echo "new outside of Bottles' own folder:"
comm -13 /tmp/before.txt /tmp/after.txt | grep -v "/.var/app/$app/" | sed "s#$HOME#~#" | head
result - "8 size" look "Bottles' folder $(du -sm "$HOME/.var/app/$app" | cut -f1) MB, its Flatpak with runtimes $(du -sm "$HOME/.local/share/flatpak" | cut -f1) MB, the space $(du -sm "$bottle" | cut -f1) MB"
