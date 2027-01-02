#!/usr/bin/env python3
"""Carry invented files from one system to another with the finished commands and disks that are files.

    carry-files.py old <engine> <folder>   make the files, the disk and the copy; <folder> gets what the new computer needs
    carry-files.py new <engine> <folder>   bring the copy in <folder> to this computer, stop it twice, and take it back

It writes into the real folders of the account and needs the rights of an administrator, so it runs only on a computer
that GitHub throws away. The workflow cross-os-transfer.yml starts it by hand. See docs/testing/carry-files.md.
"""

import ctypes
import hashlib
import json
import os
import pathlib
import random
import shutil
import signal
import subprocess
import sys
import tempfile
import threading
import time
import unicodedata
import zipfile

from virtual_disks import MAC, WINDOWS, Disk

SYSTEM = "windows" if WINDOWS else "macos" if MAC else "linux"
MANY = 400
OLD_DATE = 981173106  # in 2001; an even second, as FAT32 holds it
CYRILLIC = "ы"
LETTER = b"a letter of the new computer"
failures = []


def show(what, detail=""):
    print("PROOF", what, detail, flush=True)


def check(what, good, detail=""):
    """Goes on after a miss, so that one run names all of them."""
    if good:
        show("yes:", what)
    else:
        failures.append(what)
        show("NO:", f"{what} {str(detail)[:3000]}")


def long(path):
    """A path that Windows takes at any length."""
    path = os.path.abspath(path)
    return "\\\\?\\" + path if WINDOWS and not path.startswith("\\\\") else path


def write(path, content, date=OLD_DATE):
    os.makedirs(os.path.dirname(long(path)), exist_ok=True)
    with open(long(path), "wb") as file:
        file.write(content)
    os.utime(long(path), (date, date))


def digest(path):
    with open(long(path), "rb") as file:
        return hashlib.file_digest(file, "sha256").hexdigest()


def files_below(top):
    """Each file below a folder. Links are not followed."""
    for folder, _, names in os.walk(long(top)):
        for name in names:
            path = os.path.join(folder, name)
            if not os.path.islink(path):
                yield path


class Engine:
    def __init__(self, program):
        self.program = os.path.abspath(program)

    def start(self, *args):
        group = {"creationflags": subprocess.CREATE_NEW_PROCESS_GROUP} if WINDOWS else {}
        return subprocess.Popen([self.program, *map(str, args), "--json"], stdout=subprocess.PIPE, stderr=subprocess.PIPE, stdin=subprocess.DEVNULL, **group)

    def end(self, process, what):
        out, errors = process.communicate(timeout=1500)
        try:
            return json.loads(out.decode("utf-8"))
        except ValueError:
            sys.exit(f"{what}: no answer, exit code {process.returncode}: {out[-3000:]}\n{errors[-3000:]}")

    def answer(self, *args):
        began = time.monotonic()
        envelope = self.end(self.start(*args), " ".join(map(str, args)))
        data, error = envelope.get("data") or {}, envelope.get("error") or {}
        brief = {key: data[key] for key in ("state", "stopped", "check", "chosen", "copied", "kept", "checked", "brought", "alreadyHere", "taken", "warnings") if key in data}
        print(f"$ {' '.join(map(str, args))}\n  {time.monotonic() - began:.0f} s {error.get('code', 'ok')} {json.dumps(brief)}", flush=True)
        return data, error.get("code"), envelope

    def files(self, *args):
        data, code, envelope = self.answer("files", *args)
        if code:
            check(f"files {args[0]} answers", False, envelope.get("error"))
        return data


def reasons(rows):
    return {row["reason"]: row["files"] for row in rows or []}


def places(engine):
    """The usual folders of this account, as the finished command names them."""
    scan = engine.files("scan", "--only", "documents")
    return {place["id"]: place["path"] for place in scan["places"]}


# The old computer


def outside_folder():
    """A folder that is not below the home folder."""
    path = {"windows": "C:\\Endstate outside", "linux": "/srv/Endstate outside", "macos": "/Users/Shared/Endstate outside"}[SYSTEM]
    if SYSTEM == "linux":
        subprocess.run(["sudo", "install", "-d", "-o", str(os.getuid()), path], check=True)
    os.makedirs(path, exist_ok=True)
    return path


