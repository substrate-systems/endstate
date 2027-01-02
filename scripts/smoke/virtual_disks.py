"""Disks that are files, for carry-files.py: a virtual disk on Windows, a mapped device on Linux, a raw image on macOS.

Each image is the content of a whole disk with one partition, so that one system can hand it to another. They need
the rights of an administrator. carry-files.py refuses every computer that is not a runner of GitHub.
"""

import os
import pathlib
import plistlib
import shutil
import struct
import subprocess
import sys
import tempfile
import time
import uuid

WINDOWS, MAC = os.name == "nt", sys.platform == "darwin"
SECTOR = 512
START = 2048  # of the partition, where this script makes it
FORMATS = {"exfat": ("ExFAT", 0x07), "fat32": ("MS-DOS FAT32", 0x0C), "ntfs": ("", 0x07)}


def run(*command, text=None, must=True):
    done = subprocess.run(list(map(str, command)), input=text, capture_output=True, text=True, encoding="utf-8", errors="replace", timeout=300)
    if must and done.returncode:
        raise RuntimeError(f"{command}: exit code {done.returncode}\n{done.stdout[-3000:]}\n{done.stderr[-3000:]}")
    return done.stdout.strip()


def footer(size):
    """What Windows wants at the end of a virtual disk of a fixed size."""
    sectors = min(size // SECTOR, 65535 * 16 * 255)
    for per_track, heads in ((17, 4), (17, 8), (17, 16), (31, 16), (63, 16), (255, 16)):
        cylinders = sectors // per_track // heads
        if cylinders < 1024 or per_track in (63, 255) and cylinders < 65536:
            break
    data = bytearray(struct.pack(">8sIIQI4sI4sQQHBBII16sB", b"conectix", 2, 0x10000, 2**64 - 1, 0, b"test", 0x10000, b"Wi2k",
                                 size, size, min(cylinders, 65535), heads, per_track, 2, 0, uuid.uuid4().bytes, 0).ljust(SECTOR, b"\0"))
    data[64:68] = struct.pack(">I", ~sum(data) & 0xFFFFFFFF)
    return bytes(data)


class Disk:
    """One disk. name is its label, and letter its drive on Windows."""

    def __init__(self, folder, name, letter, image=None):
        self.name, self.letter = name, letter
        self.image = pathlib.Path(image or pathlib.Path(folder) / (name + (".vhd" if WINDOWS else ".img")))
        self.device = self.path = None

    # Each system knows its own way.

    def make(self, megabytes, kind="exfat"):
        mac_name, number = FORMATS[kind]
        if WINDOWS:
            size = "expandable" if megabytes > 1024 else "fixed"
            self.diskpart(f'create vdisk file="{self.image}" maximum={megabytes} type={size}', self.chosen(), "attach vdisk",
                          "create partition primary", f'format fs={kind} label="{self.name}" quick', f"assign letter={self.letter}")
            self.wait()
            return self
        with open(self.image, "wb") as file:
            file.truncate(megabytes << 20)
            if not MAC:
                sectors = (megabytes << 11) - START
                file.seek(440)
                file.write(os.urandom(4))
                file.seek(446)
                file.write(struct.pack("<B3sB3sII", 0, b"\xfe\xff\xff", number, b"\xfe\xff\xff", START, sectors))
                file.seek(510)
                file.write(b"\x55\xaa")
        self.connect(mount=False)
        if MAC:
            run("diskutil", "partitionDisk", self.device, "1", "MBR", mac_name, self.name, "R")
            self.mounted()
        else:
            tool = {"exfat": ["mkfs.exfat", "-L"], "fat32": ["mkfs.vfat", "-F", "32", "-n"], "ntfs": ["mkfs.ntfs", "--fast", "--force", "-L"]}[kind]
            run("sudo", *tool, self.name, self.device)
            run("sudo", "udevadm", "trigger", "--action=change", "--settle", self.device)
            self.mount()
        return self

    def connect(self, mount=True):
        if WINDOWS:
            self.diskpart(self.chosen(), "attach vdisk noerr", "online disk noerr", "attributes disk clear readonly noerr", "select partition 1",
                          f"assign letter={self.letter} noerr")
            self.wait()
        elif MAC:
            found = plistlib.loads(run("hdiutil", "attach", "-plist", "-nomount", "-imagekey", "diskimage-class=CRawDiskImage", self.image).encode())
            self.device = min((entry["dev-entry"] for entry in found["system-entities"]), key=len)
            if mount:
                run("diskutil", "mountDisk", self.device)
                self.mounted()
        else:
            with open(self.image, "rb") as file:
                table = file.read(SECTOR)[446:510]
            start, sectors = next(struct.unpack("<II", table[at + 8:at + 16]) for at in range(0, 64, 16) if table[at + 4])
            self.loop = run("sudo", "losetup", "--find", "--show", "--offset", start * SECTOR, "--sizelimit", sectors * SECTOR, self.image)
            run("sudo", "dmsetup", "create", self.name, text=f"0 {sectors} linear {self.loop} 0\n")
            self.device = "/dev/mapper/" + self.name
            run("sudo", "udevadm", "settle")
            if mount:
                self.mount()
        return self

    def mount(self):
        self.path = f"/media/{self.name}"
        run("sudo", "mkdir", "-p", self.path)
        kind = run("sudo", "blkid", "-o", "value", "-s", "TYPE", self.device)
        run("sudo", "mount", "-t", kind, "-o", f"uid={os.getuid()},gid={os.getgid()}", self.device, self.path)

    def mounted(self):
        """macOS says where it put the volume."""
        for _ in range(40):
            listing = plistlib.loads(run("diskutil", "list", "-plist", self.device).encode())
            for whole in listing["AllDisksAndPartitions"]:
                for part in whole.get("Partitions", []):
                    if part.get("MountPoint"):
                        self.path = part["MountPoint"]
                        return
            time.sleep(0.5)
        raise RuntimeError(f"{self.name} is not mounted: {listing}")

    def eject(self):
        """Take the disk out as a person should."""
        if WINDOWS:
            self.diskpart(self.chosen(), "detach vdisk")
        elif MAC:
            run("hdiutil", "detach", self.device)
        else:
            run("sudo", "umount", self.path)
            self.release()
        self.path = None

    def pull(self):
        """Take the disk away while a program writes to it."""
        if WINDOWS:
            self.diskpart(self.chosen(), "detach vdisk")
        elif MAC:
            run("hdiutil", "detach", "-force", self.device)
        else:
            run("sudo", "dmsetup", "wipe_table", self.name)  # from now on the device answers with errors
            run("sudo", "umount", "--lazy", self.path)

    def reconnect(self):
        if not WINDOWS and not MAC:
            self.release()
        return self.connect()

    def release(self):
        for attempt in range(40):
            try:
                run("sudo", "dmsetup", "remove", self.name)
                break
            except RuntimeError:
                if attempt == 39:
                    raise
                time.sleep(0.5)
        run("sudo", "losetup", "--detach", self.loop)

    def chosen(self):
        return f'select vdisk file="{self.image}"'

    def diskpart(self, *lines):
        with tempfile.NamedTemporaryFile("w", suffix=".txt", delete=False) as script:
            script.write("\n".join(lines) + "\n")
        try:
            run("diskpart", "/s", script.name)
        finally:
            os.unlink(script.name)

    def wait(self):
        self.path = self.letter + ":\\"
        for _ in range(60):
            if os.path.isdir(self.path):
                return
            time.sleep(0.5)
        raise RuntimeError(f"{self.path} does not appear")

    # An image that another system can read.

    def hand_on(self, target):
        """Write the content of the disk. It must be out."""
        shutil.copyfile(self.image, target)
        if WINDOWS:
            with open(target, "r+b") as file:
                file.truncate(os.path.getsize(target) - SECTOR)

    def take(self, source):
        """Put the image of another system in the place of this one."""
        shutil.copyfile(source, self.image)
        if WINDOWS:
            size = os.path.getsize(self.image)
            with open(self.image, "ab") as file:
                file.write(footer(size))
        return self
