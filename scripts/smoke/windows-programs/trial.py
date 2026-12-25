#!/usr/bin/env python3
"""Try one Windows program with one runner in an invented home and write down what happened.

    trial.py RUNNER PROGRAM OUT
"""
import json, os, re, shutil, signal, subprocess, sys, time, traceback
from pathlib import Path

HERE = Path(__file__).resolve().parent
RUNNER, NAME, OUT = sys.argv[1], sys.argv[2], Path(sys.argv[3])
HOME = Path(os.environ["HOME"])
FILES = HOME / "Things"
ROOT = HOME / ".local/share/windows-programs"
OUT.mkdir(parents=True, exist_ok=True)
os.environ["RUNLOG"] = str(OUT / "programs.log")

import importlib.util
spec = importlib.util.spec_from_file_location("state", HERE / "state.py")
state = importlib.util.module_from_spec(spec)
spec.loader.exec_module(state)

RUNNERS = json.loads((HERE / "runners.json").read_text())
PROGRAMS = json.loads((HERE / "programs.json").read_text())
RESULTS = []


def note(point, result, detail=""):
    line = f"RESULT|{RUNNER}|{NAME}|{point}|{result}|{detail}"
    print(line, flush=True)
    RESULTS.append(line)
    (OUT / "results.txt").write_text("\n".join(RESULTS) + "\n")


def step(title):
    print(f"\n=== {title}", flush=True)


def sh(command, timeout=60, **more):
    done = subprocess.run(command, shell=isinstance(command, str), capture_output=True, timeout=timeout, **more)
    return done.stdout.decode("utf-8", "replace").strip()


def describe(space, runner=RUNNER, older=False, registry=True):
    want = json.loads(json.dumps(PROGRAMS[NAME]))
    old = want.pop("older", None)
    if older:
        want["version"] = old["version"]
        want["installer"] |= {"url": old["url"], "sha256": old["sha256"]}
    want |= {"runner": RUNNERS[runner], "space": space}
    if not registry:
        want.pop("registry", None)
    else:
        want["registry"] = want.get("registry", {}) | {"HKCU\\Software\\Wine\\DllOverrides": {"winemenubuilder.exe": "disabled"}}
    path = OUT / f"wanted-{space}{'-older' if older else ''}{'' if runner == RUNNER else '-' + runner}.json"
    path.write_text(json.dumps(want, indent=2))
    return path


def tool(command, description, *more):
    began = time.time()
    if command == "undo" and not more:
        more = ("--move-to", f"/tmp/kept/{Path(description).stem}")
    done = subprocess.run([sys.executable, HERE / "state.py", command, description, *more],
                          capture_output=True, text=True, timeout=1200)
    text = (done.stdout + done.stderr).strip()
    print(f"$ state.py {command} {Path(description).name}   [{time.time() - began:.1f} s, exit {done.returncode}]\n{text}", flush=True)
    return done.returncode, text


# --- the screen ----------------------------------------------------------------

def windows():
    """The open windows. The list of the window manager can break, so ask the screen itself then."""
    done = subprocess.run(["wmctrl", "-l"], capture_output=True)
    rows = [line.split(None, 3) for line in done.stdout.decode("utf-8", "replace").splitlines()]
    found = [(row[0], row[3] if len(row) > 3 else "") for row in rows]
    if not found:
        idents = sh(["xdotool", "search", "--onlyvisible", "--name", ".+"]).split()
        found = [(hex(int(i)), sh(["xdotool", "getwindowname", i])) for i in idents]
        found = [(i, name) for i, name in found if name and not re.match(r"openbox", name, re.I)]
        if found:
            print("wmctrl:", done.returncode, done.stderr.decode()[:200], "| xdotool:", found)
    return found


def wait_window(pattern, seconds=90):
    began = time.time()
    while time.time() - began < seconds:
        for ident, title in windows():
            if re.search(pattern, title, re.I):
                return ident, title, time.time() - began
        time.sleep(0.5)
    return None, "", time.time() - began


