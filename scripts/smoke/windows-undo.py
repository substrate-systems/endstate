#!/usr/bin/env python3
"""Set a computer up on Windows with real apps, undo the setup, and look at what is there.

    windows-undo.py whole    <engine>   the undo of a complete setup, then a removal of one app, then one of an open app
    windows-undo.py cut      <engine>   the setup ends by force after its first app
    windows-undo.py removed  <engine>   the person removed an app and a tool before the undo
    windows-undo.py waits    <engine>   an uninstaller waits for longer than Endstate does

An undo leaves every app and takes back the rest. Only the app that the person picks then goes. It looks at the folders, the uninstall list of Windows and Winget, not at the answer of the engine. It installs apps
and removes them, so it runs only on a computer that GitHub throws away. Every check runs, also after one failed.
"""

import json
import os
import pathlib
import shutil
import subprocess
import sys
import time

WINDOWS = os.name == "nt"
if WINDOWS:
    import winreg

LOCAL = pathlib.Path(os.environ.get("LOCALAPPDATA", "."))
ROAMING = pathlib.Path(os.environ.get("APPDATA", "."))
HOME = pathlib.Path.home()
PROGRAMS = pathlib.Path(os.environ.get("ProgramFiles", "."))
WORK = pathlib.Path(os.environ.get("RUNNER_TEMP", ".")) / "windows-undo"

EXTENSION = "editorconfig.editorconfig"
EARLIER = "BurntSushi.ripgrep.MSVC"  # it is there before the setup
# The apps of the setup: one installer for the user, one MSI, one archive, one NSIS installer, and then two installers
# for the user of which one keeps its data in the folder of the program.
APPS = {
    "editor": ("Microsoft.VisualStudioCode", [LOCAL / "Programs/Microsoft VS Code/Code.exe", PROGRAMS / "Microsoft VS Code/Code.exe"]),
    "terminal": ("PuTTY.PuTTY", [PROGRAMS / "PuTTY/putty.exe"]),
    "viewer": ("sharkdp.bat", list()),
    "notes": ("Notepad++.Notepad++", [PROGRAMS / "Notepad++/notepad++.exe"]),
    "vault": ("Obsidian.Obsidian", [LOCAL / "Programs/Obsidian/Obsidian.exe"]),
    "chat": ("Telegram.TelegramDesktop", [ROAMING / "Telegram Desktop/Telegram.exe"]),
}
# Settings that are there before the setup. The setup writes over the first two.
BEFORE = {
    ROAMING / "Code/User/settings.json": b'{\r\n  // my own line\r\n  "editor.fontSize": 13,\r\n  "window.zoomLevel": 1\r\n}\r\n',
    ROAMING / "bat/config": b'--theme="Nord"\r\n',
    ROAMING / "Notepad++/before.txt": b"from an earlier installation\r\n",
    ROAMING / "obsidian/before.txt": b"from an earlier installation\r\n",
    ROAMING / "Telegram Desktop/before.txt": b"from an earlier installation\r\n",
    ROAMING / "Telegram Desktop/tdata/before.txt": b"from an earlier installation\r\n",
}
NEW_FILE = ROAMING / "bat/themes/brought.tmTheme"
SESSION = r"Software\SimonTatham\PuTTY\Sessions\made-by-me"
UNINSTALL = r"Software\Microsoft\Windows\CurrentVersion\Uninstall"

failures = []


def say(mark, what, detail=""):
    print(mark, what, f"| {detail}" if detail else "", flush=True)


def check(what, good, detail=""):
    say("yes " if good else "NO  ", what, detail)
    if not good:
        failures.append(what)


def run(*command, seconds=900):
    print("$", " ".join(map(str, command)), flush=True)
    try:
        return subprocess.run(list(map(str, command)), capture_output=True, text=True, encoding="utf-8", errors="replace", timeout=seconds)
    except subprocess.TimeoutExpired:
        return None


def endstate(engine, *args, seconds=1200):
    """The envelope of one command, or None when it did not end in time."""
    done = run(engine, *args, "--json", seconds=seconds)
    if done is None:
        return None
    try:
        envelope = json.loads(done.stdout)
    except ValueError:
        sys.exit(f"no answer from {args[0]}: {done.stdout[-3000:]}\n{done.stderr[-3000:]}")
    data = envelope.get("data") or {}
    words = {name: data[name] for name in ("removedRefs", "failedRefs", "removedPackages", "partial", "newGeneration", "warning", "warnings", "settings", "additions", "results", "stateRunId", "summary") if name in data}
    envelope["stderr"] = done.stderr
    print("  answer:", json.dumps({"success": envelope.get("success"), "error": envelope.get("error"), **words})[:6000], flush=True)
    return envelope


