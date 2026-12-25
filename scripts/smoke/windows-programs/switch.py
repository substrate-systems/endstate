#!/usr/bin/env python3
"""Try the Windows program, then change to another app and remove the first.

    switch.py RUNNER fastrawviewer OUT
"""
import json
import os
import shutil
import subprocess
import time
import traceback
from pathlib import Path

import raw_viewer
import trial as t

HOME, OUT, NAME = t.HOME, t.OUT, t.NAME
OWN = ("Things", "Documents", "Pictures", "Music", "Desktop", "Downloads")
OTHER = "org.darktable.Darktable"


def look():
    """Every file of the home with its checksum. Runners and runtimes count as one line each."""
    found = {}
    for base, folders, names in os.walk(HOME):
        here = str(Path(base).relative_to(HOME))
        for big in (".local/share/windows-programs/runners", ".local/share/umu", ".local/share/flatpak"):
            if here == big:
                found[big + "/"] = "folder"
                folders[:], names = [], []
        for name in names:
            path = Path(base) / name
            found[str(path.relative_to(HOME))] = t.state.sha256(path) if path.is_file() else os.path.realpath(path)
    return found


def difference(title, before, after):
    new = sorted(set(after) - set(before))
    gone = sorted(set(before) - set(after))
    changed = sorted(p for p in after if p in before and before[p] != after[p])
    print(f"\n--- {title}: {len(new)} new, {len(gone)} gone, {len(changed)} changed")
    tops = {}
    for path in new:
        parts = path.split("/")
        top = path if parts[0] in OWN else "/".join(parts[:4])
        tops[top] = tops.get(top, 0) + 1
    for top, count in sorted(tops.items()):
        print(f"  new      {top}{f'   ({count} files)' if count > 1 else ''}")
    for path in gone[:40]:
        print(f"  gone     {path}")
    for path in changed[:40]:
        print(f"  changed  {path}")
    return new, gone, changed


def own(files):
    return {p: h for p, h in files.items() if p.split("/")[0] in OWN}


def save_inside(program):
    """Save a file where a Windows program offers to, and see where it lands."""
    where = {}
    for place in ("%USERPROFILE%\\Documents", "%USERPROFILE%\\Desktop", "%USERPROFILE%\\Pictures", "C:\\Saved", "%APPDATA%"):
        name = "from-" + place.split("\\")[-1].strip("%").lower() + ".txt"
        t.console(program, "cmd", "/c", f"mkdir {place} & echo invented > {place}\\{name}")
        hits = [p for p in HOME.rglob(name) if p.is_file()]
        inside = program.space / "drive_c"
        where[place] = ["inside the space: " + str(p.relative_to(inside)) if inside in p.parents else "in the home: " + str(p.relative_to(HOME)) for p in hits]
    program.settle()
    for place, hits in where.items():
        print(f"  saved to {place}: {hits}")
    return where


def remove_while_running(program):
    """What happens when somebody deletes the folder of the space while the program runs? Done on a copy."""
    copy = t.state.Program(t.describe(f"{NAME}-copy"))
    subprocess.run(["cp", "-a", program.space, copy.space], check=True)
    file = raw_viewer.photo(t)
    before = t.state.sha256(file), raw_viewer.rating(file)
    process = t.launch(copy, t.dos(file))
    ident, title, _ = t.wait_window(r"target|FastRawViewer", 120)
    time.sleep(12)
    code, text = t.tool("undo", OUT / f"wanted-{NAME}-copy.json")
    t.note("A the undo refuses while the program runs", "passed" if code and copy.space.exists() and ident else "failed", text.splitlines()[-1] if text else "")
    shutil.rmtree(copy.space, ignore_errors=True)
    time.sleep(3)
    t.shot("space-gone")
    still = t.windows()
    if ident:
        t.focus(ident)
        t.key("alt+5")
        time.sleep(3)
    rated = raw_viewer.rating(file)
    code = t.close(ident, process, "space-gone")
    t.stop(copy, process)
    time.sleep(5)
    back = sorted(str(p.relative_to(copy.space)) for p in copy.space.rglob("*") if p.is_file()) if copy.space.exists() else []
    after = t.state.sha256(file), raw_viewer.rating(file)
    t.note("A the folder deleted while the program runs", "look", f"window still there={bool(still)}, a rating given after that: {rated}, exit code {code}, written back into the deleted folder: {back[:8]} ({len(back)}), photo unchanged={before[0] == after[0]}")
    shutil.rmtree(copy.space, ignore_errors=True)
    copy.menu()[0].unlink(missing_ok=True)