def shot(name):
    sh(["import", "-window", "root", str(OUT / f"{name}.png")], timeout=30)


def focus(ident):
    sh(["wmctrl", "-i", "-a", ident])
    sh(["xdotool", "windowfocus", ident])
    time.sleep(0.7)


def key(*keys):
    for one in keys:
        sh(["xdotool", "key", "--clearmodifiers", one])
        time.sleep(0.4)


def typed(text):
    sh(["xdotool", "type", "--delay", "40", text])
    time.sleep(0.5)


def dos(path):
    return "Z:" + str(path).replace("/", "\\")


def launch(program, *args, exe=None, env=None):
    exe = exe or program.space / "drive_c" / program.want["folder"] / program.want["start"]
    first = "umu-run" if program.runner["name"] == "proton" else "wine"
    log = open(OUT / "programs.log", "a")
    log.write(f"\n$ {first} {exe} {' '.join(map(str, args))}\n")
    log.flush()
    return subprocess.Popen([first, str(exe), *map(str, args)], env=program.env() | (env or {}),
                            stdout=log, stderr=log, start_new_session=True)


def ended(process, seconds=40):
    try:
        return process.wait(seconds)
    except subprocess.TimeoutExpired:
        return None


def stop(program, process=None):
    server = "files/bin/wineserver" if program.runner["name"] == "proton" else "bin/wineserver"
    subprocess.run([program.folder / server, "-k"], env=program.env(), capture_output=True)
    if process and process.poll() is None:
        try:
            process.wait(10)
        except subprocess.TimeoutExpired:
            os.killpg(process.pid, signal.SIGTERM)
    time.sleep(1)


def console(program, *command, timeout=90):
    first = "umu-run" if program.runner["name"] == "proton" else "wine"
    done = subprocess.run([first, *command], env=program.env(), capture_output=True, timeout=timeout)
    return done.returncode, done.stdout.decode("utf-8", "replace")


def close(ident, process, name):
    """Close as a person does, and say what is asked."""
    if ident:
        sh(["wmctrl", "-i", "-c", ident])
    code = ended(process, 25)
    if code is None and ident:
        focus(ident)
        key("alt+F4")
        code = ended(process, 15)
    if code is None:
        shot(f"{name}-still-open")
        print("still open:", windows())
    return code


# --- what each program is asked to do --------------------------------------------

def use_notepad(program, again=False, tag=""):
    file = FILES / "note.txt"
    process = launch(program, dos(file))
    ident, title, seconds = wait_window(r"note\.txt.*Notepad\+\+")
    time.sleep(3)
    shot(f"open{tag}")
    if not ident:
        print("windows:", windows())
        return False, "no window", process
    focus(ident)
    if not again:
        key("ctrl+End")
        typed("\nsecond line")
        key("ctrl+s")
        time.sleep(1)
        shot("saved")
    saved = "second line" in file.read_text()
    code = close(ident, process, f"close{tag}")
    return saved and code == 0, f"window '{title}' after {seconds:.0f} s, saved={saved}, exit code {code}", process


def use_jpegview(program, again=False, tag=""):
    """Turn the photo, save it. JPEGView offers a second name beside the first, photo_proc.jpg."""
    saved = FILES / "photo_proc.jpg"
    process = launch(program, dos(saved if again else FILES / "photo.jpg"))
    ident, title, seconds = wait_window(r"photo.*JPEGView")
    time.sleep(3)
    shot(f"open{tag}")
    if not ident:
        print("windows:", windows())
        return False, "no window", process
    if not again:
        focus(ident)
        key("Down")
        time.sleep(1)
        key("ctrl+s")
        time.sleep(3)
        shot("save-asks")
        key("Return")
        time.sleep(3)
        shot("saved")
    size = sh(["identify", "-format", "%wx%h", str(saved)]) if saved.exists() else "not there"
    code = close(ident, process, f"close{tag}")
    return size == "480x640" and code == 0, f"window '{title}' after {seconds:.0f} s, the saved photo is {size}, exit code {code}", process


