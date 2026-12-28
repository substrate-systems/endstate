#!/usr/bin/env python3
"""Install and open many Windows programs from their public Winget descriptions, with no work by hand.

    many.py RUNNER SHARD/OF OUT

Each program gets a space of its own. The folders for documents and pictures of the space
are links to those of the person. A program counts as "opens" when a window of its own is there on two
starts; a picture of each start says what the window shows.
"""
import json, os, re, shutil, struct, subprocess, sys, time, traceback, urllib.error, urllib.parse, urllib.request
from pathlib import Path

import yaml

HERE = Path(__file__).resolve().parent
RUNNER, SHARD, OUT = sys.argv[1], sys.argv[2], Path(sys.argv[3])
OUT.mkdir(parents=True, exist_ok=True)
os.environ["RUNLOG"] = str(OUT / "programs.log")
sys.path.insert(0, str(HERE))
import state

HOME = Path(os.environ["HOME"])
TOKEN = os.environ.pop("GH_TOKEN", "")
RAW = "https://raw.githubusercontent.com/microsoft/winget-pkgs/master/"
SILENT = {"inno": "/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP-", "nullsoft": "/S", "msi": "/qn /norestart",
          "wix": "/qn /norestart", "burn": "/quiet /norestart"}
RANK = ["inno", "nullsoft", "msi", "wix", "burn", "exe", "zip", "portable"]


def get(url, token=False):
    request = urllib.request.Request(url, headers={"User-Agent": "trial"} | ({"Authorization": f"Bearer {TOKEN}"} if token and TOKEN else {}))
    with urllib.request.urlopen(request, timeout=60) as answer:
        return answer.read()


def order(version):
    return [(1, int(p), "") if p.isdigit() else (0, 0, p) for p in re.split(r"[.\-_+ ]", version)]


def description(ident):
    folder = f"manifests/{ident[0].lower()}/" + "/".join(urllib.parse.quote(p) for p in ident.split("."))
    try:
        rows = json.loads(get(f"https://api.github.com/repos/microsoft/winget-pkgs/contents/{folder}", token=True))
    except urllib.error.HTTPError as why:
        raise LookupError("not in Winget any more" if why.code == 404 else str(why))
    names = [r["name"] for r in rows if r["type"] == "dir"]
    for version in sorted(names, key=lambda name: (name[0].isdigit(), order(name)), reverse=True):
        try:
            text = get(f"{RAW}{folder}/{urllib.parse.quote(version)}/{urllib.parse.quote(ident)}.installer.yaml")
        except urllib.error.HTTPError:
            continue  # the folder of another package
        return version, yaml.load(text, yaml.BaseLoader)
    raise LookupError("no description")


def choose(root):
    """The installer for this computer, with what the description says once for all of them."""
    found = []
    for one in root["Installers"]:
        full = {k: v for k, v in root.items() if k != "Installers"} | one
        full["InstallerSwitches"] = root.get("InstallerSwitches", {}) | one.get("InstallerSwitches", {})
        kind = full.get("InstallerType", "").lower()
        if kind in RANK and full["Architecture"] in ("x64", "x86", "neutral"):
            found.append((["x64", "neutral", "x86"].index(full["Architecture"]), RANK.index(kind), len(found), full))
    if not found:
        raise LookupError("only " + ", ".join(sorted({str(one.get("InstallerType", root.get("InstallerType"))) for one in root["Installers"]})))
    return min(found)[3]


def shortcut(path):
    """The program that a Windows shortcut starts, and its words."""
    data = path.read_bytes()
    flags, at = struct.unpack_from("<I", data, 20)[0], 76
    if flags & 1:
        at += 2 + struct.unpack_from("<H", data, at)[0]
    target = ""
    if flags & 2:
        size, _, inside, _, base = struct.unpack_from("<5I", data, at)
        if inside & 1:
            target = data[at + base:data.index(b"\0", at + base)].decode("cp1252", "replace")
        at += size
    words = []
    for bit in (4, 8, 16, 32):  # name, relative path, folder, arguments
        if flags & bit:
            count, wide = struct.unpack_from("<H", data, at)[0], 2 if flags & 128 else 1
            words.append((bit, data[at + 2:at + 2 + count * wide].decode("utf-16-le" if wide == 2 else "cp1252", "replace").split("\0")[0]))
            at += 2 + count * wide
    return target, dict(words).get(32, "")


def inside(space, target):
    """C:\\a\\b as a file of the space. Windows does not care about case."""
    at = space / "drive_c"
    for part in re.sub(r"^[cC]:\\", "", target).split("\\"):
        at = next((p for p in at.iterdir() if p.name.lower() == part.lower()), None) if at.is_dir() else None
        if at is None:
            return None
    return at


def split(words):
    """The words of a Windows command line, without their quotes."""
    return [w.replace('"', "") for w in re.findall(r'(?:"[^"]*"|[^\s"])+', words)]


def likeness(path, names):
    """How well a file name fits the names of the program. The size decides between equals."""
    stem = re.sub(r"[^a-z0-9]", "", path.stem.lower())
    words = {w for name in names for w in re.findall(r"[a-z0-9]+", name.lower()) if len(w) > 2}
    return sum(len(w) for w in words if w in stem), path.stat().st_size