def uninstall_list():
    names = {}
    for root, view in ((winreg.HKEY_CURRENT_USER, 0), (winreg.HKEY_LOCAL_MACHINE, winreg.KEY_WOW64_64KEY), (winreg.HKEY_LOCAL_MACHINE, winreg.KEY_WOW64_32KEY)):
        try:
            key = winreg.OpenKey(root, UNINSTALL, 0, winreg.KEY_READ | view)
        except OSError:
            continue
        with key:
            for index in range(winreg.QueryInfoKey(key)[0]):
                child = winreg.EnumKey(key, index)
                try:
                    with winreg.OpenKey(key, child) as entry:
                        names[f"{root}:{view}:{child}"] = winreg.QueryValueEx(entry, "DisplayName")[0]
                except OSError:
                    pass
    return names


def package_folder(ref):
    found = sorted((LOCAL / "Microsoft/WinGet/Packages").glob(ref + "_*")) + sorted((PROGRAMS / "WinGet/Packages").glob(ref + "_*"))
    return found[0] if found else None


def programs(app):
    """The program files of an app that are there now."""
    ref, places = APPS[app]
    places = [place for place in places if place.exists()]
    folder = package_folder(ref)
    return places + (sorted(folder.rglob("*.exe")) if folder else [])


def listed(ref):
    done = run("winget", "list", "--id", ref, "--exact", "--accept-source-agreements", "--disable-interactivity")
    return bool(done) and done.returncode == 0


def npm_has_tool():
    root = run(shutil.which("npm"), "root", "--global").stdout.strip()
    return (pathlib.Path(root) / "semver/package.json").exists()


def editor_has_extension():
    file = HOME / ".vscode/extensions/extensions.json"
    return file.exists() and EXTENSION in file.read_text(encoding="utf-8").lower()


def session_exists():
    try:
        winreg.CloseKey(winreg.OpenKey(winreg.HKEY_CURRENT_USER, SESSION))
        return True
    except OSError:
        return False


def read(path):
    return path.read_bytes() if path.exists() else None


def snapshot():
    """What a second undo could change."""
    files = {str(path): read(path) for path in [*BEFORE, NEW_FILE, *mine]}
    return {"apps": {app: [str(p) for p in programs(app)] for app in APPS}, "listed": uninstall_list(), "files": files,
            "tool": npm_has_tool(), "extension": editor_has_extension(), "session": session_exists(), "earlier": [str(p) for p in [package_folder(EARLIER)] if p]}


def write(path, data):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(data)


FOLDERS = {}  # where each app keeps its files
mine = []  # what the person makes with the apps after the setup


def make_my_files():
    for app in APPS:
        for program in programs(app)[:1]:
            mine.extend([program.parent / "made-by-me.txt", program.parent / "made-by-me/notes.txt"])
    mine.extend([ROAMING / "Code/User/snippets/made-by-me.json", ROAMING / "bat/made-by-me.txt", ROAMING / "Notepad++/made-by-me.xml", ROAMING / "obsidian/made-by-me.json",
                 ROAMING / "Telegram Desktop/tdata/made-by-me.txt", HOME / "Documents/made-by-me.txt"])
    for path in mine:
        write(path, b"{}\r\n")
    winreg.CloseKey(winreg.CreateKey(winreg.HKEY_CURRENT_USER, SESSION))


def setup_file():
    write(WORK / "config", b'--theme="GitHub"\n')
    write(WORK / "brought.tmTheme", b"<plist/>\n")
    setup = {
        "version": 1,
        "apps": [{"id": name, "refs": {"windows": ref}} for name, (ref, _) in APPS.items()] + [{"id": "earlier", "refs": {"windows": EARLIER}}],
        "settings": [{"appId": "editor", "moduleId": "apps.vscode", "sourceOs": "windows", "id": "editor.fontSize", "value": 17}],
        "restore": [
            {"type": "copy", "source": "./config", "target": "%APPDATA%\\bat\\config", "backup": True},
            {"type": "copy", "source": "./brought.tmTheme", "target": "%APPDATA%\\bat\\themes\\brought.tmTheme", "backup": True},
        ],
        "additions": [
            {"kind": "vscode", "name": EXTENSION, "source": "shop", "app": "apps.vscode"},
            {"kind": "npm", "name": "semver", "version": "7.7.2", "source": "shop", "app": "apps.nodejs"},
        ],
    }
    path = WORK / "setup.jsonc"
    write(path, json.dumps(setup).encode())
    return path


