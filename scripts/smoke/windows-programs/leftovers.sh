#!/usr/bin/env bash
# leftovers.sh distro|proton: install a program with a runner as it comes, remove its space, list what stays in the home.
set -uo pipefail
runner=$1
export WINEPREFIX=$HOME/space WINEDEBUG=-all
unset WINEDLLOVERRIDES
installer=$HOME/Downloads/viewer.msi
mkdir -p "$HOME/Downloads"
curl -sSfL -o "$installer" https://github.com/sylikc/jpegview/releases/download/v1.3.46/JPEGView64_en-us_1.3.46.msi
echo "3108a85b5d408fa17027b25454f0ee7e7b450e680dbc1dab68d26d9099e18bf2  $installer" | sha256sum -c - || exit 1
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
timeout 300 "${run[@]}" msiexec /i "Z:${installer//\//\\}" /qn
echo "installer exit $?"
find "$WINEPREFIX" -name JPEGView.exe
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
echo "RESULT|$runner|jpegview|4 a runner as it comes, space removed|look|$(wc -l < /tmp/left.txt) files stay in the home"