def tray():
    """Wine shows the icons of a system tray in a small window of its own when the desktop has no tray."""
    return any(re.search(r"system tray", w[3], re.I) for w in windows())


def windows():
    done = subprocess.run(["wmctrl", "-lpG"], capture_output=True).stdout.decode("utf-8", "replace")
    rows = [line.split(None, 8) for line in done.splitlines()]
    return [(r[0], int(r[5]), int(r[6]), r[8] if len(r) > 8 else "") for r in rows if len(r) > 7]


def shot(name):
    subprocess.run(["import", "-window", "root", "-resize", "50%", str(OUT / f"{name}.jpg")], capture_output=True, timeout=30)


class Space(state.Program):
    def __init__(self, name):
        self.runner = json.loads((HERE / "runners.json").read_text())[RUNNER]
        self.space, self.folder = state.ROOT / "spaces" / name, state.ROOT / "runners" / f"{self.runner['name']}-{self.runner['version']}"

    def stop(self):
        server = "files/bin/wineserver" if self.runner["name"] == "proton" else "bin/wineserver"
        for word in ("-k", "-w"):
            try:
                subprocess.run([self.folder / server, word], env=self.env(), capture_output=True, timeout=60)
            except subprocess.TimeoutExpired:
                pass
        time.sleep(1)

    def listed(self):
        return {key: v for hive in ("system.reg", "user.reg") for key, v in state.registry(self.space, hive).items()
                if "\\currentversion\\uninstall\\" in key and v.get("DisplayName")}

    def shortcuts(self):
        return {p for top in ("ProgramData", "users") for p in (self.space / "drive_c" / top).rglob("*.lnk")}


def template():
    base = Space("empty")
    if not base.folder.exists():
        archive = state.fetch(base.runner["url"], base.runner["sha256"])
        base.folder.mkdir(parents=True)
        subprocess.run(["tar", "-xf", archive, "-C", base.folder, "--strip-components=1"], check=True)
        archive.unlink()
    base.space.mkdir(parents=True)
    base.run("wineboot", "-u")
    base.settle()
    return base


def link_folders(space):
    """The person's folders in place of the empty ones of the space."""
    users = space.space / "drive_c/users"
    user = users / "steamuser" if (users / "steamuser").exists() else next(p for p in users.iterdir() if p.name != "Public")
    for name in ("Documents", "Pictures", "Music"):
        place = user / name
        if place.is_symlink():
            place.unlink()
        elif place.exists():
            shutil.rmtree(place)
        place.symlink_to(HOME / name)
    return user


