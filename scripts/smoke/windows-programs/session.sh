#!/usr/bin/env bash
# session.sh COMMAND...: run a command with an invented home, a screen and a silent sound card.
set -euo pipefail
export TOOLS=${TOOLS:?}
export HOME=${PERSON:-/home/runner/person}
unset XDG_CONFIG_HOME XDG_DATA_HOME XDG_CACHE_HOME XDG_STATE_HOME DBUS_SESSION_BUS_ADDRESS
mkdir -p "$HOME/Things" "$HOME/Documents" "$HOME/Pictures" "$HOME/Music"
export XDG_RUNTIME_DIR=${XDG_RUNTIME_DIR:-$(mktemp -d)}
export PATH="$TOOLS/umu:$PATH" LANG=C.UTF-8 DISPLAY=:77
here=$(cd "$(dirname "$0")" && pwd)

convert -size 640x480 gradient:orange-navy -gravity center -pointsize 40 -fill white \
  -annotate 0 'an invented photo' "$HOME/Things/photo.jpg"
printf 'an invented note\nfirst line\n' > "$HOME/Things/note.txt"
python3 "$here/tone.py" "$HOME/Things/tone.wav"

if [ "${PINNED_RUNTIME:-yes}" = yes ] && [[ "$*" == *proton* ]]; then
  # umu-launcher takes the newest runtime unless one is there already.
  runtime=4.0.20261209.273066
  curl -sSfL --retry 3 -o /tmp/runtime.tar.xz \
    "https://repo.steampowered.com/steamrt4/images/$runtime/SteamLinuxRuntime_4.tar.xz"
  echo "137c4bbb3527de425518e404b9b188c88f07886fecc29504134f29e7f28ee0ef  /tmp/runtime.tar.xz" | sha256sum -c -
  mkdir -p "$HOME/.local/share/umu/steamrt4"
  tar -xf /tmp/runtime.tar.xz -C "$HOME/.local/share/umu/steamrt4" --strip-components=1
  ln -s _v2-entry-point "$HOME/.local/share/umu/steamrt4/umu"
  rm /tmp/runtime.tar.xz
fi

Xvfb :77 -screen 0 1280x900x24 +extension GLX >/tmp/xvfb.log 2>&1 &
screen=$!
trap 'kill $screen 2>/dev/null || true' EXIT
for _ in $(seq 50); do xdpyinfo >/dev/null 2>&1 && break; sleep 0.2; done
mkdir -p /tmp/window-manager /tmp/sound "$XDG_RUNTIME_DIR"
HOME=/tmp/window-manager openbox >/tmp/openbox.log 2>&1 &
HOME=/tmp/sound pulseaudio --start --exit-idle-time=-1 --load="module-null-sink sink_name=quiet" 2>/tmp/pulse.log \
  || cat /tmp/pulse.log
export PULSE_SINK=quiet
HOME=/tmp/sound pactl set-default-sink quiet || true
cd "$here"
"$@"