def use_foobar(program, again=False, tag=""):
    file = FILES / "tone.wav"
    process = launch(program, *([] if again else [dos(file)]))
    ident, title, seconds = wait_window(r"foobar2000")
    time.sleep(6)
    shot(f"open{tag}")
    if not ident:
        print("windows:", windows())
        return False, "no window", process
    for other, name in windows():
        print("window:", name)
    asked = [w for w in windows() if re.search("appearance|setup|welcome", w[1], re.I)]
    if asked:
        focus(asked[0][0])
        key("Return")
        time.sleep(2)
        shot(f"after-question{tag}")
    if again:
        # The list has to come from the space, because no file was named.
        focus(ident)
        key("ctrl+Home", "Return")
        time.sleep(3)
    loud = sound()
    ident, title, _ = wait_window(r"foobar2000", 5)
    shot(f"playing{tag}")
    lists = [str(p.relative_to(program.space)) for p in program.space.rglob("playlists-v*/*") if p.is_file()]
    code = close(ident, process, f"close{tag}")
    lists = lists or [str(p.relative_to(program.space)) for p in program.space.rglob("playlists-v*/*") if p.is_file()]
    print("lists:", lists)
    return loud > 500 and bool(lists) and code == 0, f"window '{title}' after {seconds:.0f} s, loudest sample {loud}, playlist files {len(lists)}, exit code {code}", process


def sound():
    """The loudest sample of two seconds of what the programs play."""
    raw = subprocess.run("timeout 3 parec -d quiet.monitor --format=s16le --channels=1 --rate=8000 | head -c 32000",
                         shell=True, capture_output=True).stdout
    values = [int.from_bytes(raw[i:i + 2], "little", signed=True) for i in range(0, len(raw) - 1, 2)]
    return max(map(abs, values), default=0)


