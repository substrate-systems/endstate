#!/usr/bin/env python3
"""Can a Windows program on Linux be state: read, plan, apply, undo?

    state.py read|plan|apply|found DESCRIPTION.json
    state.py undo DESCRIPTION.json [--move-to FOLDER]

One description is one program in one space (a Wine prefix) of its own. `read`
starts nothing: it looks at the files of the space. `plan` ends with 0 when
nothing has to change and with 2 when something has to. `found` lists the files
that a person saved inside the space. `undo` removes nothing while the program
runs or while such files are there; --move-to takes them out first.
"""
import hashlib, json, os, re, shutil, subprocess, sys, time, zipfile
from pathlib import Path

ROOT = Path(os.environ.get("SPACES", Path.home() / ".local/share/windows-programs"))
CACHE = Path(os.environ.get("DOWNLOADS", ROOT / "downloads"))


def sha256(path):
    digest = hashlib.sha256()
    with open(path, "rb") as f:
        for block in iter(lambda: f.read(1 << 20), b""):
            digest.update(block)
    return digest.hexdigest()


def fetch(url, want):
    CACHE.mkdir(parents=True, exist_ok=True)
    target = CACHE / f"{want[:12]}-{url.rsplit('/', 1)[-1]}"
    if not target.exists():
        subprocess.run(["curl", "-sSfL", "--retry", "3", "-o", f"{target}.part", url], check=True)
        got = sha256(f"{target}.part")
        if got != want:
            sys.exit(f"checksum of {url}: {got}, wanted {want}")
        os.rename(f"{target}.part", target)
    return target


def installer(want):
    """The pinned download, or the one file of it that installs the program."""
    file = fetch(want["url"], want["sha256"])
    if "inside" not in want:
        return file
    target = file.with_name(f"{want['sha256'][:12]}-{want['inside']}")
    if not target.exists():
        with zipfile.ZipFile(file) as archive:
            target.write_bytes(archive.read(want["inside"]))
    return target


# --- the registry files of a space, read as text ------------------------------

def registry(space, hive):
    """{'Software\\\\Wine': {'Version': 'win10'}} of user.reg or system.reg."""
    keys, key, pending = {}, None, ""
    path = space / hive
    if not path.exists():
        return keys
    for line in path.read_text("utf-8", "replace").splitlines():
        line = pending + line.strip() if pending else line
        pending = ""
        if line.endswith("\\") and '"=' in line:
            pending = line[:-1]
        elif m := re.match(r"\[(.*)\]( \d+)?$", line):
            key = keys.setdefault(m[1].replace("\\\\", "\\").lower(), {})
        elif key is not None and (m := re.match(r'(@|"(?:[^"\\]|\\.)*")=(.*)$', line)):
            name = "" if m[1] == "@" else m[1][1:-1].replace('\\"', '"').replace("\\\\", "\\")
            value = re.sub(r"^str\(\d\):", "", m[2])
            if value.startswith('"'):
                value = value[1:-1].replace('\\"', '"').replace("\\\\", "\\")
            key[name] = value
    return keys


def split(key):
    root, rest = key.split("\\", 1)
    return {"HKCU": "user.reg", "HKLM": "system.reg"}[root], rest.lower()


# --- one description ----------------------------------------------------------