def attempt(ident, base):
    row = {"id": ident, "result": "no description"}
    version, root = description(ident)
    row["version"], want = version, choose(root)
    kind, nested = want["InstallerType"].lower(), want.get("NestedInstallerType", "").lower()
    row |= {"kind": kind + (f"/{nested}" if nested else ""), "arch": want["Architecture"],
            "needs": want.get("Dependencies", {}).get("PackageDependencies", [])}
    row["result"] = "download failed"
    file = state.CACHE / "program" / urllib.parse.unquote(want["InstallerUrl"].split("?")[0].rsplit("/", 1)[-1])
    shutil.rmtree(file.parent, ignore_errors=True)
    file.parent.mkdir(parents=True)
    subprocess.run(["curl", "-sSfL", "--retry", "2", "-m", "600", "-o", file, want["InstallerUrl"]], check=True)
    row["megabytes"] = file.stat().st_size >> 20
    if state.sha256(file) != want["InstallerSha256"].lower():
        return row | {"result": "the maker changed the file"}

    space = Space(re.sub(r"\W+", "-", ident).lower())
    subprocess.run(["cp", "-a", base.space, space.space], check=True)
    again = space.space / "pfx"
    if again.is_symlink():  # umu points this at the space itself
        again.unlink()
        again.symlink_to(space.space)
    user = link_folders(space)
    listed, links = set(space.listed()), space.shortcuts()
    before = {p for p in (space.space / "drive_c").rglob("*.exe")}
    row["result"], own = "not installed", None
    if kind == "zip":
        kind, place = nested, space.space / "drive_c/Program Files" / ident
        subprocess.run(["7z", "x", "-y", f"-o{place}", file], check=True, capture_output=True)
        file = max((place / f["RelativeFilePath"].replace("\\", "/") for f in want["NestedInstallerFiles"]),
                   key=lambda p: likeness(p, [ident.rsplit(".", 1)[-1]]))
        own = file if kind == "portable" else None
    elif kind == "portable":
        own = space.space / "drive_c/Program Files" / ident / file.name
        own.parent.mkdir(parents=True)
        shutil.copy2(file, own)
    if not own:
        switches = want["InstallerSwitches"]
        words = f"{switches.get('Silent') or switches.get('SilentWithProgress') or SILENT.get(kind, '')} {switches.get('Custom', '')}".split()
        if file.suffix.lower() not in (".exe", ".msi"):
            file = file.rename(file.with_name(file.name + (".msi" if kind in ("msi", "wix") else ".exe")))
        command = ["msiexec", "/i", "Z:" + str(file).replace("/", "\\"), *words] if kind in ("msi", "wix") else [str(file), *words]
        began = time.time()
        try:
            row["exit"] = space.run(*command, timeout=420)
        except subprocess.TimeoutExpired:
            row["exit"] = "stopped after 7 minutes, windows: " + "; ".join(w[3] for w in windows())
        shot(f"{ident}-0-installed")
        space.stop()
        row["seconds"] = round(time.time() - began)
        new = {k: v for k, v in space.listed().items() if k not in listed}
        row["listed"] = sorted({f"{v['DisplayName']} {v.get('DisplayVersion', '')}".strip() for v in new.values()})
        starts = []
        for link in sorted(space.shortcuts() - links, key=lambda p: (len(p.parts), p.name)):
            target, words = shortcut(link)
            if re.search(r"unins|help|readme|website|manual|licen|update|\bweb\b|documentation", link.stem + target, re.I) or not target.lower().endswith(".exe"):
                continue
            if there := inside(space.space, target):
                starts.append((there, words, "menu link"))
        for value in new.values():
            icon = value.get("DisplayIcon", "").split("\0")[0].replace("\\0", "").strip('"').rsplit(",", 1)[0].strip('"')
            if icon.lower().endswith(".exe") and not re.search(r"unins|setup|installer", icon, re.I) and (there := inside(space.space, icon)):
                starts.append((there, "", "uninstall entry"))
        if not starts and new:  # a link of Windows Installer names no file
            names = [ident.rsplit(".", 1)[-1], *(v["DisplayName"] for v in new.values())]
            made = [p for p in (space.space / "drive_c").rglob("*.exe") if p not in before and "windows" not in p.parts
                    and not re.search(r"unins|setup|install|update|crash|helper|service", p.stem, re.I) and likeness(p, names)[0]]
            starts = [(max(made, key=lambda p: likeness(p, names)), "", "name of the file")] if made else []
        if not starts:
            return row | {"result": "nothing to start" if new else "not installed"}
        own, words, row["found by"] = starts[0]
    else:
        words = ""
    row["start"] = str(own.relative_to(space.space / "drive_c"))

    row["result"], seen = "no window", []
    for turn in (1, 2):
        log = open(OUT / "programs.log", "a")
        log.write(f"\n$ {ident} start {turn}\n")
        log.flush()
        first = "umu-run" if space.runner["name"] == "proton" else "wine"
        process = subprocess.Popen([first, str(own), *split(words)], env=space.env(), cwd=own.parent, stdout=log, stderr=log, start_new_session=True)
        began, there = time.time(), []
        while time.time() - began < 100 and not there:
            time.sleep(1)
            there = [w for w in windows() if w[1] > 150 and w[2] > 80]
        waited = round(time.time() - began)
        time.sleep(15)  # what looks open can still fall over
        there = [w for w in windows() if w[1] > 150 and w[2] > 80]
        shot(f"{ident}-{turn}")
        seen.append({"after": waited, "windows": [f"{w[1]}x{w[2]} {w[3]}" for w in there], "tray": tray(), "alive": len(set(space.running()))})
        space.stop()
        if process.poll() is None:
            process.kill()
    row["starts"] = seen
    if all(s["windows"] for s in seen):
        row["result"] = "a window on both starts"
    elif any(s["windows"] for s in seen):
        row["result"] = "a window on one start"
    elif all(s["tray"] for s in seen):
        row["result"] = "an icon in the tray on both starts"
    row["links kept"] = all((user / n).is_symlink() for n in ("Documents", "Pictures", "Music"))
    row["new services"] = sorted({k.rsplit("\\", 1)[-1] for k, v in state.registry(space.space, "system.reg").items()
                                  if re.search(r"\\services\\[^\\]+$", k) and v.get("ImagePath", "").lower().endswith(".sys")})[:5]
    row["space megabytes"] = int(subprocess.run(["du", "-sm", space.space], capture_output=True, text=True).stdout.split()[0])
    shutil.rmtree(space.space, ignore_errors=True)
    return row


def main():
    number, of = map(int, SHARD.split("-"))
    base, rows = template(), []
    for ident in json.loads((HERE / "many.json").read_text())[os.environ.get("LIST", "programs")][number - 1::of]:
        print(f"\n=== {ident}", flush=True)
        try:
            row = attempt(ident, base)
        except LookupError as why:
            row = {"id": ident, "result": f"refused: {why}"}
        except Exception as why:
            traceback.print_exc()
            Space(re.sub(r"\W+", "-", ident).lower()).stop()
            row = {"id": ident, "result": f"the trial itself failed: {type(why).__name__}: {str(why)[:200]}"}
        rows.append(row)
        print(json.dumps(row, indent=1), flush=True)
        (OUT / "many.json").write_text(json.dumps(rows, indent=1))
        (OUT / "results.txt").write_text("".join(f"{r['id']}: {r['result']}\n" for r in rows))


if __name__ == "__main__":
    main()