def mark(path):
    """The mark of a file that came from the internet."""
    if WINDOWS:
        with open(path + ":Zone.Identifier", "w") as stream:
            stream.write("[ZoneTransfer]\r\nZoneId=3\r\n")
    elif MAC:
        subprocess.run(["xattr", "-w", "com.apple.quarantine", "0081;00000000;Example;", path], check=True)
    else:
        os.setxattr(path, "user.xdg.origin.url", b"https://example.com/tool")


def has_mark(path):
    if WINDOWS:
        try:
            with open(long(path) + ":Zone.Identifier") as stream:
                return "ZoneId=3" in stream.read()
        except OSError:
            return False
    return MAC and "com.apple.quarantine" in subprocess.run(["xattr", path], capture_output=True, text=True).stdout


def make_files(documents, pictures, outside):
    """Gives the special cases by name, each with its path, and says which ones this system cannot hold."""
    made = {}

    def add(case, path, content=None):
        content = content or f"{case} from {SYSTEM}".encode()
        try:
            write(path, content)
        except OSError as error:
            show("this system holds no such file:", f"{case} ({type(error).__name__}, {error.errno})")
            return
        made[case] = path

    chance = random.Random(7)
    for number in range(MANY):
        write(os.path.join(documents, "Many", f"{number:04}.dat"), chance.randbytes(3000 + number))
    for number in range(4):
        write(os.path.join(pictures, "2019", f"photo {number}.jpg"), chance.randbytes(6 << 20))
    add("letter", os.path.join(documents, "letter.txt"))
    add("long path", os.path.join(documents, "Long", *[f"{letter * 40} folder" for letter in "abcdefgh"], "deep.txt"))
    special = os.path.join(documents, "Special")
    add("200 Cyrillic letters", os.path.join(special, CYRILLIC * 196 + ".txt"))
    if "200 Cyrillic letters" not in made:
        add("120 Cyrillic letters", os.path.join(special, CYRILLIC * 116 + ".txt"))
    if not WINDOWS:  # there the colon begins the name of a stream
        add("colon", os.path.join(special, "Meeting 10:30.txt"))
    add("accent in one letter", os.path.join(special, unicodedata.normalize("NFC", "Café.txt")))
    add("case, large", os.path.join(special, "Notes.txt"))
    for case, name in (("case, small", "notes.txt"), ("accent in two letters", unicodedata.normalize("NFD", "Café.txt"))):
        if os.path.exists(os.path.join(special, name)):
            show("this system takes two names for one:", case)
        else:
            add(case, os.path.join(special, name))
    add("program", os.path.join(documents, "tool.exe"))
    mark(made["program"])
    add("profile", os.path.join(documents, "PowerShell", "profile.ps1"))
    if not WINDOWS:
        add("profile under a short name", os.path.join(documents, "POWERS~1", "profile.ps1"))
    add("outside the home folder", os.path.join(outside, "plan.txt"))
    return made


def case_sensitive_volume(folder):
    """A folder on macOS and Windows that tells large letters from small ones."""
    if WINDOWS:
        path = os.path.join(folder, "Two cases")
        os.makedirs(path)
        done = subprocess.run(["fsutil", "file", "setCaseSensitiveInfo", path, "enable"], capture_output=True, text=True)
        show("a folder that tells large letters from small ones:", "made" if done.returncode == 0 else done.stdout.strip()[:200])
        return path if done.returncode == 0 else None
    image = os.path.join(folder, "cases.dmg")
    subprocess.run(["hdiutil", "create", "-size", "40m", "-fs", "Case-sensitive APFS", "-volname", "Two cases", "-attach", image], check=True, capture_output=True)
    return "/Volumes/Two cases"