def words(name):
    """The words of a picture of the screen, with their places."""
    found = []
    for row in sh(["tesseract", str(OUT / f"{name}.png"), "-", "--psm", "11", "tsv"], timeout=90).splitlines()[1:]:
        cell = row.split("\t")
        if len(cell) == 12 and float(cell[10]) > 50 and len(cell[11].strip()) > 2:
            x, y, w, h = map(int, cell[6:10])
            found.append((cell[11].strip(), x + w // 2, y + h // 2))
    return found


def use_rode(program, again=False, tag=""):
    """RODE Central without a microphone: which parts of the window work?"""
    process = launch(program)
    ident, title, seconds = wait_window(r"R.?DE", 120)
    time.sleep(12)
    shot(f"open{tag}")
    if not ident:
        print("windows:", windows())
        return False, f"no window, exit code {process.poll()}", process
    first = words(f"open{tag}")
    print("words:", " ".join(w for w, _, _ in first))
    code = close(ident, process, f"close{tag}")
    if not again:
        press_rode(lambda: launch(program), lambda started: stop(program, started))
    return bool(first) and code == 0, f"window '{title}' after {seconds:.0f} s, {len(first)} words read from the picture, exit code {code}", process


def press_rode(begin, end):
    """The first page has three things to press. Each gets a fresh start; the places are from the edge of the window."""
    for name, right, top in (("settings", 28, 46), ("help", 60, 46), ("troubleshooting", 509, 713)):
        process = begin()
        ident, _, _ = wait_window(r"R.?DE", 120)
        time.sleep(10)
        box = dict(re.findall(r"^(\w+)=(\d+)$", sh(["xdotool", "getwindowgeometry", "--shell", ident or "0"]), re.M))
        shot(f"rode-{name}-before")
        before = {w for w, _, _ in words(f"rode-{name}-before")}
        if box:
            sh(["xdotool", "mousemove", str(int(box["X"]) + int(box["WIDTH"]) - right), str(int(box["Y"]) + top), "click", "1"])
        time.sleep(6)
        shot(f"rode-{name}")
        after = [w for w, _, _ in words(f"rode-{name}")]
        print(f"after {name}:", " ".join(after))
        note(f"2 without a device: {name}", "passed" if set(after) - before else "look", f"{len(set(after) - before)} new words: {' '.join(w for w in after if w not in before)[:200]}")
        close(ident, process, f"rode-{name}-close")
        end(process)


USE = {"notepad-plus-plus": use_notepad, "jpegview": use_jpegview, "foobar2000": use_foobar, "rode-central": use_rode}

try:
    from raw_viewer import use_raw_viewer
    USE["fastrawviewer"] = lambda *a, **k: use_raw_viewer(sys.modules[__name__], *a, **k)
except ImportError:
    pass


# --- the points --------------------------------------------------------------------

def home_list():
    found = {}
    for base, folders, names in os.walk(HOME):
        for name in folders + names:
            path = Path(base) / name
            info = path.lstat()
            found[str(path.relative_to(HOME))] = (info.st_size if path.is_file() else 0, info.st_mtime_ns if path.is_file() else 0)
    return found


def compare(before, after, ignore=()):
    keep = lambda p: not any(p.startswith(i) for i in ignore)
    new = sorted(p for p in after if p not in before and keep(p))
    gone = sorted(p for p in before if p not in after and keep(p))
    changed = sorted(p for p in after if p in before and before[p] != after[p] and keep(p))
    tops = [p for p in new if str(Path(p).parent) not in new]
    return tops, gone, changed


def size(path):
    return sh(f"du -sm --apparent-size '{path}' | cut -f1"), sh(f"du -sm '{path}' | cut -f1")


def install_and_state():
    step("1 and 3: plan, apply, read, apply again")
    want = describe(NAME)
    print(want.read_text())
    program = state.Program(want)
    code, _ = tool("plan", want)
    began = time.time()
    code, text = tool("apply", want)
    took = time.time() - began
    shot("after-apply")
    there = (program.space / "drive_c" / program.want["folder"] / program.want["start"]).exists()
    note("1 install without a click", "passed" if code == 0 and there else "failed", f"state tool exit {code}, program file there={there}, {took:.0f} s with the runner; {text.splitlines()[-1] if text else ''}")
    tool("read", want)
    before = home_list()
    began = time.time()
    code, text = tool("apply", want)
    tops, gone, changed = compare(before, home_list())
    note("3 second run changes nothing", "passed" if code == 0 and not (tops or gone or changed) else "failed", f"exit {code}, {time.time() - began:.1f} s, new {tops}, gone {gone}, changed {changed}")
    return want, program, there


def use_it(want, program):
    step("2: start, open, save, close, start again")
    ok, detail, process = USE[NAME](program)
    note("2 open, save, close", "passed" if ok else "failed", detail)
    stop(program, process)
    ok, detail, process = USE[NAME](program, again=True, tag="-again")
    note("2 start again, still there", "passed" if ok else "failed", detail)
    stop(program, process)
    code, text = tool("plan", want)
    note("3 use of the program is no drift", "passed" if code == 0 else "look", text.replace("\n", " / "))


def drift(want, program):
    step("3: changes by hand")
    dll = "HKCU\\Software\\Wine\\DllOverrides"
    program.run("reg", "add", dll, "/v", "winemenubuilder.exe", "/d", "native", "/f")
    program.settle()
    code, text = tool("plan", want)
    seen = code == 2 and "winemenubuilder" in text
    code, _ = tool("apply", want)
    note("3 a DLL setting changed by hand", "passed" if seen and code == 0 else "failed", f"seen={seen}, set back={code == 0}")

    file = program.space / "drive_c" / program.want["folder"] / program.want["start"]
    file.unlink()
    code, text = tool("plan", want)
    seen = code == 2 and "missing" in text
    code, _ = tool("apply", want)
    note("3 a program file deleted by hand", "passed" if seen and code == 0 and file.exists() else "failed", f"seen={seen}, repaired={code == 0 and file.exists()}")

    other = describe(NAME, runner=f"{RUNNER}-other")
    moved = state.Program(other)
    if not moved.folder.exists():
        archive = state.fetch(moved.runner["url"], moved.runner["sha256"])
        moved.folder.mkdir(parents=True)
        subprocess.run(["tar", "-xf", archive, "-C", moved.folder, "--strip-components=1"], check=True)
    code = moved.run("wineboot", "-u")
    moved.settle()
    code, text = tool("plan", want)
    seen = code == 2 and "runner" in text
    code, _ = tool("apply", want)
    note("3 the runner changed by hand", "passed" if seen and code == 0 else "failed", f"seen={seen}, back={code == 0}; {text.splitlines()[0]}")
    ok, detail, process = USE[NAME](program, again=True, tag="-after-runner")
    note("3 the program after the runner went back", "passed" if ok else "failed", detail)
    stop(program, process)


def update():
    if "older" not in PROGRAMS[NAME]:
        return note("3 the program is newer than wanted", "not tried", "no older version is described")
    step("3: the program was updated from inside")
    old = describe(f"{NAME}-old", older=True)
    program = state.Program(old)
    code, text = tool("apply", old)
    installer = state.installer(PROGRAMS[NAME]["installer"])
    given = program.run(*program.install_command(installer))
    program.settle()
    code, text = tool("plan", old)
    note("3 the program is newer than wanted", "passed" if code == 2 and "install" in text else "failed", f"newer installer exit {given}; {text.splitlines()[0]}")
    code, text = tool("apply", old)
    note("3 back to the wanted older version", "passed" if code == 0 else "failed", text.splitlines()[-1])
    tool("undo", old)


def failures(program):
    step("1: a broken installer, a cancelled one, a killed one")
    good = state.installer(PROGRAMS[NAME]["installer"])
    broken = OUT / f"broken{good.suffix}"
    data = good.read_bytes()
    broken.write_bytes(data[: len(data) // 2])
    bad = state.Program(describe(f"{NAME}-bad", registry=False))
    bad.space.mkdir(parents=True)
    bad.run("wineboot", "-u")
    bad.settle()

    def look():
        bad.settle()
        have = bad.read()
        there = (bad.space / "drive_c" / bad.want["folder"] / bad.want["start"]).exists()
        return f"listed version {have.get('version')}, program file there={there}"

    args = [str(broken), "/S"] if broken.suffix == ".exe" else ["msiexec", "/i", dos(broken), "/qn"]
    if NAME == "fastrawviewer":
        args = [str(broken), *PROGRAMS[NAME]["installer"]["args"]]
    process = launch(bad, *args[1:], exe=args[0])
    code = ended(process, 60)
    shot("broken")
    print("windows:", windows())
    waits = code is None
    if waits:
        for ident, _ in windows():
            focus(ident)
            key("Return")
        code = ended(process, 20)
    note("1 broken installer", "passed" if code else "failed", f"exit code {code}{', but only after a click on: ' + str([t for _, t in windows()]) if waits else ''}; {look()}")
    stop(bad, process)

    process = launch(bad, *(["/i", dos(good)] if good.suffix == ".msi" else []), exe="msiexec" if good.suffix == ".msi" else good)
    ident, title, _ = wait_window(r"setup|install|JPEGView|RODE|language", 60)
    time.sleep(2)
    shot("cancel-1")
    print("windows:", windows())
    code = None
    for attempt in range(4):
        open_now = windows()
        if not open_now:
            break
        focus(open_now[-1][0])
        key("Escape")
        time.sleep(1.5)
        shot(f"cancel-{attempt + 2}")
        if len(windows()) > len(open_now) or attempt:
            focus(windows()[-1][0]) if windows() else None
            key("alt+y")
        code = ended(process, 5)
        if code is not None:
            break
    code = ended(process, 10)
    note("1 cancelled installer", "passed" if code else "failed", f"window '{title}', exit code {code}; {look()}")
    stop(bad, process)

    process = launch(bad, *(["/i", dos(good), "/qn"] if good.suffix == ".msi" else PROGRAMS[NAME]["installer"]["args"]), exe="msiexec" if good.suffix == ".msi" else good)
    folder = bad.space / "drive_c" / bad.want["folder"]
    began = time.time()
    while time.time() - began < 60 and process.poll() is None and not (folder.exists() and any(folder.rglob("*"))):
        time.sleep(0.05)
    server = "files/bin/wineserver" if bad.runner["name"] == "proton" else "bin/wineserver"
    subprocess.run([bad.folder / server, "-k"], env=bad.env(), capture_output=True)
    code = ended(process, 30)
    count = sum(1 for p in folder.rglob("*") if p.is_file()) if folder.exists() else 0
    note("1 installer killed half-way", "passed" if code else "failed", f"exit code {code}, {count} files; {look()}; plan says {bad.plan()}")
    stop(bad, process)
    tool("undo", OUT / f"wanted-{NAME}-bad.json")


def own_space(program):
    step("5: what the program can see")
    canary = HOME / "Documents/canary.txt"
    canary.parent.mkdir(exist_ok=True)
    canary.write_text("canary-7731\n")
    print(sh(f"ls -l '{program.space}/dosdevices' '{program.space}'/drive_c/users/*/"))
    links = [str(p) for p in (program.space / "drive_c/users").rglob("*") if p.is_symlink() and str(HOME) in str(p.resolve()) and str(ROOT) not in str(p.resolve())]
    _, text = console(program, "cmd", "/c", "type", dos(canary))
    note("5 the home folder through Z:", "look", f"readable={'canary-7731' in text}, folders of the space that lead into the home: {len(links)}")
    z = program.space / "dosdevices/z:"
    if z.is_symlink():
        target = os.readlink(z)
        z.unlink()
        _, text = console(program, "cmd", "/c", "type", dos(canary))
        _, other = console(program, "cmd", "/c", "type", "\\\\?\\unix" + str(canary).replace("/", "\\"))
        note("5 without Z:", "look", f"readable through Z:={'canary-7731' in text}, through the unix path={'canary-7731' in other}, Z: came back={z.is_symlink()}")
        if not z.is_symlink():
            z.symlink_to(target)
    program.settle()

    box = ["bwrap", "--ro-bind", "/usr", "/usr", "--symlink", "usr/bin", "/bin", "--symlink", "usr/lib", "/lib",
           "--symlink", "usr/lib64", "/lib64", "--symlink", "usr/sbin", "/sbin", "--ro-bind", "/etc", "/etc",
           "--ro-bind", "/sys", "/sys", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp",
           "--ro-bind", "/tmp/.X11-unix", "/tmp/.X11-unix", "--tmpfs", str(HOME), "--ro-bind", str(program.folder), str(program.folder),
           "--bind", str(program.space), str(program.space), "--bind", str(FILES), str(FILES),
           "--unshare-pid", "--unshare-net", "--die-with-parent"]
    if RUNNER == "proton":
        box += ["--bind", str(HOME / ".local/share/umu"), str(HOME / ".local/share/umu"), "--ro-bind", os.environ["TOOLS"], os.environ["TOOLS"]]
    first = "umu-run" if RUNNER == "proton" else "wine"
    done = subprocess.run([*box, first, "cmd", "/c", "type", dos(canary)], env=program.env(), capture_output=True, timeout=180)
    hidden = b"canary-7731" not in done.stdout
    alive = subprocess.run([*box, first, "cmd", "/c", "echo", "alive-7731"], env=program.env(), capture_output=True, timeout=180)
    works = b"alive-7731" in alive.stdout
    if not works:
        print(alive.stderr.decode("utf-8", "replace")[-3000:])
    exe = program.space / "drive_c" / program.want["folder"] / program.want["start"]
    log = open(OUT / "programs.log", "a")
    process = subprocess.Popen([*box, first, str(exe)], env=program.env(), stdout=log, stderr=log, start_new_session=True)
    ident, title, seconds = wait_window(".", 60)
    time.sleep(2)
    shot("in-a-box")
    note("5 in a bubblewrap box without the home and the network", "passed" if works and hidden and ident else "failed", f"runs={works}, home hidden={hidden}, window '{title}' after {seconds:.0f} s")
    close(ident, process, "box")
    if process.poll() is None:
        os.killpg(process.pid, signal.SIGKILL)
    time.sleep(2)


def settings(program):
    step("6: the settings that Endstate saves on Windows")
    fresh_want = describe(f"{NAME}-fresh")
    code, _ = tool("apply", fresh_want)
    fresh = state.Program(fresh_want)
    users = [p.name for p in (fresh.space / "drive_c/users").iterdir() if p.name != "Public"]
    roaming = fresh.space / "drive_c/users" / users[0] / "AppData/Roaming"
    print("users:", users)
    print(sh(f"cd '{program.space}/drive_c/users' && find . -newer '{program.receipt}' -type f | grep -v Temp | head -60"))
    if NAME == "notepad-plus-plus":
        # The program writes the language of the open file into session.xml, so the answer can be read from outside.
        (roaming / "Notepad++/userDefineLangs").mkdir(parents=True, exist_ok=True)
        (roaming / "Notepad++/userDefineLangs/invented.xml").write_text(LANGUAGE)
        file = FILES / "words.invented"
        file.write_text("one two\n")
        process = launch(fresh, dos(file))
        ident, title, _ = wait_window(r"words\.invented.*Notepad\+\+")
        time.sleep(3)
        shot("settings")
        close(ident, process, "settings")
        text = (roaming / "Notepad++/session.xml").read_text() if (roaming / "Notepad++/session.xml").exists() else ""
        got = re.findall(r'lang="([^"]*)"', text)
        note("6 a saved language (userDefineLangs) is read", "passed" if any("Invented" in g for g in got) else "failed", f"%APPDATA% is drive_c/users/{users[0]}/AppData/Roaming, language of the open file: {got}")
        stop(fresh, process)
    elif NAME == "jpegview":
        (roaming / "JPEGView").mkdir(parents=True, exist_ok=True)
        (roaming / "JPEGView/JPEGView.ini").write_text("[JPEGView]\nShowFullScreen=false\nDefaultWindowRect=60 60 560 460\n")
        process = launch(fresh, dos(FILES / "photo.jpg"))
        ident, title, _ = wait_window(r"photo\.jpg|JPEGView")
        time.sleep(3)
        shot("settings")
        place = sh(["xdotool", "getwindowgeometry", ident]).replace("\n", " ") if ident else ""
        close(ident, process, "settings")
        note("6 a saved JPEGView.ini is read", "passed" if re.search(r"Geometry: (4\d\d|50\d)x(3\d\d|40\d)", place) else "failed", f"%APPDATA% is drive_c/users/{users[0]}/AppData/Roaming, asked for a window of 500x400, {place}")
    elif NAME == "foobar2000":
        saved = [p for p in program.space.rglob("playlists-v*") if p.is_dir()]
        target = fresh.space / saved[0].relative_to(program.space)
        shutil.copytree(saved[0], target, dirs_exist_ok=True)
        ok, detail, process = use_foobar(fresh, again=True, tag="-settings")
        note("6 saved playlists are read", "passed" if ok else "failed", f"{saved[0].relative_to(program.space)}: {detail}")
        stop(fresh, process)
    elif NAME == "fastrawviewer":
        scripts = program.space / "drive_c" / program.want["folder"] / "scripts"
        for file in sorted(scripts.glob("*")):
            print("script:", file.name)
            data = file.read_bytes()
            text = data.decode("utf-16" if data[:2] == b"\xff\xfe" else "latin-1")
            if file.suffix == ".reg":
                print("\n".join("    " + line for line in text.splitlines() if line.startswith(("[", '"')))[:600])
        kept = {k: v for k, v in state.registry(program.space, "user.reg").items() if k.startswith("software\\libraw llc")}
        for name, values in kept.items():
            print("key:", name, len(values), "values:", ", ".join(sorted(values))[:700])
        note("6 the settings are in the registry of the space", "passed" if kept else "failed", f"{len(kept)} keys below HKCU\\Software\\LibRaw LLC, {sum(map(len, kept.values()))} values")
    else:
        note("6 where the program keeps its settings", "look", str(program.found()[1][:12]))
    stop(fresh)
    tool("undo", fresh_want)


LANGUAGE = """<NotepadPlus>
    <UserLang name="Invented" ext="invented" udlVersion="2.1">
        <Settings>
            <Global caseIgnored="no" allowFoldOfComments="no" foldCompact="no" forcePureLC="0" decimalSeparator="0" />
            <Prefix Keywords1="no" />
        </Settings>
        <KeywordLists>
            <Keywords name="Keywords1">one two</Keywords>
        </KeywordLists>
        <Styles />
    </UserLang>
</NotepadPlus>
"""


def costs(program):
    step("8: size")
    for name, path in (("runner", program.folder), ("space", program.space), ("runtime of umu", HOME / ".local/share/umu")):
        if path.exists():
            looks, disk = size(path)
            note(f"8 size of the {name}", "look", f"{disk} MB on disk, {looks} MB in files")


def undo(want, program, before):
    step("4: undo")
    code, _ = tool("undo", want)
    left = compare(before, home_list(), ignore=(".local/share/windows-programs/runners", ".local/share/windows-programs/downloads", ".local/share/umu"))
    processes = sh("ps -eo pid,args | grep -iE 'wine|\\.exe|proton|pressure|umu' | grep -vE 'grep|trial.py'")
    tmp = sh("ls -d /tmp/.wine* /tmp/*umu* /tmp/*proton* 2>/dev/null")
    note("4 undo", "passed" if code == 0 and not processes else "failed", f"new in the home {left[0]}, gone {left[1]}, changed {left[2]}, processes '{processes}', in /tmp '{tmp}'")
    print("new files, one by one:")
    print(sh(f"cd '{HOME}' && find . -type f -newer '{OUT}/wanted-{NAME}.json' -not -path './.local/share/windows-programs/runners/*' -not -path './.local/share/umu/*' | head -60"))
    print(sh("ls -lR /tmp/kept 2>/dev/null | head -40"))


def main():
    print("windows at the start:", windows())
    shutil.rmtree("/tmp/kept", ignore_errors=True)
    before = home_list()
    want, program, there = install_and_state()
    if not there and (hits := list((program.space / "drive_c").rglob(program.want["start"]))):
        PROGRAMS[NAME]["folder"] = str(hits[0].parent.relative_to(program.space / "drive_c"))
        note("1 the folder is another one", "look", repr(PROGRAMS[NAME]["folder"]))
        tool("undo", want)
        want, program, there = install_and_state()
    if not there:
        print("on the drive:", *sorted({ascii("/".join(f.split("/")[:4])) for f in program.everything() if not f.startswith("windows/")}), sep="\n  ")
        print(sh(f"tail -c 6000 '{OUT}/programs.log'"))
        note("the rest", "not tried", "the program is not there")
        return
    parts = [lambda: use_it(want, program), lambda: costs(program), lambda: own_space(program), lambda: settings(program),
             lambda: drift(want, program), update, lambda: failures(program), lambda: undo(want, program, before)]
    for part in parts:
        try:
            part()
        except Exception as problem:
            traceback.print_exc()
            shot(f"problem-{len(RESULTS)}")
            note("a step stopped", "failed", repr(problem)[:300])
            stop(program)


if __name__ == "__main__":
    main()
    print("\n" + "\n".join(RESULTS))
