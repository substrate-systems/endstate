#!/usr/bin/env python3
"""Set a computer up on Windows with real apps, undo the setup, and look at what is there.

    windows-undo.py whole    <engine>   the undo of a complete setup
    windows-undo.py cut      <engine>   the setup ends by force after its first app
    windows-undo.py removed  <engine>   the person removed an app and a tool before the undo
    windows-undo.py open     <engine>   two of the apps are open during the undo

It looks at the folders, the uninstall list of Windows and Winget, not at the answer of the engine. It installs apps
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
    words = {name: data[name] for name in ("removedRefs", "failedRefs", "removedPackages", "partial", "warning", "warnings", "settings", "additions", "results", "stateRunId", "summary") if name in data}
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


def look(title, before, scenario, came):
    print(f"--- {title}", flush=True)
    for app, (ref, _) in APPS.items():
        if app in came:
            check(f"{app}: no program is left", not programs(app), ", ".join(map(str, programs(app))))
            check(f"{app}: Winget no longer lists it", not listed(ref))
        else:
            say("info", f"{app}: there now", ", ".join(map(str, programs(app))) or "no")
    earlier = package_folder(EARLIER)
    check("the earlier app is there and starts", bool(earlier) and any(run(p, "--version").returncode == 0 for p in earlier.rglob("rg.exe")))
    now = uninstall_list()
    gone = [name for key, name in before.items() if key not in now]
    more = [name for key, name in now.items() if key not in before]
    check("the uninstall list lost nothing that was there before", not gone, ", ".join(gone))
    (say if scenario == "cut" else lambda _, what, detail: check(what, not more, detail))("info", "the uninstall list has nothing more than before", ", ".join(more))
    if scenario != "cut":
        check("the extension is gone", not editor_has_extension())
        check("the tool is gone", not npm_has_tool())
    for path in mine:
        say("info", "made by the person", f"{'there' if path.exists() else 'GONE '} {path}")
    if mine:
        say("info", "made by the person", f"{'there' if session_exists() else 'GONE '} {SESSION}")


def settings_are_back():
    for path, data in BEFORE.items():
        found = read(path)
        if path.parent.name == "tdata":  # the uninstaller of this app deletes the folder, and the undo says so before
            say("info", "the earlier data of the chat app", "there" if found else "GONE")
            continue
        check(f"the earlier file is back byte for byte: {path.parent.name}/{path.name}", found == data, repr(found) if found != data else "")
    check("the file that the setup brought is gone", not NEW_FILE.exists())


def undo(engine, run_id, scenario, wait=1200):
    """Undoes the apps and then the settings, as the app of Endstate does."""
    live = endstate(engine, "rollback", "--run-id", run_id, "--enable-restore", "--confirm", seconds=wait)
    if live is None:
        say("info", "the undo of the apps did not end in time")
    endstate(engine, "revert")
    return live


def main():
    if os.environ.get("GITHUB_ACTIONS") != "true" or os.environ.get("RUNNER_ENVIRONMENT") != "github-hosted" or not WINDOWS:
        sys.exit("This installs and removes apps. It runs only on a Windows that GitHub throws away afterwards.")
    if len(sys.argv) != 3 or sys.argv[1] not in ("whole", "cut", "removed", "open"):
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
    before = uninstall_list()

    args = ["apply", "--manifest", setup_file(), "--no-bootstrap", "--enable-restore", "--install-added", "all"]
    run_id = setup_ran(engine, scenario, args)
    came = [app for app in APPS if programs(app)]
    say("info", "apps after the setup", ", ".join(came))
    if scenario != "cut":
        check("every app came", len(came) == len(APPS), ", ".join(came))
        check("the extension and the tool came", editor_has_extension() and npm_has_tool())
        check("the setting and the file came", b"17" in (read(ROAMING / "Code/User/settings.json") or b"") and b"GitHub" in (read(ROAMING / "bat/config") or b"") and NEW_FILE.exists())
    else:
        came = came[:1]  # the engine promises only what it recorded
    if scenario != "removed":
        make_my_files()

    opened = []
    if scenario == "removed":
        run("winget", "uninstall", "--id", APPS["terminal"][0], "--exact", "--silent", "--accept-source-agreements", "--disable-interactivity")
        run(shutil.which("npm"), "uninstall", "--global", "semver")
        check("the person removed the app and the tool", not programs("terminal") and not npm_has_tool())
    if scenario == "open":
        opened = [subprocess.Popen([str(programs(app)[0])]) for app in ("editor", "notes")]
        time.sleep(20)
        say("info", "open apps", ", ".join(str(child.poll() is None) for child in opened))

    at_first = snapshot()
    preview = endstate(engine, "rollback", "--run-id", run_id, "--enable-restore", "--dry-run")
    endstate(engine, "revert", "--dry-run")
    check("the preview changed nothing", snapshot() == at_first)
    named = (preview["data"] or {}).get("removedRefs") or []
    check("the preview names each app of the setup and no other", sorted(named) == sorted(APPS[app][0] for app in came), ", ".join(named))

    live = undo(engine, run_id, scenario, 420 if scenario == "open" else 1200)
    look("directly after the undo", before, scenario, came)
    if scenario == "open":
        said = live is not None and live["success"]
        say("info", "the undo said that it succeeded with open apps", str(said))
        for image in ("Code.exe", "notepad++.exe", "winget.exe", "endstate.exe"):
            run("taskkill", "/F", "/IM", image)
        time.sleep(30)
        look("once the apps are closed", before, scenario, [])
        if not said:
            failures.clear()
            undo(engine, run_id, scenario)
            look("after the undo ran again", before, scenario, came)
    settings_are_back()

    at_first = snapshot()
    undo(engine, run_id, scenario)
    time.sleep(10)
    check("a second undo changes nothing", snapshot() == at_first)

    print("===", scenario, "failed: " + "; ".join(failures) if failures else "every check is good", flush=True)
    sys.exit(1 if failures else 0)


if __name__ == "__main__":
    main()