class HeldOpen:
    """Another program that lets nobody else read a file. Only Windows can do that."""

    def __init__(self, path):
        create = ctypes.WinDLL("kernel32", use_last_error=True).CreateFileW
        create.restype, create.argtypes = ctypes.c_void_p, [ctypes.c_wchar_p, ctypes.c_uint32, ctypes.c_uint32, ctypes.c_void_p, ctypes.c_uint32, ctypes.c_uint32, ctypes.c_void_p]
        self.handle = create(path, 0xC0000000, 0, None, 3, 0, None)
        if self.handle == ctypes.c_void_p(-1).value:
            raise ctypes.WinError(ctypes.get_last_error())

    def close(self):
        ctypes.WinDLL("kernel32").CloseHandle(ctypes.c_void_p(self.handle))


class Background:
    """Runs a step again and again until the end of the block."""

    def __init__(self, step):
        self.step, self.over = step, threading.Event()
        self.thread = threading.Thread(target=self.loop, daemon=True)

    def loop(self):
        while not self.over.is_set():
            self.step()

    def __enter__(self):
        self.thread.start()
        return self

    def __exit__(self, *_):
        self.over.set()
        self.thread.join(20)


def append_to(path):
    def step():
        with open(path, "ab") as file:
            file.write(b"one more line\n")
        time.sleep(0.001)
    return step


def count(top, pattern):
    try:
        return sum(1 for _ in pathlib.Path(top).rglob(pattern))
    except OSError:
        return 0


def wait_until(ready, process, what):
    while not ready():
        if process.poll() is not None:
            sys.exit(f"the run ended before {what}: {process.communicate()[0][-3000:]}")
        time.sleep(0.01)


def finished(data):
    """The best answer that a copy can have here. No program of macOS can read past its memory."""
    if MAC:
        return data.get("state") == "incomplete" and data.get("warnings") == ["check_not_possible"] and not data["notCopied"] and not data["stillOpen"]
    return data.get("state") == "complete" and data.get("check") == "passed"


def small_setup(path):
    with zipfile.ZipFile(path, "w") as archive:
        archive.writestr("manifest.jsonc", '{"version": 1, "name": "example", "apps": []}')
        archive.writestr("metadata.json", '{"schemaVersion": "1.0"}')


def full_disk(engine, work):
    tiny = Disk(work, "TINY", "R").make(48, "fat32")
    data, code, _ = engine.answer("files", "copy", "--disk", tiny.path, "--only", "documents,pictures")
    check("a full disk is refused before the first file", code == "NOT_ENOUGH_SPACE" and not os.path.exists(os.path.join(tiny.path, "Endstate")), (code, data))
    tiny.eject()

    small = Disk(work, "SMALL", "R").make(120)
    process = engine.start("files", "copy", "--disk", small.path, "--only", "documents,pictures")
    wait_until(lambda: count(small.path, "*.dat") > 20, process, "the disk was full")
    filler = os.path.join(small.path, "filler")
    with open(filler, "wb", buffering=0) as file:
        try:
            while True:
                file.write(bytes(1 << 20))
        except OSError:
            pass
    envelope = engine.end(process, "a disk that becomes full")
    data = envelope["data"]
    check("a disk that becomes full stops the run", (envelope.get("error") or {}).get("code") == "NOT_ENOUGH_SPACE" and data["state"] == "stopped", envelope)
    os.remove(filler)
    again = engine.files("copy", "--disk", small.path, "--only", "documents,pictures")
    check("the next run goes on in the same folder and finishes", again["continued"] and again["path"] == data["path"] and finished(again), again)
    small.eject()


def pulled_disk(engine, work):
    disk = Disk(work, "PULLED", "R").make(300)
    process = engine.start("files", "copy", "--disk", disk.path, "--only", "documents,pictures")
    wait_until(lambda: count(disk.path, "*.dat") > 20, process, "the disk was pulled")
    disk.pull()
    envelope = engine.end(process, "a pulled disk")
    error, data = envelope.get("error") or {}, envelope.get("data") or {}
    check("a pulled disk stops the run with an error", error.get("code") == "DISK_UNAVAILABLE" and data.get("state") == "stopped", envelope)
    check("the error names no file", "Many" not in json.dumps(error) and ".dat" not in json.dumps(error), error)
    disk.reconnect()
    again = engine.files("copy", "--disk", disk.path, "--only", "documents,pictures")
    check("after the pulled disk the next run finishes", finished(again), again)
    disk.eject()