def cut_off(engine, args):
    """Ends the engine by force once it said that the first app is installed."""
    child = subprocess.Popen([str(engine), *map(str, args), "--json", "--events", "jsonl"], stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, text=True, encoding="utf-8", errors="replace")
    for line in child.stderr:
        try:
            event = json.loads(line)
        except ValueError:
            continue
        if event.get("event") == "item" and event.get("status") == "installed":
            say("info", "the first installed app", event.get("id", ""))
            break
    time.sleep(3)  # the next app has begun
    child.kill()
    child.wait()
    for _ in range(60):  # what the engine started can go on alone
        time.sleep(5)
        busy = run("tasklist", "/FI", "IMAGENAME eq winget.exe", "/FO", "CSV", "/NH")
        if busy is None or "winget.exe" not in busy.stdout:
            break
    time.sleep(20)


def setup_ran(engine, scenario, args):
    if scenario != "cut":
        answer = endstate(engine, *args, seconds=2400)
        if answer is None or not answer.get("data"):
            sys.exit("the setup gave no answer")
        for action in answer["data"].get("actions") or []:
            say("info", f"app {action.get('id')}", f"{action.get('status')} {action.get('reason') or ''} {action.get('message') or ''}")
        return answer["data"]["stateRunId"]
    cut_off(engine, args)
    known = endstate(engine, "generations")["data"]["generations"]
    print("  history:", json.dumps(known), flush=True)
    check("the history has the run that was cut off", bool(known))
    return known[0]["runId"] if known else ""


def warned(answer, code):
    """The references that the answer names with this code."""
    return sorted(w.get("ref") or "" for w in ((answer or {}).get("data") or {}).get("warnings") or [] if w.get("code") == code)


def removed(answer):
    return sorted(((answer or {}).get("data") or {}).get("removedRefs") or [])


def settings_are_back():
    for path, data in BEFORE.items():
        found = read(path)
        check(f"the earlier file is back byte for byte: {path.parent.name}/{path.name}", found == data, repr(found) if found != data else "")
    check("the file that the setup brought is gone", not NEW_FILE.exists())


def undo(engine, run_id, *options):
    """Undoes the run and then its files, as the app of Endstate does."""
    answer = endstate(engine, "rollback", "--run-id", run_id, "--enable-restore", *(options or ["--confirm"]))
    endstate(engine, "revert", *options)
    return answer


def same(title, before, after, but=()):
    """Every app, file and entry from before is there, without the named ones."""
    for app, places in before["apps"].items():
        if app not in but:
            check(f"{title}: {app} is there as before", after["apps"][app] == places, ", ".join(after["apps"][app]) or "GONE")
    lost = [name for key, name in before["listed"].items() if key not in after["listed"]]
    check(f"{title}: the uninstall list lost no other app", len(lost) <= len(but), ", ".join(lost))
    check(f"{title}: the earlier app is there", after["earlier"] == before["earlier"] and bool(after["earlier"]))


def my_files(title, but=()):
    """The person's files are there. Those of a removed app can go, and the answer says so before."""
    ours = [str(package).lower() for app in but for package in FOLDERS[app]]
    for path in mine:
        if any(str(path).lower().startswith(folder) for folder in ours):
            say("info", f"{title}: a file of the person with the removed app", f"{'there' if path.exists() else 'GONE '} {path}")
        else:
            check(f"{title}: the person's file is there: {path}", path.exists())


def pick(engine, app, *options, seconds=1200):
    return endstate(engine, "rollback", "--remove-apps", "winget:" + APPS[app][0], *options, seconds=seconds)