def other_app():
    """Endstate installs the other app from its own catalogue."""
    manifest = OUT / "other-app.jsonc"
    manifest.write_text(json.dumps({"version": 1, "name": "raw-photos", "apps": [
        {"id": "darktable", "driver": "flatpak", "refs": {"linux": OTHER}}]}, indent=2))
    began = time.time()
    done = subprocess.run(["endstate", "apply", "--manifest", manifest, "--json"], capture_output=True, text=True, timeout=1500)
    took = time.time() - began
    try:
        reply = json.loads(done.stdout)
        answer = json.dumps({"success": reply.get("success"), "summary": (reply.get("data") or {}).get("summary"), "error": reply.get("error")})
    except ValueError:
        answer = (done.stdout + done.stderr)[-1500:]
    there = subprocess.run(["flatpak", "info", "--user", OTHER], capture_output=True, text=True)
    print(there.stdout)
    t.note("A Endstate installs the other app", "passed" if done.returncode == 0 and there.returncode == 0 else "failed", f"exit {done.returncode}, {took:.0f} s, {answer}")


def open_there(file):
    picture = OUT / "opened-elsewhere.jpg"
    done = subprocess.run(["flatpak", "run", f"--filesystem={OUT}", "--command=darktable-cli", OTHER, file, picture, "--width", "900"],
                          capture_output=True, text=True, timeout=400)
    size = t.sh(["identify", "-format", "%wx%h %k colours", picture]) if picture.exists() else "no picture"
    print((done.stdout + done.stderr)[-1500:])
    t.note("A the other app reads the photo", "passed" if picture.exists() else "failed", f"exit {done.returncode}, {size}")
    (file.parent / "target.CR2.xmp").unlink(missing_ok=True)  # the command line wrote one; now it is the turn of the window
    log = open(OUT / "programs.log", "a")
    process = subprocess.Popen(["dbus-run-session", "--", "flatpak", "run", "--socket=x11", OTHER, file], stdout=log, stderr=log, start_new_session=True)
    ident, title, seconds = t.wait_window("darktable", 120)
    time.sleep(25)
    t.shot("other-app")
    print("windows:", t.windows())
    code = t.close(ident, process, "other-app")
    subprocess.run(["flatpak", "kill", OTHER], capture_output=True)
    ratings = raw_viewer.rating(file)
    t.note("A the other app shows the photo and the rating", "passed" if ident and ratings.get("target.CR2.xmp") == "3" else "look", f"window '{title}' after {seconds:.0f} s, exit code {code}, ratings in the files beside the photo {ratings}")


def main():
    file = raw_viewer.photo(t)
    shutil.rmtree(t.ROOT)  # the photo came through the cache of the state tool
    start = look()
    want = t.describe(NAME)
    code, text = t.tool("apply", want)
    program = t.state.Program(want)
    if code:
        return t.note("A the switch", "not tried", text[-300:])
    ok, detail, process = t.USE[NAME](program)
    t.note("A work with the Windows program", "passed" if ok else "failed", detail)
    t.stop(program, process)
    where = save_inside(program)
    between = look()
    difference("after working with the Windows program", start, between)
    code, text = t.tool("found", want)
    inside = [h for hits in where.values() for h in hits if h.startswith("inside")]
    t.note("A files saved inside the space are found", "passed" if all(h.split(": ")[1] in text for h in inside) else "failed", f"where they landed: {where}")
    remove_while_running(program)

    other_app()
    code, text = t.tool("undo", want, "--refuse")
    t.note("A the undo stops when own files are inside", "passed" if code and program.space.exists() else "failed", text.replace("\n", " / "))
    code, text = t.tool("undo", want, "--move-to", str(HOME / "Documents/From FastRawViewer"))
    removed = look()
    for folder in (t.ROOT, HOME / ".local/share/umu"):  # no space is left, so no runner is needed
        shutil.rmtree(folder, ignore_errors=True)
    end = look()
    new, gone, changed = difference("after the switch, against the start", start, end)
    mine, now = own(start), own(end)
    same = all(now.get(p) == h for p, h in mine.items())
    t.note("A the person's own files are byte for byte the same", "passed" if same else "failed", f"{len(mine)} files, new among them: {sorted(set(now) - set(mine))}")
    traces = [p for p in new if p.split("/")[0] not in OWN and not p.startswith((".local/share/flatpak", ".var/", ".local/share/endstate", ".local/state/endstate"))]
    t.note("A traces outside the own folders", "passed" if not traces else "look", str(traces[:25]))
    words = t.sh(["grep", "-rIliE", "fastrawviewer|wineprefix|libraw llc", str(HOME), "--exclude-dir=flatpak", "--exclude-dir=.var"])
    t.note("A files that still name the program", "passed" if not words else "look", words.replace(str(HOME), "~").replace("\n", ", "))
    left = t.sh("ps -eo args | grep -iE 'wine|\\.exe|proton|pressure|umu' | grep -vE 'grep|switch.py'")
    t.note("A processes left", "passed" if not left else "failed", left[:300])
    open_there(file)
    after = own(look())
    t.note("A own files after the other app opened them", "passed" if all(after.get(p) == now[p] for p in now) else "look", f"new: {sorted(set(after) - set(now))}, changed: {[p for p in now if after.get(p) != now[p]]}")


if __name__ == "__main__":
    try:
        main()
    except Exception as problem:
        traceback.print_exc()
        t.shot("problem")
        t.note("A the switch stopped", "failed", repr(problem)[:300])
    print("\n" + "\n".join(t.RESULTS))
