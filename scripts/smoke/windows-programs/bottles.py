#!/usr/bin/env python3
"""Bottles from Flathub as the runner, through its command line and from outside.

    bottles.py bottles notepad-plus-plus OUT

Two weak places are known: `run` does not report a failed installer, and there is no command that
removes one bottle. What can be read and done from outside with little?
"""
import os
import re
import shutil
import subprocess
import sys
import time
import traceback

import raw_viewer
import trial as t

APP = "com.usebottles.bottles"
HOME, FILES, OUT = t.HOME, t.FILES, t.OUT
DATA = HOME / ".var/app" / APP / "data/bottles"
WINE = "wine-11.0-amd64-wow64"
START = DATA / "runners" / WINE / "bin/wine"


def inside(*args, command="bottles-cli", timeout=900, more=()):
    """Run a command inside the Flatpak of Bottles."""
    line = ["dbus-run-session", "--", "flatpak", "run", "--user", f"--filesystem={FILES}", *more, f"--command={command}", APP, *map(str, args)]
    began = time.time()
    try:
        done = subprocess.run(line, stdin=subprocess.DEVNULL, capture_output=True, text=True, errors="replace", timeout=timeout)
        code, text, errors = done.returncode, done.stdout, done.stderr
    except subprocess.TimeoutExpired:
        code, text, errors = None, "", "stopped waiting"
    print(f"$ {command} {' '.join(map(str, args))}   [{time.time() - began:.1f} s, exit {code}]", flush=True)
    print("\n".join((text + errors).splitlines()[-12:]))
    return code, text


def opened(*args, share=FILES):
    """Start a program with a window inside the Flatpak of Bottles. Only the folder `share` is opened for it."""
    line = ["dbus-run-session", "--", "flatpak", "run", "--user", f"--filesystem={share}", f"--command={args[0]}", APP, *map(str, args[1:])]
    with open(OUT / "programs.log", "a") as log:
        log.write(f"\n$ {' '.join(map(str, args))}\n")
        log.flush()
        return subprocess.Popen(line, stdout=log, stderr=log, start_new_session=True)


def bottle(name="trial"):
    return DATA / "bottles" / name


def setting(name, key):
    """One line of the description that Bottles keeps of a bottle."""
    file = bottle(name) / "bottle.yml"
    found = re.search(rf"^{key}: *(.*)$", file.read_text(), re.M) if file.exists() else None
    return found[1].strip("'\"") if found else None


def there(name="trial", listed=r"^Notepad\+\+", file="Program Files/Notepad++/notepad++.exe"):
    """Read from outside, without Bottles: the uninstall key and the program file."""
    versions = [v.get("DisplayVersion") for key, v in t.state.registry(bottle(name), "system.reg").items()
                if "\\currentversion\\uninstall\\" in key and re.search(listed, v.get("DisplayName", ""))]
    return f"listed version {versions[0] if versions else None}, program file there={(bottle(name) / 'drive_c' / file).exists()}"


def fetched():
    """What did Bottles take from the network by itself?"""
    return {kind: sorted(p.name for p in (DATA / kind).iterdir()) for kind in ("runners", "dxvk", "vkd3d", "nvapi", "latencyflex", "d7vk") if (DATA / kind).exists()}


def window(name):
    """Start the window of Bottles itself and look at it."""
    line = ["dbus-run-session", "--", "flatpak", "run", "--user", "--env=GSK_RENDERER=cairo", "--env=GDK_BACKEND=x11", "--socket=x11", APP]
    with open(OUT / "programs.log", "a") as log:
        process = subprocess.Popen(line, stdout=log, stderr=log, start_new_session=True)
    ident, title, seconds = t.wait_window("bottles", 90)
    time.sleep(25)
    t.shot(name)
    print("windows:", t.windows())
    t.close(ident, process, name)
    subprocess.run(["flatpak", "kill", APP], capture_output=True)
    return title