def remove_one(engine, app, gone):
    """Picks one app after the undo, and looks that no other one goes."""
    ref = APPS[app][0]
    at_first = snapshot()
    preview = pick(engine, app, "--dry-run")
    check(f"the preview names only {app}", removed(preview) == [ref])
    check("the preview says what an uninstaller can delete", "can delete" in preview["data"].get("warning", ""))
    check("the preview of the removal changed nothing", snapshot() == at_first)
    live = pick(engine, app, "--confirm")
    now = snapshot()
    check(f"{app} is removed and said to be", live["success"] and removed(live) == [ref])
    check("the removal says what an uninstaller can delete, before it starts and in its answer", "can delete" in live["data"].get("warning", "") and "can delete" in live["stderr"])
    check(f"{app}: no program is left, and Winget no longer lists it", not now["apps"][app] and not listed(ref))
    same(f"after the removal of {app}", at_first, now, [app])
    my_files(f"after the removal of {app}", [*gone, app])
    again = pick(engine, app, "--confirm")
    check("the same pick again is refused", not again["success"] and again["error"]["code"] == "MANIFEST_VALIDATION_ERROR")
    check("and it changes nothing", snapshot() == now)


def remove_open(engine, app):
    """An open app refuses nothing. Its uninstaller closes it, or the app stays and the answer says so."""
    program = programs(app)[0]
    child = subprocess.Popen([str(program)])
    time.sleep(20)
    say("info", "the app is open", str(child.poll() is None))
    preview = pick(engine, app, "--dry-run")
    check("the preview says that the app is open", warned(preview, "app_running") == [APPS[app][0]])
    begun = time.monotonic()
    live = pick(engine, app, "--confirm")
    say("info", "the removal of the open app took", f"{time.monotonic() - begun:.0f} seconds")
    said, there = removed(live) == [APPS[app][0]], listed(APPS[app][0])
    check("the answer about the open app is true", said != there, f"said removed: {said}, listed: {there}")
    child.kill()


WAITS = """import pathlib, subprocess, sys, time
while not pathlib.Path(sys.argv[1]).exists():
    time.sleep(1)
subprocess.run(pathlib.Path(sys.argv[2]).read_text(encoding="utf-8"))
"""


def make_it_wait(name):
    """Puts a program that waits in front of the uninstaller of an app. It gives the file that lets it go on."""
    write(WORK / "waits.py", WAITS.encode())
    go, command = WORK / "go-on", WORK / "uninstall-command"
    with winreg.OpenKey(winreg.HKEY_CURRENT_USER, UNINSTALL) as root:
        for index in range(winreg.QueryInfoKey(root)[0]):
            with winreg.OpenKey(root, winreg.EnumKey(root, index), 0, winreg.KEY_READ | winreg.KEY_WRITE) as entry:
                try:
                    if not winreg.QueryValueEx(entry, "DisplayName")[0].startswith(name):
                        continue
                    quiet = winreg.QueryValueEx(entry, "QuietUninstallString")[0]
                except OSError:
                    continue
                write(command, quiet.encode())
                winreg.SetValueEx(entry, "QuietUninstallString", 0, winreg.REG_SZ, f'"{sys.executable}" "{WORK / "waits.py"}" "{go}" "{command}"')
                return go
    sys.exit(f"{name} has no quiet uninstaller")


def remove_waiting(engine, setup):
    go = make_it_wait("Obsidian")
    # The apps go in the order of the setup, so the other one would come after the one that waits.
    vault, other = APPS["vault"][0], APPS["chat"][0]
    at_first = snapshot()
    begun = time.monotonic()
    live = endstate(engine, "rollback", "--remove-apps", f"winget:{vault},winget:{other}", "--confirm", seconds=1500)
    say("info", "the removal answered after", f"{time.monotonic() - begun:.0f} seconds")
    check("the removal answered while the uninstaller waits", live is not None and not go.exists())
    check("it says that nobody knows yet, and names both apps", bool(live and live["error"]) and live["error"]["code"] == "ROLLBACK_FAILED" and warned(live, "removal_unknown") == [vault]
          and sorted(live["data"]["failedRefs"]) == sorted([vault, other]) and other in live["error"]["message"])
    check("nothing is gone", snapshot() == at_first)
    for what, args in (("a second removal of the same app", ["rollback", "--remove-apps", "winget:" + vault, "--confirm"]),
                       ("a removal of another app", ["rollback", "--remove-apps", "winget:" + other, "--confirm"]),
                       ("a setup", ["apply", "--manifest", setup, "--no-bootstrap"])):
        answer = endstate(engine, *args)
        check(f"{what} starts nothing beside it", answer["error"] is not None and answer["error"]["code"] == "INSTALLER_RUNNING" and "removed" in answer["error"]["message"])
    check("still nothing is gone", snapshot() == at_first)
    go.touch()
    for _ in range(60):
        time.sleep(5)
        if not programs("vault") and not listed(vault):
            break
    time.sleep(20)
    check("the uninstaller went on and removed the app", not programs("vault") and not listed(vault))
    now = snapshot()
    same("after the uninstaller ended", at_first, now, ["vault"])
    my_files("after the uninstaller ended", ["vault"])
    later = pick(engine, "vault", "--confirm")
    check("the next pick records that the app is gone", later["success"] and removed(later) == [vault])
    check("and it changes nothing", snapshot() == now)
    remove_one(engine, "terminal", ["vault"])