def too_large(engine, work, videos):
    """The file has no content, so only its size is large."""
    huge = os.path.join(videos, "huge.mkv")
    write(os.path.join(videos, "short.mp4"), b"a short film")
    open(huge, "wb").close()
    if WINDOWS:
        subprocess.run(["fsutil", "sparse", "setflag", huge], check=True, capture_output=True)
    os.truncate(huge, 5 << 30)
    disk = Disk(work, "FATDISK", "R").make(8192, "fat32")
    data = engine.files("copy", "--disk", disk.path, "--only", "videos")
    check("a file of 5 GB does not go to FAT32 and is named", reasons(data["notCopied"]) == {"too_large_for_disk": 1} and data["copied"]["files"] == 1 and data["state"] == "incomplete", data)
    disk.eject()
    shutil.rmtree(videos)


def old(engine, work, out):
    home = places(engine)
    outside = outside_folder()
    documents, pictures = home["documents"], home["pictures"]
    made = make_files(documents, pictures, outside)
    added = [outside]
    if not made.get("case, small"):
        cases = case_sensitive_volume(work)
        if cases:
            for case, name in (("case, large", "Both.txt"), ("case, small", "both.txt")):
                made[case + ", on another volume"] = os.path.join(cases, name)
                write(made[case + ", on another volume"], f"{case}, {SYSTEM}".encode())
            added.append(cases)
    secret = os.path.join(work, "not chosen", "secret.txt")
    write(secret, b"this file was never chosen")
    link = os.path.join(documents, "way out")
    if WINDOWS:
        subprocess.run(["cmd", "/c", "mklink", "/J", link, os.path.dirname(secret)], check=True, capture_output=True)
    else:
        os.symlink(os.path.dirname(secret), link)

    full_disk(engine, work)
    pulled_disk(engine, work)
    too_large(engine, work, home["videos"])

    # A file that is only in the cloud. Windows lets a program set such a mark; macOS and Linux do not.
    left_out = {"link": 1}
    if WINDOWS:
        write(os.path.join(documents, "cloud.jpg"), b"only a sign of the photo")
        subprocess.run(["attrib", "+O", os.path.join(documents, "cloud.jpg")], check=True)
        left_out["cloud_only"] = 1
    options = ["--only", "documents,pictures"] + [part for folder in added for part in ("--add", folder)]
    first, second = Disk(work, "CARRY", "R").make(400), Disk(work, "SECOND", "S").make(400)
    both = {disk["path"]: disk for disk in engine.files("places")["disks"]}
    check("files places names both disks with their space", all(disk.path in both and both[disk.path]["writable"] and both[disk.path]["fileSystem"] == "exfat"
          and 0 < both[disk.path]["freeBytes"] <= both[disk.path]["totalBytes"] and both[disk.path]["id"] for disk in (first, second)), both)
    chosen = both[first.path]

    # The first run, while other programs use two files. The setup gets its record.
    setup = os.path.join(out, "Setup.endstate")
    small_setup(setup)
    changing = os.path.join(documents, "changing.log")
    write(changing, bytes(40 << 20))
    made["changing"] = changing
    expected = {"changed_while_copying": 1}
    held = None
    if WINDOWS:
        made["in use"] = os.path.join(documents, "mail.pst")
        write(made["in use"], b"mail of an invented person")
        held = HeldOpen(made["in use"])
        expected["in_use"] = 1
    with Background(append_to(changing)):
        data = engine.files("copy", "--disk", first.path, "--disk-id", chosen["id"], *options, "--setup-record", setup)
    if held:
        held.close()
    check("files that other programs use are named", data["state"] == "incomplete" and reasons(data["notCopied"]) == expected, data)
    check("what stays behind is named", reasons(data["leftOut"]) == left_out, data["leftOut"])
    check("the setup has its record", (data.get("setup") or {}).get("state") == "recorded", data.get("setup"))
    run_of_setup = data["runId"]

    # "Copy again" after the programs closed their files.
    again = engine.files("copy", "--disk", first.path, "--disk-id", chosen["id"], *options)
    check("the second run brings the rest", finished(again) and again["copied"]["files"] == len(expected), again)
    check("nothing of the link came along", not any(digest(path) == digest(secret) for path in files_below(os.path.join(first.path, "Endstate"))))
    check("no readable setup is on the disk", not any(open(long(path), "rb").read(2) == b"PK" for path in files_below(os.path.join(first.path, "Endstate"))))
    other = engine.files("copy", "--disk", second.path, "--disk-id", both[second.path]["id"], *options)
    check("a second disk gets a copy of its own", finished(other) and other["copied"]["files"] == again["kept"]["files"] + again["copied"]["files"], other)
    second.eject()

    # A second disk that is the same as the first one.
    first.eject()
    first.hand_on(os.path.join(out, "disk.img"))
    twin = Disk(work, "TWIN", "S").take(os.path.join(out, "disk.img")).connect()
    first.connect()
    both = {disk["path"]: disk for disk in engine.files("places")["disks"]}
    one, two = both[first.path], both[twin.path]
    show("the numbers of two equal disks:", "the same" if one["id"] == two["id"] else f"differ: {one['id']!r} and {two['id']!r}")
    check("two equal disks both show the copy with the run of the setup", all(disk["earlierCopy"] and run_of_setup in disk["copies"][0]["runIds"] for disk in (one, two)), (one, two))
    write(os.path.join(documents, "later.txt"), b"written after the disks were made the same")
    before = {path: digest(path) for path in files_below(os.path.join(first.path, "Endstate"))}
    data = engine.files("copy", "--disk", twin.path, *options)
    check("a run on the twin goes only to the twin", finished(data) and data["copied"]["files"] == 1 and before == {path: digest(path) for path in files_below(os.path.join(first.path, "Endstate"))}, data)
    os.remove(os.path.join(documents, "later.txt"))
    twin.eject()
    first.eject()

    for case, path in made.items():
        made[case] = {"sha256": digest(path), "date": int(os.stat(long(path)).st_mtime), "name": os.path.basename(path)}
    everything = {digest(path) for top in (documents, pictures, *added) for path in files_below(top) if os.path.basename(path) != "cloud.jpg" and not path.endswith("secret.txt")
                  and ".fseventsd" not in path}
    with open(os.path.join(out, "expected.json"), "w", encoding="utf-8") as file:
        json.dump({"system": SYSTEM, "run": run_of_setup, "computer": again["folder"], "cases": made, "files": sorted(everything), "check": again["check"]}, file)
    if SYSTEM == "linux":  # for the Mac, which reads NTFS and does not write it
        ntfs = Disk(work, "NTFSDISK", "T").make(40, "ntfs")
        write(os.path.join(ntfs.path, "there.txt"), b"a file of Windows")
        ntfs.eject()
        ntfs.hand_on(os.path.join(out, "ntfs.img"))


