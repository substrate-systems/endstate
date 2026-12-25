#!/usr/bin/env bash
# leftovers.sh distro|proton: install a program with a runner as it comes, remove its space, list what stays in the home.
set -uo pipefail
runner=$1
export WINEPREFIX=$HOME/space WINEDEBUG=-all
unset WINEDLLOVERRIDES
installer=$HOME/Downloads/notepad.exe
mkdir -p "$HOME/Downloads"
curl -sSfL -o "$installer" https://github.com/notepad-plus-plus/notepad-plus-plus/releases/download/v8.9.9.1/npp.8.9.9.1.Installer.x64.exe
echo "ce3267f5c4e7e42f847e00f4b20234da6150647203033cdde34a69593efc3152  $installer" | sha256sum -c - || exit 1
list() { (cd "$HOME" && find . \( -path ./space -o -path ./.local/share/umu \) -prune -o -type f -printf '%p %s\n' | sort); }
list > /tmp/before.txt
if [ "$runner" = proton ]; then
  mkdir -p "$TOOLS/ge"
  curl -sSfL "$(python3 -c 'import json;print(json.load(open("runners.json"))["proton"]["url"])')" | tar -xJ -C "$TOOLS/ge" --strip-components=1 2>/dev/null \
    || curl -sSfL "$(python3 -c 'import json;print(json.load(open("runners.json"))["proton"]["url"])')" | tar -xz -C "$TOOLS/ge" --strip-components=1
  export PROTONPATH=$TOOLS/ge GAMEID=umu-default UMU_RUNTIME_UPDATE=0
  run=(umu-run)
  "${run[@]}" wineboot -u
else
  wine --version
  run=(wine)
  # Without an answer it would ask for Mono and Gecko in a window.
  WINEDLLOVERRIDES="mscoree=d;mshtml=d" wineboot -u
fi
timeout 300 "${run[@]}" "$installer" /S
echo "installer exit $?"
sleep 15
list > /tmp/between.txt
echo "=== $runner: new in the home after the installation"
diff /tmp/before.txt /tmp/between.txt | sed -n 's/^> //p' | head -60
find "$HOME/.local/share/applications" -name '*.desktop' -exec sh -c 'echo "--- $1"; cat "$1"' _ {} \; 2>/dev/null | head -40
[ "$runner" = proton ] || wineserver -k
sleep 3
rm -rf "$WINEPREFIX"
list > /tmp/after.txt
echo "=== $runner: still there after the space is gone"
diff /tmp/before.txt /tmp/after.txt | sed -n 's/^> //p' | tee /tmp/left.txt | head -60
echo "RESULT|$runner|notepad-plus-plus|4 a runner as it comes, space removed|look|$(wc -l < /tmp/left.txt) files stay in the home"