class Program:
    def __init__(self, description):
        self.want = json.loads(Path(description).read_text())
        self.space = ROOT / "spaces" / self.want["space"]
        self.receipt = self.space / "receipt.json"
        self.runner = self.want["runner"]
        self.folder = ROOT / "runners" / f"{self.runner['name']}-{self.runner['version']}"

    def env(self):
        env = dict(os.environ, WINEPREFIX=str(self.space), WINEDEBUG="-all")
        if self.runner["name"] == "proton":
            env.setdefault("WINEDLLOVERRIDES", "winemenubuilder.exe=d")
            env |= {"PROTONPATH": str(self.folder), "GAMEID": "umu-default", "UMU_RUNTIME_UPDATE": "0", "PROTONFIXES_DISABLE": "1"}
        else:
            # This build carries no Mono and no Gecko. Without the last two it stops and asks.
            env.setdefault("WINEDLLOVERRIDES", "winemenubuilder.exe=d;mscoree=d;mshtml=d")
            env["PATH"] = f"{self.folder}/bin:{env['PATH']}"
        return env

    def run(self, *args, timeout=600, **more):
        start = ["umu-run"] if self.runner["name"] == "proton" else ["wine"]
        with open(os.environ.get("RUNLOG", os.devnull), "a") as log:
            log.write(f"\n$ {start[0]} {' '.join(map(str, args))}\n")
            log.flush()
            return subprocess.run([*start, *map(str, args)], env=self.env() | more, timeout=timeout,
                                  stdout=log, stderr=log).returncode

    def settle(self):
        """The registry files are whole only after the server of the space has ended."""
        server = "files/bin/wineserver" if self.runner["name"] == "proton" else "bin/wineserver"
        subprocess.run([self.folder / server, "-w"], env=self.env(), timeout=120)

    def files(self):
        root = self.space / "drive_c" / self.want["folder"]
        return {str(p.relative_to(root)): sha256(p) for p in sorted(root.rglob("*")) if p.is_file()}

    def everything(self):
        """Every file on the drive of the space. Links that lead out of it are not followed."""
        top = self.space / "drive_c"
        return [os.path.relpath(os.path.join(base, name), top) for base, _, names in os.walk(top) for name in names]

    def found(self):
        """What came after the installation: the files of the person, and what programs keep for themselves."""
        first = set(json.loads(self.receipt.read_text())["everything"]) if self.receipt.exists() else set()
        own, kept = [], []
        for file in sorted(set(self.everything()) - first):
            top, inside = file.split("/", 1)[0], file.split("/")
            if top == "windows" or file.startswith(self.want["folder"] + "/") or "Temp" in inside:
                continue
            (kept if top == "ProgramData" or "AppData" in inside else own).append(file)
        return own, kept

    def running(self):
        """The programs of this space, read from /proc. Proton adds /pfx/ to the name of the space."""
        names, own = [], f"WINEPREFIX={self.space}".encode()
        for one in Path("/proc").glob("[0-9]*"):
            try:
                if any(v == own or v.startswith(own + b"/") for v in (one / "environ").read_bytes().split(b"\0")):
                    names.append((one / "comm").read_text().strip())
            except OSError:
                pass
        return names

    def menu(self):
        """The one file outside the space: the entry in the menu."""
        first = "umu-run" if self.runner["name"] == "proton" else self.folder / "bin/wine"
        keep = {k: v for k, v in self.env().items() if os.environ.get(k) != v and k != "PATH"}
        exe = self.space / "drive_c" / self.want["folder"] / self.want["start"]
        line = "env " + " ".join(f'"{k}={v}"' for k, v in sorted(keep.items())) + f' {first} "{exe}"'
        return Path.home() / f".local/share/applications/windows-program-{self.want['space']}.desktop", \
            f"[Desktop Entry]\nType=Application\nName={self.want['program']}\nExec={line}\n"

    # What is there? Nothing is started.
    def read(self):
        if not (self.space / "system.reg").exists():
            return {"space": "missing"}
        have = {"space": "present", "runner": "unknown"}
        dll = self.space / "drive_c/windows/system32/kernel32.dll"
        for folder in sorted((ROOT / "runners").iterdir()):
            for lib in ("lib/wine", "files/lib/wine", "files/lib64/wine"):
                own = folder / lib / "x86_64-windows/kernel32.dll"
                if dll.exists() and own.exists() and sha256(own) == sha256(dll):
                    have["runner"] = folder.name
        for hive in ("system.reg", "user.reg"):
            for key, values in registry(self.space, hive).items():
                if "\\currentversion\\uninstall\\" in key and re.search(self.want["listed"], values.get("DisplayName", "")):
                    have["version"] = values.get("DisplayVersion", "")
        for key, values in self.want.get("registry", {}).items():
            hive, path = split(key)
            there = registry(self.space, hive).get(path, {})
            for name in values:
                have[f"{key}\\{name}"] = there.get(name)
        receipt = json.loads(self.receipt.read_text()) if self.receipt.exists() else None
        if receipt is None:
            have["files"] = "never finished"
        else:
            now = self.files()
            have["files"] = [f"missing: {f}" for f in receipt["files"] if f not in now]
            have["files"] += [f"changed: {f}" for f, h in receipt["files"].items() if now.get(f, h) != h]
        path, text = self.menu()
        have["menu"] = path.exists() and path.read_text() == text
        return have

    def plan(self):
        have, steps = self.read(), []
        if have["space"] == "missing":
            return [("create", f"space {self.want['space']} with {self.folder.name}"),
                    ("install", f"{self.want['program']} {self.want['version']}"), ("menu", self.want["program"])]
        if have["runner"] != self.folder.name:
            steps.append(("runner", f"{have['runner']} -> {self.folder.name}"))
        if have.get("version") != self.want["version"]:
            steps.append(("install", f"{have.get('version')} -> {self.want['version']}"))
        elif have["files"]:
            steps.append(("install", f"again: {have['files']}"))
        for key, values in self.want.get("registry", {}).items():
            for name, value in values.items():
                if have[f"{key}\\{name}"] != value:
                    steps.append(("registry", f"{key}\\{name}: {have[f'{key}\\{name}']!r} -> {value!r}"))
        if not have["menu"]:
            steps.append(("menu", self.want["program"]))
        return steps

    def apply(self):
        if not self.folder.exists():
            archive = fetch(self.runner["url"], self.runner["sha256"])
            self.folder.mkdir(parents=True)
            subprocess.run(["tar", "-xf", archive, "-C", self.folder, "--strip-components=1"], check=True)
        file = installer(self.want["installer"])
        kinds = [kind for kind, _ in self.plan()]
        if "create" in kinds or "runner" in kinds:
            self.space.mkdir(parents=True, exist_ok=True)
            code = self.run("wineboot", "-u")
            self.settle()
            if code:
                sys.exit(f"the space was not made: exit code {code}")
        if "install" in kinds:
            self.receipt.unlink(missing_ok=True)
            code = self.run(*self.install_command(file))
            self.settle()
            have, files = self.read(), self.files()
            if code or have.get("version") != self.want["version"] or self.want["start"] not in files:
                sys.exit(f"not installed: exit code {code}, listed version {have.get('version')}, files in the folder {len(files)}")
            self.receipt.write_text(json.dumps({"files": files, "everything": self.everything()}, indent=1))
        if any(kind == "registry" for kind, _ in self.plan()):
            text = "REGEDIT4\n"
            for key, values in self.want["registry"].items():
                text += f"\n[{key.replace('HKCU', 'HKEY_CURRENT_USER').replace('HKLM', 'HKEY_LOCAL_MACHINE')}]\n"
                text += "".join(f'"{n}"={v}\n' if v.startswith("dword:") else f'"{n}"="{v}"\n' for n, v in values.items())
            path = self.space / "drive_c/wanted.reg"
            path.write_text(text)
            self.run("regedit", "/S", "C:\\wanted.reg")
            self.settle()
            path.unlink()
        path, text = self.menu()
        if not path.exists() or path.read_text() != text:
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(text)
        return self.plan()

    def install_command(self, file):
        args = self.want["installer"]["args"]
        return ["msiexec", "/i", "Z:" + str(file).replace("/", "\\"), *args] if str(file).lower().endswith(".msi") else [str(file), *args]

    def undo(self, target=None):
        for _ in range(20):  # the server of the space ends a few seconds after the last program
            if not (names := self.running()):
                break
            time.sleep(0.5)
        else:
            sys.exit(f"nothing removed, these are running: {sorted(set(names))}")
        own, _ = self.found()
        if own and not target:
            sys.exit("nothing removed, these files of yours are inside:\n  " + "\n  ".join(own))
        for file in own:
            place = Path(target) / file
            if place.exists():
                sys.exit(f"nothing removed, {place} is there already")
            place.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(self.space / "drive_c" / file, place)
        self.menu()[0].unlink(missing_ok=True)
        shutil.rmtree(self.space)


def main():
    command, program = sys.argv[1], Program(sys.argv[2])
    if command == "read":
        print(json.dumps(program.read(), indent=1))
    elif command == "undo":
        program.undo(sys.argv[4] if sys.argv[3:4] == ["--move-to"] else None)
    elif command == "found":
        own, kept = program.found()
        print("yours:", *own, "kept by programs:", *kept, sep="\n  ")
    else:
        steps = program.plan() if command == "plan" else program.apply()
        for kind, text in steps:
            print(f"  {kind}: {text}")
        print("nothing to change" if not steps else f"{len(steps)} to change")
        sys.exit(2 if steps else 0)


if __name__ == "__main__":
    main()