# The new computer


def scanner(top):
    """A virus scanner that opens each new file, and lets nobody move it for a moment."""
    seen = set()
    kernel = ctypes.WinDLL("kernel32", use_last_error=True)
    kernel.CreateFileW.restype = ctypes.c_void_p
    kernel.CreateFileW.argtypes = [ctypes.c_wchar_p, ctypes.c_uint32, ctypes.c_uint32, ctypes.c_void_p, ctypes.c_uint32, ctypes.c_uint32, ctypes.c_void_p]

    def step():
        for path in files_below(os.path.join(top, ".endstate-incoming")):
            if path not in seen and len(seen) < 60:
                handle = kernel.CreateFileW(path, 0x80000000, 3, None, 3, 0, None)  # without the right to delete or to move
                if handle != ctypes.c_void_p(-1).value:
                    seen.add(path)
                    time.sleep(0.05)
                    kernel.CloseHandle(ctypes.c_void_p(handle))
        time.sleep(0.001)
    return step, seen


def no_cut_files(tops, wanted, own, when):
    """Nothing under a real name that is neither a file of the copy nor one of this computer."""
    strange = [path for top in tops for path in files_below(top) if ".endstate-incoming" not in path and digest(path) not in wanted and path not in own]
    check(f"no file is cut off after {when}", not strange, strange[:5])


