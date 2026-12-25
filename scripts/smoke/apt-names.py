#!/usr/bin/env python3
"""Look up the APT names of the catalogue in the public package indexes of Ubuntu and Debian.

It only reads the indexes. Each row is a name, and the releases that have it.
"""
import gzip
import lzma
import sys
import urllib.error
import urllib.request

UBUNTU = ["main", "universe", "restricted", "multiverse"]
DEBIAN = ["main", "contrib", "non-free"]
RELEASES = {
    "ubuntu-24.04": ("http://archive.ubuntu.com/ubuntu", ["noble", "noble-updates"], UBUNTU, "amd64"),
    "ubuntu-26.04": ("http://archive.ubuntu.com/ubuntu", ["resolute", "resolute-updates"], UBUNTU, "amd64"),
    "ubuntu-26.04-arm64": ("http://ports.ubuntu.com/ubuntu-ports", ["resolute", "resolute-updates"], UBUNTU, "arm64"),
    "debian-12": ("http://deb.debian.org/debian", ["bookworm"], DEBIAN, "amd64"),
    "debian-13": ("http://deb.debian.org/debian", ["trixie"], DEBIAN, "amd64"),
    "debian-13-arm64": ("http://deb.debian.org/debian", ["trixie"], DEBIAN, "arm64"),
}
# Names that the catalogue may need instead of one that is not there.
OTHERS = "docker.io docker-cli docker-compose-v2 docker-compose-plugin kde-spectacle plasma-desktop".split()
NAMES = """
alacritty ardour aria2 audacity awscli bat blender brave-browser btop build-essential calibre
cherrytree clementine code codeblocks codium containerd copyq cursor deluge deluge-gtk discord
docker-buildx docker-compose dolphin-emu emacs eza fastfetch filezilla firefox flameshot freecad
freefilesync gajim gh gimp git google-chrome-stable gradle gsmartcontrol handbrake hardinfo2
hx k3b kdenlive keepass2 keepassxc keepassxc-full keepassxc-minimal kicad kodi krita ksnip
kvirc lazygit libreoffice libreoffice-base libreoffice-calc libreoffice-core libreoffice-draw
libreoffice-impress libreoffice-math libreoffice-writer maven meshlab mgba-qt mixxx moby-engine
neovim netbird nextcloud-desktop nodejs nomacs nordvpn npm nvtop obs-studio obsidian okular
openscad openshot-qt openssh-server owncloud-client pidgin plasma-workspace powershell putty
python3-spyder qbittorrent rawtherapee retroarch ripgrep scribus shotcut signal-desktop smplayer
spectacle spyder starship syncthing tailscale telegram-desktop tesseract-ocr transmission-gtk
transmission-qt vagrant vlc vorta wireguard-tools wireshark zoxide
""".split()


def index(base, suite, component, arch):
    """The packages of one index, each with its version."""
    folder = f"{base}/dists/{suite}/{component}/binary-{arch}/Packages"
    for ending, unpack in ((".xz", lzma.decompress), (".gz", gzip.decompress)):
        try:
            with urllib.request.urlopen(folder + ending, timeout=120) as answer:
                text = unpack(answer.read()).decode()
        except urllib.error.HTTPError as error:
            if error.code == 404:
                continue
            raise
        found, name = {}, ""
        for line in text.splitlines():
            if line.startswith("Package: "):
                name = line[9:]
            elif line.startswith("Version: "):
                found[name] = line[9:]
        return found
    return {}


def main():
    have = {}
    for release, (base, suites, components, arch) in RELEASES.items():
        have[release] = {}
        for suite in suites:
            for component in components:
                have[release].update(index(base, suite, component, arch))
        print(release, len(have[release]), "packages")
        if len(have[release]) < 1000:
            sys.exit(f"The index of {release} is not complete.")
    for name in sorted(set(NAMES + OTHERS)):
        missing = [release for release in have if name not in have[release]]
        versions = " ".join(f"{release}={have[release][name]}" for release in have if name in have[release])
        print("everywhere" if not missing else "nowhere" if len(missing) == len(have) else "some", name, "" if not missing else versions)


main()
