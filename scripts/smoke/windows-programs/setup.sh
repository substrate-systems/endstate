#!/usr/bin/env bash
# Prepare a hosted Ubuntu 24.04 machine: a screen without a monitor, sound without a card, the tools.
set -euo pipefail
tools=${TOOLS:?}
get() { # url sha256 file
  curl -sSfL --retry 3 -o "$3" "$1"
  echo "$2  $3" | sha256sum -c - >/dev/null || { sha256sum "$3"; return 1; }
}
sudo apt-get update -qq
sudo DEBIAN_FRONTEND=noninteractive apt-get install -yqq --no-install-recommends \
  xvfb openbox xdotool wmctrl imagemagick x11-utils pulseaudio pulseaudio-utils bubblewrap curl xz-utils \
  mesa-vulkan-drivers libgl1-mesa-dri libglx-mesa0 libegl1 libgl1 libvulkan1 vulkan-tools mesa-utils \
  libfreetype6 libfontconfig1 libgnutls30t64 libx11-6 libxext6 libxi6 libxrandr2 libxcursor1 libxfixes3 \
  libxrender1 libxcomposite1 libxinerama1 libxxf86vm1 libpulse0 libasound2t64 libdbus-1-3 libudev1 libunwind8 \
  libsdl2-2.0-0 fonts-dejavu-core fonts-liberation p7zip-full flatpak dbus python3-yaml tesseract-ocr libimage-exiftool-perl >/dev/null
# Ubuntu 24.04 stops programs from making a room of their own (user namespaces). Fedora does not.
echo "limit on user namespaces before: $(sysctl -n kernel.apparmor_restrict_unprivileged_userns)"
sudo sysctl -q kernel.apparmor_restrict_unprivileged_userns=0
mkdir -p "$tools"
get https://github.com/Open-Wine-Components/umu-launcher/releases/download/1.4.4/umu-launcher-1.4.4-zipapp.tar \
  eb590691841f7fad3fc3ad8fd5db4ccb87849fe7948e62b28ece7a4ee48cc851 "$tools/umu.tar"
tar -xf "$tools/umu.tar" -C "$tools" && rm "$tools/umu.tar"
find "$tools" -type f | head