def ntfs_on_a_mac(engine, work, source):
    try:
        disk = Disk(work, "NTFSDISK", "T").take(source).connect()
    except RuntimeError as error:
        show("NOT shown: this macOS does not open the NTFS disk:", str(error)[:300])
        return
    found = next((one for one in engine.files("places")["disks"] if one["path"] == disk.path), None)
    check("an NTFS disk on a Mac is named as not writable", found and found["fileSystem"] == "ntfs" and not found["writable"], found)
    _, code, _ = engine.answer("files", "copy", "--disk", disk.path, "--only", "documents")
    check("no copy goes to an NTFS disk on a Mac", code == "DISK_UNAVAILABLE", code)
    disk.eject()


def new(engine, work, source):
    with open(os.path.join(source, "expected.json"), encoding="utf-8") as file:
        expected = json.load(file)
    cases, wanted = expected["cases"], set(expected["files"])
    show(f"from {expected['system']} to {SYSTEM}")
    if MAC and os.path.exists(os.path.join(source, "ntfs.img")):
        ntfs_on_a_mac(engine, work, os.path.join(source, "ntfs.img"))
    home = places(engine)
    documents, pictures = home["documents"], home["pictures"]
    tops = [documents, pictures]
    mine = os.path.join(documents, "letter.txt")
    write(mine, LETTER)
    if WINDOWS:
        os.makedirs(os.path.join(documents, "PowerShell"), exist_ok=True)
        profiles = set(os.listdir(os.path.join(documents, "PowerShell")))
    own = {path: digest(path) for top in tops for path in files_below(top)}

    disk = Disk(work, "CARRY", "R").take(os.path.join(source, "disk.img")).connect()
    inspect, _, _ = engine.answer("profile", "inspect", os.path.join(source, "Setup.endstate"))
    record = inspect.get("personalFiles") or {}
    check("the setup of the first run names its run", record.get("runId") == expected["run"], inspect)
    found = [(one, copy) for one in engine.files("places")["disks"] for copy in one["copies"] if record.get("runId") in copy["runIds"]]
    check("files places finds the copy of the setup without a hint", len(found) == 1 and found[0][0]["path"] == disk.path and found[0][1]["folder"] == expected["computer"], found)
    at, copy = found[0]
    from_there = ["--from", copy["path"]] + (["--disk-id", at["id"]] if at["id"] else [])
    plan = engine.files("restore", *from_there, "--dry-run")
    check("the plan writes nothing", plan["state"] == "planned" and own == {path: digest(path) for top in tops for path in files_below(top)}, plan)

    # The process ends without a chance to clean up, then the person stops it, then it runs to its end.
    arrived = lambda: count(os.path.join(documents, "Many"), "*.dat")
    process = engine.start("files", "restore", *from_there)
    wait_until(lambda: arrived() > 20, process, "it was killed")
    process.kill()
    process.communicate()
    killed = arrived()
    no_cut_files(tops, wanted, own, "a killed run")
    process = engine.start("files", "restore", *from_there)
    wait_until(lambda: arrived() > killed + 20, process, "the person stopped it")
    process.send_signal(signal.CTRL_BREAK_EVENT if WINDOWS else signal.SIGINT)
    envelope = engine.end(process, "a stop")
    check("a stop of the person ends the run with an answer", (envelope.get("error") or {}).get("code") == "CANCELLED" and envelope["data"]["state"] == "stopped", envelope)
    show("files of 'Many' after the kill and after the stop:", f"{killed}, {arrived()} of {MANY}")
    no_cut_files(tops, wanted, own, "a stop")
    if WINDOWS:
        step, seen = scanner(os.path.dirname(documents))
        with Background(step):
            data = engine.files("restore", *from_there)
        show("files that another program held for a moment:", len(seen))
        check("another program held some files while they got their names", len(seen) > 0)
    else:
        data = engine.files("restore", *from_there)

    # Nothing may start by itself on Windows. The names of the folders mean nothing elsewhere.
    behind = {cases[name]["sha256"] for name in ("profile", "profile under a short name") if name in cases} if WINDOWS else set()
    check("the restore ends as it should", data["state"] == ("incomplete" if behind else "complete") and reasons(data["notBrought"]) == ({"starts_by_itself": len(behind)} if behind else {}), data)
    if WINDOWS:
        check("nothing came into the folder of PowerShell", set(os.listdir(os.path.join(documents, "PowerShell"))) == profiles)
    added = os.path.join(os.path.dirname(documents), "From " + expected["computer"])
    tops.append(added)
    here = {}
    for top in tops:
        for path in files_below(top):
            here.setdefault(digest(path), []).append(path)
    check("every file is here, once", all(len(here.get(one, [])) == (0 if one in behind else 1) for one in wanted),
          {one: here.get(one, []) for one in wanted if len(here.get(one, [])) != (0 if one in behind else 1)})
    check("nothing else came", set(here) - wanted <= set(own.values()), [here[one] for one in set(here) - wanted - set(own.values())])
    check("no unfinished file is left", not any(".endstate-incoming" in path for paths in here.values() for path in paths) and not os.path.exists(os.path.join(os.path.dirname(documents), ".endstate-incoming")))
    check("the letter of the new computer stays", digest(mine) == hashlib.sha256(LETTER).hexdigest())
    for case, one in cases.items():
        paths = here.get(one["sha256"], [])
        show("arrived:", f"{case}: {one['name']!r} -> {[os.path.basename(path) for path in paths]}")
        if paths:
            check(f"the date of '{case}' is the old one", abs(os.stat(paths[0]).st_mtime - one["date"]) <= 2, os.stat(paths[0]).st_mtime)
    if SYSTEM != "linux":  # no program of Linux asks for such a mark
        check("the program has its mark", has_mark(here[cases["program"]["sha256"]][0]))
    again = engine.files("restore", *from_there)
    check("one more run brings nothing", again["brought"]["files"] == 0, again)

    # Take the files back without the disk. A file that the person changed stays.
    disk.eject()
    changed = os.path.join(documents, "Many", "0003.dat")
    write(changed, b"my own words", date=time.time())
    wrong = []
    while True:  # each of the runs above is a restore of its own, unless the next one went on with it
        data, code, _ = engine.answer("files", "undo")
        if code == "NOT_FOUND":
            break
        wrong += [data] if code else []
        if code or len(wrong) > 8:
            break
    check("the undo needs no disk", not wrong, wrong)
    left = {path: digest(path) for top in (documents, pictures) for path in files_below(top)}
    check("the folders hold what they held before, and the changed file", left == {**own, long(changed): digest(changed)}, sorted(set(left) ^ {*own, long(changed)})[:10])
    everywhere = {digest(path) for name in os.listdir(os.path.dirname(documents)) if "Endstate" in name or "From" in name or "endstate" in name.lower()
                  for path in files_below(os.path.join(os.path.dirname(documents), name))}
    missing = wanted - behind - everywhere
    check("the files that went are all in the folder for files taken back", len(missing) == 1, len(missing))


if __name__ == "__main__":
    if len(sys.argv) != 4 or sys.argv[1] not in ("old", "new"):
        sys.exit(__doc__)
    if os.environ.get("RUNNER_ENVIRONMENT") != "github-hosted":
        sys.exit("This test writes into the folders of the account. It runs only on a computer that GitHub throws away.")
    sys.stdout.reconfigure(encoding="utf-8", errors="backslashreplace")
    temporary = os.path.realpath(tempfile.mkdtemp(dir=os.environ["RUNNER_TEMP"]))
    os.makedirs(sys.argv[3], exist_ok=True)
    {"old": old, "new": new}[sys.argv[1]](Engine(sys.argv[2]), temporary, os.path.abspath(sys.argv[3]))
    if failures:
        sys.exit("Not as it should be:\n" + "\n".join(failures))
    show("all of it is as it should be")