def prepare():
    subprocess.run(["flatpak", "remote-add", "--user", "--if-not-exists", "flathub", "https://dl.flathub.org/repo/flathub.flatpakrepo"], check=True)
    began = time.time()
    subprocess.run(["flatpak", "install", "--user", "--noninteractive", "flathub", APP], stdout=subprocess.DEVNULL, check=True)
    print(f"Bottles in {time.time() - began:.0f} s")
    print(t.sh(["flatpak", "info", "--user", APP]))
    print(t.sh(["flatpak", "info", "--user", "--show-permissions", APP]))
    good = t.PROGRAMS["notepad-plus-plus"]["installer"]
    shutil.copy(t.state.fetch(good["url"], good["sha256"]), FILES / "npp.exe")
    data = (FILES / "npp.exe").read_bytes()
    (FILES / "broken.exe").write_bytes(data[: len(data) // 2])
    runner = t.RUNNERS["wine"]
    folder = DATA / "runners" / WINE
    folder.mkdir(parents=True)
    subprocess.run(["tar", "-xf", t.state.fetch(runner["url"], runner["sha256"]), "-C", folder, "--strip-components=1"], check=True)


def spaces():
    t.step("a space with a pinned runner")
    began = time.time()
    code, _ = inside("new", "--bottle-name", "trial", "--environment", "custom", "--runner", WINE)
    t.note("3 a space with the wanted runner", "passed" if code == 0 and setting("trial", "Runner") == WINE else "failed", f"exit {code}, {time.time() - began:.0f} s, runner in its description: {setting('trial', 'Runner')}, DXVK {setting('trial', 'DXVK')}, VKD3D {setting('trial', 'VKD3D')}")
    t.note("7 taken from the network without a version", "look", str(fetched()))
    code, _ = inside("new", "--bottle-name", "wrong", "--environment", "custom", "--runner", "wine-0.0-not-there", timeout=400)
    t.note("3 a runner that is not there", "passed" if code else "failed", f"exit {code}, runner in its description: {setting('wrong', 'Runner')}, a space was made={(bottle('wrong') / 'system.reg').exists()}")
    code, _ = inside("new", "--bottle-name", "trial", "--environment", "custom", "--runner", WINE)
    t.note("3 the same command again", "look", f"exit {code}, bottles now: {sorted(p.name for p in (DATA / 'bottles').iterdir() if p.is_dir())}")


def installers():
    t.step("installers through the command line of Bottles")
    code, _ = inside("run", "-b", "trial", "-e", FILES / "broken.exe", "--", "/S", timeout=240)
    inside("stop", "-b", "trial")
    t.note("1 broken installer, bottles-cli run", "passed" if code else "failed", f"exit {code}; read from outside: {there()}")

    began = time.time()
    code, _ = inside("run", "-b", "trial", "-e", FILES / "npp.exe", "--", "/S", timeout=400)
    at_once, took = there(), time.time() - began
    for _ in range(60):
        if "=True" in there():
            break
        time.sleep(1)
    time.sleep(10)
    inside("stop", "-b", "trial")
    t.note("1 install without a click, bottles-cli run", "passed" if "8.9.9.1" in there() else "failed", f"exit {code} after {took:.0f} s; read at that moment: {at_once}; read after `stop`: {there()}")


def direct():
    t.step("the same space, started without the command line of Bottles")
    code, _ = inside("standalone", "-b", "trial")
    script = bottle() / "standalone"
    if not script.exists():
        return t.note("1 the script that Bottles writes", "failed", f"exit {code}")
    print(script.read_text()[-600:])
    # The script sets the environment of the space and then runs what it is given; the runner has to be named.
    code, _ = inside(script, START, FILES / "broken.exe", "/S", command="bash", timeout=240)
    t.note("1 broken installer, through the script that Bottles writes", "passed" if code else "failed", f"exit {code}")
    code, _ = inside(script, START, FILES / "npp.exe", "/S", command="bash", timeout=400)
    t.note("1 install without a click, through the script", "passed" if code == 0 else "failed", f"exit {code}; {there()}")
    code, _ = inside(script, START, "cmd", "/c", "exit 7", command="bash", timeout=200, more=("--unshare=network",))
    t.note("7 the script without a network", "passed" if code == 7 else "failed", f"asked for exit code 7, got {code}")


def work():
    t.step("open, save, what can be seen")
    note = FILES / "note.txt"
    process = opened("bash", bottle() / "standalone", START, "C:\\Program Files\\Notepad++\\notepad++.exe", t.dos(note))
    ident, title, seconds = t.wait_window(r"note\.txt.*Notepad\+\+", 90)
    time.sleep(3)
    if ident:
        t.focus(ident)
        t.key("ctrl+End")
        t.typed("\nsecond line")
        t.key("ctrl+s")
        time.sleep(1)
    t.shot("open")
    code = t.close(ident, process, "close")
    saved = "second line" in note.read_text()
    t.note("2 open, save, close", "passed" if saved and code == 0 else "failed", f"window '{title}' after {seconds:.0f} s, saved={saved}, exit code {code}")
    (HOME / "Documents/canary.txt").write_text("canary-7731\n")
    code, text = inside(bottle() / "standalone", START, "cmd", "/c", "type", t.dos(HOME / "Documents/canary.txt"), command="bash", timeout=200)
    _, text2 = inside(bottle() / "standalone", START, "cmd", "/c", "type", t.dos(note), command="bash", timeout=200)
    t.note("5 the home folder through Z:", "passed" if "canary-7731" not in text else "look", f"a file in Documents readable={'canary-7731' in text}, a file in the one folder that was opened readable={'second line' in text2}")


def games(ident):
    return DATA / "umu/games" / ident, DATA / "umu/prefixes" / ident


def through_umu():
    """Bottles can also start a program with umu and Proton. That part has its own commands."""
    t.step("the part of Bottles that uses umu and Proton")
    proton, want, photo = t.RUNNERS["proton"], t.PROGRAMS["fastrawviewer"], raw_viewer.photo(t)
    folder = DATA / "runners" / proton["version"]
    folder.mkdir(parents=True)
    subprocess.run(["tar", "-xf", t.state.fetch(proton["url"], proton["sha256"]), "-C", folder, "--strip-components=1"], check=True)
    good, bad = FILES / "raw.exe", FILES / "raw-broken.exe"
    shutil.copy(t.state.fetch(want["installer"]["url"], want["installer"]["sha256"]), good)
    bad.write_bytes(good.read_bytes()[: good.stat().st_size // 2])
    exe, ident = f"{want['folder']}/{want['start']}", ""
    for label, file in (("broken installer", bad), ("install without a click", good)):
        code, text = inside("umu", "add", "--name", label.split()[0], "--executable", file, "--proton", folder)
        ident = (re.findall(r"[0-9a-f]{8}-[0-9a-f-]{27}", text) or [""])[-1]
        began = time.time()
        code, _ = inside("umu", "run", "--game", ident, *(f"--arg={a}" for a in want["installer"]["args"]))
        prefix = games(ident)[1]
        listed = [v.get("DisplayVersion") for key, v in t.state.registry(prefix, "system.reg").items()
                  if "\\currentversion\\uninstall\\" in key and re.search(want["listed"], v.get("DisplayName", ""))]
        ok = (prefix / "drive_c" / exe).exists()
        t.note(f"1 {label}, bottles-cli umu run", "passed" if (code == 0) == (file == good) and ok == (file == good) else "failed", f"exit {code}, {time.time() - began:.0f} s; read from outside: listed version {listed}, program file there={ok}")
    game, prefix = games(ident)
    print((game / "game.yml").read_text() if game.exists() else "no description")
    inside("umu", "set-executable", "--game", ident, "--executable", prefix / "drive_c" / exe)
    inside("--json", "umu", "status", "--game", ident)
    outside_launch, t.launch = t.launch, lambda program, *args, **more: opened("bottles-cli", "umu", "run", "--game", ident, *(f"--arg={a}" for a in args), share=photo.parent)
    try:
        for again in (False, True):
            passed, detail, process = raw_viewer.use_raw_viewer(t, None, again=again, tag="-again" if again else "")
            t.note("2 the raw viewer, started a second time" if again else "2 the raw viewer opens and rates a photo", "passed" if passed else "failed", detail)
    finally:
        t.launch = outside_launch
    subprocess.run(["flatpak", "kill", APP], capture_output=True)
    print("outside of Bottles' own folder:", t.sh(f"ls -d {HOME}/.local/share/umu/* {HOME}/Games/* 2>/dev/null; du -sm {HOME}/.local/share/umu {prefix}"))
    shutil.rmtree(game)
    shutil.rmtree(prefix)
    code, text = inside("umu", "list")
    t.note("4 the two folders of one program deleted", "passed" if ident not in text and not prefix.exists() else "failed", f"`umu list` exit {code}: {text.split()}")


def runner_stays():
    t.step("does the runner change by itself?")
    before = (bottle() / "bottle.yml").read_text()
    inside("list", "bottles")
    inside("info", "health-check")
    after = (bottle() / "bottle.yml").read_text()
    changed = [line for line in after.splitlines() if line not in before.splitlines()]
    t.note("3 the runner after more commands", "passed" if setting("trial", "Runner") == WINE else "failed", f"runner {setting('trial', 'Runner')}, lines changed in its description: {changed[:6]}; runners there now: {fetched().get('runners')}")
    other = next((r for r in fetched()["runners"] if r != WINE), None)
    if other:
        code, _ = inside("edit", "-b", "trial", "--runner", other)
        t.note("3 the runner changed by hand", "look", f"exit {code}, read from outside: {setting('trial', 'Runner')}")
        inside("edit", "-b", "trial", "--runner", WINE)
    code, _ = inside("reg", "add", "-b", "trial", "-k", "HKEY_CURRENT_USER\\Software\\Wine\\DllOverrides", "-v", "winemenubuilder.exe", "-d", "disabled", "-t", "REG_SZ")
    inside("stop", "-b", "trial")
    t.note("3 a DLL setting through the command line", "look", f"exit {code}, read from outside: {t.state.registry(bottle(), 'user.reg').get(t.state.split('HKCU' + chr(92) + 'Software' + chr(92) + 'Wine' + chr(92) + 'DllOverrides')[1])}")


def microphones():
    """RODE Central, because others report that it works here."""
    t.step("RODE Central in a space of its own")
    want = t.PROGRAMS["rode-central"]
    file = t.state.installer(want["installer"])
    shutil.copy(file, FILES / "rode.msi")
    inside("new", "--bottle-name", "rode", "--environment", "custom", "--runner", WINE)
    inside("standalone", "-b", "rode")
    script = bottle("rode") / "standalone"
    began = time.time()
    code, _ = inside(script, START, "msiexec", "/i", t.dos(FILES / "rode.msi"), *want["installer"]["args"], command="bash", timeout=600)
    inside("stop", "-b", "rode")
    found = list((bottle("rode") / "drive_c").rglob(want["start"]))
    print("found:", found)
    exe = str(found[0].relative_to(bottle("rode") / "drive_c")) if found else f"{want['folder']}/{want['start']}"
    t.note("RODE Central: install without a click", "passed" if code == 0 and "=True" in there("rode", want["listed"], exe) else "failed", f"exit {code}, {time.time() - began:.0f} s; {there('rode', want['listed'], exe)}")
    begin = lambda: opened("bash", script, START, "C:\\" + exe.replace("/", "\\"))
    process = begin()
    ident, title, seconds = t.wait_window("R.?DE", 90)
    time.sleep(12)
    t.shot("rode")
    print("windows:", t.windows())
    code = t.close(ident, process, "rode-close")
    t.note("RODE Central: a window with its name", "passed" if ident else "failed", f"window '{title}' after {seconds:.0f} s, exit code {code}")


def removal():
    t.step("remove one space")
    window("bottles-before")
    inside("add", "-b", "trial", "-n", "Notepad++", "-p", bottle() / "drive_c/Program Files/Notepad++/notepad++.exe")
    outside = [p for p in t.sh(["find", str(HOME), "-path", str(HOME / ".local/share/flatpak"), "-prune", "-o", "-type", "f", "-newer", str(FILES / "broken.exe"), "-print"]).splitlines() if f"/.var/app/{APP}/" not in p]
    print("outside of Bottles' own folder:", [p.replace(str(HOME), "~") for p in outside])
    inside("stop", "-b", "trial")
    shutil.rmtree(bottle())
    code, text = inside("list", "bottles")
    named = t.sh(["grep", "-rlE", r"\btrial\b", str(HOME / ".var/app" / APP), "--include=*.yml", "--include=*.yaml", "--include=*.json", "--include=*.desktop", "--include=*.db"])
    print("list:", text)
    t.note("4 the folder of one space deleted", "passed" if "trial" not in re.findall(r"[\w-]+", text) else "failed", f"`list bottles` exit {code} still names it={'trial' in re.findall(r'[\w-]+', text)}; files that name it: {named.replace(str(HOME), '~').splitlines()}; folder back={bottle().exists()}")
    window("bottles-after")
    t.note("3 the runner after the window was open twice", "passed" if setting("trial__190", "Runner") in (WINE, None) else "failed", f"runner of the other space: {[setting(p.name, 'Runner') for p in (DATA / 'bottles').iterdir()]}; runners there: {fetched().get('runners')}")
    left = t.sh("ps -eo args | grep -iE 'wineserver|\\.exe|bottles' | grep -vE 'grep|bottles.py'")
    t.note("4 processes left", "passed" if not left else "look", left[:300])


def main():
    prepare()
    for part in (spaces, installers, direct, work, runner_stays, through_umu, microphones, removal):
        try:
            part()
        except Exception as problem:
            traceback.print_exc()
            t.shot(f"problem-{part.__name__}")
            t.note(part.__name__, "failed", f"the trial stopped here: {problem!r}"[:300])
    space = lambda path: t.size(path)[0]
    t.note("8 size", "look", f"the Flatpak with its runtimes {space(HOME / '.local/share/flatpak')} MB, runners {space(DATA / 'runners')} MB, other parts {space(DATA / 'dxvk')}+{space(DATA / 'vkd3d')}+{space(DATA / 'nvapi')} MB, one space {space(bottle('rode'))} MB")


if __name__ == "__main__":
    main()
    print("\n" + "\n".join(t.RESULTS))
    sys.exit(0)