def main():
    if os.environ.get("GITHUB_ACTIONS") != "true" or os.environ.get("RUNNER_ENVIRONMENT") != "github-hosted" or not WINDOWS:
        sys.exit("This installs and removes apps. It runs only on a Windows that GitHub throws away afterwards.")
    if len(sys.argv) != 3 or sys.argv[1] not in ("whole", "cut", "removed", "waits"):
        sys.exit(__doc__)
    scenario, engine = sys.argv[1], pathlib.Path(sys.argv[2]).resolve()

    run("winget", "install", "--id", EARLIER, "--exact", "--silent", "--source", "winget", "--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity")
    for app in APPS:
        if programs(app):
            sys.exit(f"{app} is there before the setup")
    if not package_folder(EARLIER):
        sys.exit("the earlier app did not come")
    for path, data in BEFORE.items():
        write(path, data)

    setup = setup_file()
    args = ["apply", "--manifest", setup, "--no-bootstrap", "--enable-restore", "--install-added", "all"]
    run_id = setup_ran(engine, scenario, args)
    came = [app for app in APPS if programs(app)]
    say("info", "apps after the setup", ", ".join(came))
    if scenario != "cut":
        check("every app came", len(came) == len(APPS), ", ".join(came))
        check("the extension and the tool came", editor_has_extension() and npm_has_tool())
        check("the setting and the file came", b"17" in (read(ROAMING / "Code/User/settings.json") or b"") and b"GitHub" in (read(ROAMING / "bat/config") or b"") and NEW_FILE.exists())
    else:
        came = came[:1]  # the engine promises only what it recorded
    for app, (ref, _) in APPS.items():
        found = [program.parent for program in programs(app)[:1]]
        FOLDERS[app] = found + [ROAMING / {"notes": "Notepad++", "vault": "obsidian", "chat": "Telegram Desktop"}.get(app, ref)]
    make_my_files()
    if scenario == "removed":
        run("winget", "uninstall", "--id", APPS["terminal"][0], "--exact", "--silent", "--accept-source-agreements", "--disable-interactivity")
        run(shutil.which("npm"), "uninstall", "--global", "semver")
        check("the person removed the app and the tool", not programs("terminal") and not npm_has_tool())
        mine[:] = [path for path in mine if path.exists()]

    at_first = snapshot()
    left = sorted(APPS[app][0] for app in came)
    preview = undo(engine, run_id, "--dry-run")
    check("the preview changed nothing", snapshot() == at_first)
    check("the preview names each app of the setup as one that stays", warned(preview, "package_left") == left and not removed(preview))
    live = undo(engine, run_id)
    now = snapshot()
    check("the undo succeeded and names the same apps", live["success"] and warned(live, "package_left") == left and not removed(live))
    same("after the undo", at_first, now)
    my_files("after the undo")
    check("the person's settings in the registry are there", now["session"])
    if scenario != "cut":
        check("the extension and the tool are gone", not now["extension"] and not now["tool"])
    settings_are_back()
    undo(engine, run_id)
    check("a second undo changes nothing", snapshot() == now)

    if scenario == "whole":
        remove_one(engine, "terminal", [])
        remove_open(engine, "notes")
    elif scenario == "cut" and came:
        remove_one(engine, came[0], [])
    elif scenario == "removed":
        now = snapshot()
        gone = pick(engine, "terminal", "--confirm")
        check("a pick records the app that the person removed", gone["success"] and removed(gone) == [APPS["terminal"][0]])
        check("and it changes nothing", snapshot() == now)
    elif scenario == "waits":
        remove_waiting(engine, setup)

    print("===", scenario, "failed: " + "; ".join(failures) if failures else "every check is good", flush=True)
    sys.exit(1 if failures else 0)


if __name__ == "__main__":
    main()
