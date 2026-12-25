#!/usr/bin/env python3
"""Start real apps on Linux and show whether they read a settings file.

A settings file can lie at the right place and have no effect. This check puts invented
files at the places that an app's own documentation or source names, starts the app on a
virtual screen, ends it, and says for each file what happened to it.

Each app is one row in apps.toml. Its files lie in files/<id>/ under one of three roots:

    config/   the configuration directory of the app
    data/     the data directory of the app
    home/     the home folder

For a Flatpak, config/ and data/ are the folders below ~/.var/app/<app>/. For a Nix
package they are ~/.config and ~/.local/share. A folder with a name that ends in ".d" is
packed as a ZIP file without that ending. @HOME@, @CONFIG@ and @DATA@ in a text file
become the paths of the run.

Every app runs twice, each time with an empty home folder:

    before    the files are there before the app starts for the first time
    after     the app has started once without them, then they are put there

The files that this start without them makes in the same folders are the app's "own files".
An app can replace a file that it makes itself, so an invented name does not show that it
keeps a file of such a name. Put a file with this name into the row for that.

Evidence:

    opened    inotify saw the file opened and its bytes read. Always recorded
    title     a window title has the text
    log       the output of the app, or a log file of the row, has the text
    ends      the app ended by itself after the keys of the row
    ask       a command prints the text, after the app has ended
    ask_running  the same, while the app runs

A file that an app reads only when a person chooses it gets "offered" when the app looked
into its folder. The row names the source that shows the rest.

This program changes only folders that it makes below --work. Run it on a machine that
exists for the test alone: it installs packages and takes the keyboard of its screen.

    check.py matrix [ID,ID]          print the rows as JSON for a job matrix
    check.py packages ID             print the distribution packages that a row needs
    check.py install ID              install the app of a row
    check.py control --work DIR      check this program with an invented app
    check.py run ID --work DIR       run one row and write DIR/result.json and DIR/result.md
    check.py table DIR               print one table from all result.json files below DIR
"""

import argparse
import hashlib
import json
import os
import re
import shlex
import shutil
import signal
import subprocess
import sys
import threading
import time
import tomllib
import zipfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[2]
TAG = "APPS_READ_ROUND"
HELPERS = {"bwrap", "xdg-dbus-proxy", "flatpak"}
BASE_PACKAGES = ["xvfb", "openbox", "xdotool", "wmctrl", "inotify-tools", "imagemagick",
                 "dbus-x11", "sqlite3"]


def say(text):
    print(text, flush=True)


def rows():
    with open(HERE / "apps.toml", "rb") as handle:
        found = tomllib.load(handle)["app"]
    seen = set()
    for row in found:
        if row["id"] in seen:
            sys.exit(f"two rows for {row['id']}")
        seen.add(row["id"])
        kind, _, name = row["source"].partition(":")
        if kind not in ("flatpak", "nix", "nix-unfree") or not name:
            sys.exit(f"{row['id']}: unknown source {row['source']}")
        if not (HERE / "files" / row["id"]).is_dir():
            sys.exit(f"{row['id']}: no folder with files")
        names = {name for name, _ in settings_files(row)}
        for item in row.get("see", []):
            if item["file"] not in names:
                sys.exit(f"{row['id']}: no file {item['file']}")
    return found


def row_of(name):
    for row in rows():
        if row["id"] == name:
            return row
    sys.exit(f"no row {name}")


def zipped(name):
    """Whether a folder stands for one packed file. A hidden folder such as .emacs.d does not."""
    return name.endswith(".d") and not name.startswith(".")


def every_file(row):
    """Give (name, path) for each file of a row. A ".d" folder counts as one file."""
    top = HERE / "files" / row["id"]
    found = []
    for path in sorted(top.rglob("*")):
        inside = path.relative_to(top)
        if any(zipped(part) for part in inside.parts[:-1]):
            continue
        if path.is_dir() and zipped(path.name):
            found.append((str(inside)[:-2], path))
        elif path.is_file():
            found.append((str(inside), path))
    return found


def settings_files(row):
    """The files that the check is about, without the ones that only help the app start."""
    help_only = {*row.get("support", []), *row.get("beside", [])}
    return [(name, path) for name, path in every_file(row) if name not in help_only]


# --- the app ---------------------------------------------------------------


class App:
    def __init__(self, row):
        self.row = row
        self.kind, _, self.name = row["source"].partition(":")

    def command(self):
        if self.kind == "flatpak":
            return ["flatpak", "run", self.name]
        if self.kind == "control":
            return [self.name]
        return [str(Path.home() / "apps-read" / self.row["id"] / "bin" / self.row["command"])]

    def roots(self, home):
        if self.kind == "flatpak":
            own = home / ".var/app" / self.name
            return {"config": own / "config", "data": own / "data", "home": home}
        return {"config": home / ".config", "data": home / ".local/share", "home": home}

    def install(self):
        if self.kind == "flatpak":
            remote = "https://dl.flathub.org/repo/flathub.flatpakrepo"
            call(["sudo", "flatpak", "remote-add", "--system", "--if-not-exists", "flathub", remote])
            for attempt in range(3):
                if call(["sudo", "flatpak", "install", "--system", "-y", "--noninteractive",
                         "flathub", self.name], check=False) == 0:
                    return
                time.sleep(20 * (attempt + 1))
            sys.exit(f"{self.name} did not install")
        pin = json.loads((REPO / "go-engine/internal/releaseinputs/nix-inputs.json").read_text())
        flags = []
        env = dict(os.environ)
        if self.kind == "nix-unfree":
            env["NIXPKGS_ALLOW_UNFREE"] = "1"
            flags = ["--impure"]
        out = Path.home() / "apps-read" / self.row["id"]
        out.parent.mkdir(exist_ok=True)
        call(["nix", "build", *flags, "--out-link", str(out),
              f"{pin['nixpkgs']['flakeRef']}#{self.name}"], env=env)

    def version(self):
        if self.kind == "flatpak":
            text = output(["flatpak", "info", "--system", self.name])
            found = dict(re.findall(r"^\s*(Version|Commit): (.+)$", text, re.M))
            return f"{found.get('Version', 'no version')} ({self.name} from Flathub, commit " \
                   f"{found.get('Commit', 'unknown')[:12]})"
        if self.kind == "control":
            return "1"
        link = Path.home() / "apps-read" / self.row["id"]
        return f"{link.resolve().name.partition('-')[2]} (nixpkgs pin)"


def call(command, check=True, **more):
    say("+ " + shlex.join(command))
    done = subprocess.run(command, **more)
    if check and done.returncode:
        sys.exit(f"{command[0]} ended with {done.returncode}")
    return done.returncode


def output(command, timeout=30, **more):
    try:
        return subprocess.run(command, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                              timeout=timeout, **more).stdout.decode("utf-8", "replace")
    except (subprocess.TimeoutExpired, OSError) as error:
        return f"[{error}]"


# --- the files ---------------------------------------------------------------


def content(path, roots, windows_lines=False):
    """The bytes that a file of the row has in this round."""
    if path.is_dir():
        # The same bytes every time: a fixed date, and the order of the names.
        target = roots["home"].parent / "packed.zip"
        with zipfile.ZipFile(target, "w", zipfile.ZIP_DEFLATED) as pack:
            for part in sorted(path.rglob("*"), key=lambda p: (p.name != "mimetype", str(p))):
                if part.is_file():
                    info = zipfile.ZipInfo(str(part.relative_to(path)), (2026, 1, 1, 0, 0, 0))
                    info.compress_type = (zipfile.ZIP_STORED if part.name == "mimetype"
                                          else zipfile.ZIP_DEFLATED)
                    pack.writestr(info, part.read_bytes())
        data = target.read_bytes()
        target.unlink()
        return data
    data = path.read_bytes()
    for name in ("home", "config", "data"):
        data = data.replace(b"@" + name.upper().encode() + b"@", str(roots[name]).encode())
    if windows_lines:
        data = data.replace(b"\r\n", b"\n").replace(b"\n", b"\r\n")
    return data


def place(row, roots, support_only=False):
    """Put the files at their places, as a restore does. Give {name: (path, bytes)}."""
    put = {}
    for name, source in every_file(row):
        if support_only and name not in row.get("support", []):
            continue
        root, _, rest = name.partition("/")
        target = roots[root] / rest
        target.parent.mkdir(parents=True, exist_ok=True)
        about = name not in row.get("support", [])
        data = content(source, roots, about and row.get("windows_lines", False))
        if target.exists():
            target.unlink()
        target.write_bytes(data)
        put[name] = (target, data)
    return put


def own_files(row, roots):
    """The files in the folders of the row, and below them, that this check did not put there.

    After a start without the files of the row, the app has made them.
    """
    found = set()
    for folder in {name.rpartition("/")[0] for name, _ in settings_files(row)}:
        root, _, rest = folder.partition("/")
        for path in (roots[root] / rest).rglob("*"):
            if path.is_symlink() or not path.is_dir():
                found.add(f"{root}/{path.relative_to(roots[root])}")
    return sorted(found - set(row.get("support", [])))


def keeps_mark(path, mark):
    """Whether a file still holds the invented content, also inside a ZIP file."""
    mark = mark.lower().encode()
    if zipfile.is_zipfile(path):
        with zipfile.ZipFile(path) as pack:
            return any(mark in pack.read(name).lower() for name in pack.namelist())
    return mark in path.read_bytes().lower()


class Watch:
    """What happens to the files, seen from outside of the app."""

    def __init__(self, folders, log):
        self.log = log
        self.handle = open(log, "wb")
        self.run = subprocess.Popen(
            ["inotifywait", "-m", "-q", "--format", "%e|%w%f",
             "-e", "open,access,modify,create,delete,moved_to,moved_from",
             *map(str, sorted(folders))],
            stdout=self.handle, stderr=self.handle)
        time.sleep(1)
        if self.run.poll() is not None:
            sys.exit("inotifywait did not start: " + log.read_text())

    def stop(self):
        time.sleep(0.5)
        self.run.terminate()
        self.run.wait()
        self.handle.close()
        events = []
        for line in self.log.read_text(errors="replace").splitlines():
            what, _, path = line.partition("|")
            events.append((set(what.split(",")), path.rstrip("/")))
        return events


# --- the screen ---------------------------------------------------------------


class Bus:
    """A session bus for one round.

    The bus starts the services that an app asks for, and they get its environment. The
    portal of Flatpak finds the app that asks by XDG_RUNTIME_DIR, and starts more parts
    of it in HOME. So both have to be the ones of the round.
    """

    def __init__(self, env):
        self.run = subprocess.Popen(
            ["dbus-daemon", "--session", "--nofork", "--nopidfile", "--print-address"],
            stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True, env=env)
        self.address = self.run.stdout.readline().strip()
        if not self.address:
            sys.exit("the session bus did not start")

    def stop(self):
        self.run.terminate()
        self.run.wait()


class Titles(threading.Thread):
    """Every window title that is on the screen at any time."""

    def __init__(self, env):
        super().__init__(daemon=True)
        self.env, self.found, self.over = env, [], threading.Event()

    def run(self):
        while not self.over.is_set():
            for title in windows(self.env).values():
                if title and title not in self.found:
                    self.found.append(title)
            self.over.wait(0.5)


def windows(env):
    found = {}
    for line in output(["wmctrl", "-l"], env=env, timeout=10).splitlines():
        part = line.split(None, 3)
        if len(part) >= 3 and part[0].startswith("0x"):
            found[part[0]] = part[3] if len(part) == 4 else ""
    return found


def processes(tag):
    """The processes of this round, without the helpers of the sandbox."""
    found = []
    for folder in Path("/proc").iterdir():
        if not folder.name.isdigit() or int(folder.name) == os.getpid():
            continue
        try:
            if f"{TAG}={tag}".encode() not in (folder / "environ").read_bytes().split(b"\0"):
                continue
            state = (folder / "stat").read_text().rpartition(")")[2].split()[0]
            if state != "Z" and (folder / "comm").read_text().strip() not in HELPERS:
                found.append(int(folder.name))
        except (OSError, IndexError):
            continue
    return found


def gone(tag, seconds, env):
    """Whether the app has no process and no window any more."""
    until = time.monotonic() + seconds
    while time.monotonic() < until:
        if not processes(tag) and not windows(env):
            return True
        time.sleep(0.5)
    return False


def end(tag, env):
    """Close the app as a person does, and force it only when that has no effect."""
    if gone(tag, 0.1, env):
        return "had ended"
    for _ in range(2):
        for number in windows(env):
            output(["wmctrl", "-i", "-c", number], env=env, timeout=10)
        if gone(tag, 15, env):
            return "closed its windows"
    for name, number, seconds in (("asked to end", signal.SIGTERM, 10), ("stopped", signal.SIGKILL, 5)):
        for pid in processes(tag):
            try:
                os.kill(pid, number)
            except OSError:
                pass
        if gone(tag, seconds, env):
            return name
    return "still runs"


class Start:
    """One start of the app, up to its end."""

    def __init__(self, app, home, env, tag, folder, full):
        self.app, self.row, self.folder = app, app.row, folder
        more = {name: value.replace("@HOME@", str(home))
                for name, value in app.row.get("env", {}).items()}
        self.env = {**env, **more, TAG: tag}
        self.home, self.tag, self.full = home, tag, full
        self.started, self.by_itself, self.how, self.titles = False, False, "", []
        self.answers = {}

    def shell(self, command):
        env = dict(self.env)
        env.pop(TAG)
        roots = self.app.roots(self.home)
        env.update(APP=shlex.join(self.app.command()), CONFIG=str(roots["config"]),
                   DATA=str(roots["data"]), HERE=str(HERE))
        return output(["bash", "-c", command], env=env, timeout=120, cwd=self.home)

    def shot(self, name):
        output(["import", "-window", "root", str(self.folder / f"{name}.png")],
               env=self.env, timeout=30)

    def go(self):
        roots = self.app.roots(self.home)
        args = [part.replace("@HOME@", str(roots["home"])) for part in
                shlex.split(self.row.get("args", ""))]
        opens = self.row.get("opens", False)
        if not self.full and opens:
            self.shell(self.row["first"])
        log = open(self.folder / "output.txt", "wb")
        run = subprocess.Popen([*self.app.command(), *args], stdout=log, stderr=log,
                               stdin=subprocess.DEVNULL, env=self.env, cwd=self.home,
                               start_new_session=True)
        if not self.row.get("window", True):
            try:
                self.started = run.wait(timeout=120) == 0
            except subprocess.TimeoutExpired:
                run.kill()
            self.how = "ran to its end"
        else:
            self.on_screen(run)
        log.close()
        if not self.full and "first" in self.row and not opens:
            self.shell(self.row["first"])
        if self.full:
            for item in self.row.get("see", []):
                if item["how"] == "ask" and item["ask"] not in self.answers:
                    self.answers[item["ask"]] = self.shell(item["ask"])
        return self

    def on_screen(self, run):
        titles = Titles(self.env)
        titles.start()
        wanted = re.compile(self.row.get("title", "."))
        until = time.monotonic() + self.row.get("wait", 180)
        wake = self.row.get("wake")
        ask_again = time.monotonic() + (wake or {}).get("after", 0)
        while time.monotonic() < until and not self.started:
            shown = windows(self.env).values()
            self.started = any(wanted.search(title) for title in shown)
            if not self.started and run.poll() is not None and not processes(self.tag):
                break
            if wake and not self.started and time.monotonic() > ask_again \
                    and any(wake["title"] in title for title in shown):
                self.shot("wake")
                self.steps(wake["keys"])
                ask_again = time.monotonic() + wake["after"]
            time.sleep(1)
        if self.started:
            time.sleep(self.row.get("settle", 15))
            self.shot("started")
            if self.full:
                self.keys(wanted)
                for item in self.row.get("see", []):
                    if item["how"] == "ask_running" and item["ask"] not in self.answers:
                        self.answers[item["ask"]] = self.shell(item["ask"])
                self.shot("used")
        else:
            self.shot("no-window")
        titles.over.set()
        titles.join()
        self.titles = titles.found
        self.how = "ended by itself" if self.by_itself else end(self.tag, self.env)

    def keys(self, wanted):
        steps = self.row.get("keys", [])
        if not steps:
            return
        for number, title in windows(self.env).items():
            if wanted.search(title):
                output(["wmctrl", "-i", "-a", number], env=self.env, timeout=10)
                break
        time.sleep(1)
        self.steps(steps)
        time.sleep(3)
        if any(item["how"] == "ends" for item in self.row.get("see", [])):
            self.by_itself = gone(self.tag, 25, self.env)

    def steps(self, steps):
        for step in steps:
            word, *rest = shlex.split(step)
            if word == "shot":
                self.shot(rest[0])
            else:
                output(["xdotool", word, *rest], env=self.env, timeout=60)
            time.sleep(1)


# --- one round and its verdicts ---------------------------------------------------


def judge(row, put, events, start, logs):
    """Say for each file what happened to it, with the evidence."""
    verdicts = {}
    about = {name for name, _ in settings_files(row)}
    for name, (path, data) in put.items():
        if name not in about:
            continue
        own = [what for what, where in events if where == str(path)]
        reads = any("ACCESS" in what for what in own)
        opened = any("OPEN" in what for what in own)
        listed = any(what >= {"OPEN", "ISDIR"} and where == str(path.parent)
                     for what, where in events)
        proof, missing = [], []
        for item in row.get("see", []):
            if item["file"] != name:
                continue
            text, how = item.get("text", ""), item["how"]
            if how == "title":
                hit = next((title for title in start.titles if text in title), None)
                note = f'window title "{hit}"'
            elif how == "log":
                hit = next((line.strip() for log in logs for line in log.splitlines()
                            if text in line), None)
                note = f'log line "{(hit or "")[:160]}"'
            elif how == "ends":
                hit = start.by_itself
                note = "the app ended by the key that the file sets"
            else:
                hit = next((line.strip() for line in start.answers.get(item["ask"], "").splitlines()
                            if text in line), None)
                note = f'answer "{(hit or "")[:160]}"'
            if hit:
                proof.append(note + (f" ({item['note']})" if "note" in item else ""))
            else:
                missing.append(f"{how} without the text" if text else f"{how}: no")
        if reads:
            proof.append("the app opened it and read its bytes")
        values = path.is_file() and keeps_mark(path, row.get("marks", {}).get(name, "invented"))
        if not values:
            verdict = "overwritten"
        elif proof:
            verdict = "read"
        elif opened:
            verdict = "opened"
        else:
            chosen = row.get("chosen", {}).get(name)
            verdict = "offered" if chosen and listed else "not read"
            if listed:
                proof.append("the app looked into its folder" + (f", {chosen}" if chosen else ""))
        if not path.is_file():
            proof.append("afterwards the file is gone")
        elif path.read_bytes() != data:
            proof.append("afterwards the file " + (
                "has other bytes and keeps the values" if values else "has other content"))
        else:
            proof.append("the file is unchanged")
        verdicts[name] = {
            "verdict": verdict, "proof": proof, "missing": missing,
            "before": hashlib.sha256(data).hexdigest(),
            "after": hashlib.sha256(path.read_bytes()).hexdigest() if path.is_file() else None,
        }
    return verdicts


def one_round(app, name, work, env):
    folder = work / name
    home = folder / "home"
    home.mkdir(parents=True)
    env = dict(env, HOME=str(home))
    bus = Bus(env) if "DISPLAY" in env else None
    if bus:
        env["DBUS_SESSION_BUS_ADDRESS"] = bus.address
    try:
        return start_and_judge(app, name, folder, home, env)
    finally:
        if bus:
            bus.stop()
        shutil.rmtree(home, ignore_errors=True)


def start_and_judge(app, name, folder, home, env):
    roots = app.roots(home)
    own = {}
    if name == "after":
        first = folder / "first-start"
        first.mkdir()
        place(app.row, roots, support_only=True)
        started = Start(app, home, env, f"{app.row['id']}-first", first, False).go()
        say(f"  first start without the files: {'started' if started.started else 'no window'}, "
            f"{started.how}")
        if not started.started:
            return {"started": False, "end": started.how, "titles": started.titles, "files": {}}
        own = {"own files": own_files(app.row, roots)}
    put = place(app.row, roots)
    watch = Watch({path.parent for path, _ in put.values()}, folder / "events.txt")
    start = Start(app, home, env, f"{app.row['id']}-{name}", folder, True).go()
    events = watch.stop()
    logs = [(folder / "output.txt").read_text(errors="replace")]
    for log in app.row.get("logs", []):
        root, _, rest = log.partition("/")
        path = roots[root] / rest
        if path.is_file():
            logs.append(path.read_text(errors="replace"))
            shutil.copy(path, folder / path.name)
    for number, answer in enumerate(start.answers.values()):
        (folder / f"answer-{number}.txt").write_text(answer)
    return {"started": start.started, "end": start.how, "titles": start.titles,
            "files": judge(app.row, put, events, start, logs) if start.started else {}, **own}


def summary(result):
    """One word for one round of one app."""
    if not result["started"]:
        return "did not start"
    states = [file["verdict"] for file in result["files"].values()]
    parts = [f"{states.count(state)} {state}" for state in ("read", "opened", "offered", "overwritten", "not read")
             if state in states]
    return states[0] if len(set(states)) == 1 else ", ".join(parts)


def own_line(result):
    """What the app made itself at its first start. Without that start nothing is known."""
    own = result["rounds"]["after"].get("own files")
    return "not known" if own is None else ", ".join(own) or "none"


def result_line(result):
    rounds = result["rounds"]
    return (f"RESULT {result['id']} {result['version']}: "
            f"files put before the first start: {summary(rounds['before'])}; "
            f"after it: {summary(rounds['after'])}; own files: {own_line(result)}")


def screen(work, env):
    """A virtual screen with a window manager, and a folder for the sockets."""
    runtime = work / "runtime"
    runtime.mkdir(mode=0o700)
    env.update(DISPLAY=":99", XDG_RUNTIME_DIR=str(runtime))
    log = open(work / "screen.txt", "wb")
    server = subprocess.Popen(["Xvfb", ":99", "-screen", "0", "1600x1000x24", "-ac",
                               "+extension", "GLX", "+render", "-noreset"], stdout=log, stderr=log)
    for _ in range(50):
        if Path("/tmp/.X11-unix/X99").exists():
            break
        time.sleep(0.2)
    manager = subprocess.Popen(["openbox", "--sm-disable"], env=env, stdout=log, stderr=log)
    time.sleep(1)
    if server.poll() is not None or manager.poll() is not None:
        sys.exit("the virtual screen did not start: " + (work / "screen.txt").read_text())
    return manager, server


def clean_env():
    """The environment of a new login, without the variables of the machine."""
    env = {name: os.environ[name] for name in ("PATH", "USER", "LOGNAME", "SHELL", "TMPDIR")
           if name in os.environ}
    env["LANG"] = "C.UTF-8"
    return env


def run_row(app, work, with_screen=True):
    if work.exists() and any(work.iterdir()):
        sys.exit(f"{work} is not empty")
    work.mkdir(parents=True, exist_ok=True)
    env = clean_env()
    helpers = screen(work, env) if with_screen else ()
    try:
        result = {"id": app.row["id"], "version": app.version(), "note": app.row.get("note", ""),
                  "rounds": {}}
        for name in ("before", "after"):
            say(f"== {app.row['id']}: {name} the first start")
            result["rounds"][name] = found = one_round(app, name, work, env)
            say(f"  {summary(found)}; end: {found['end']}; titles: {found['titles']}")
            if name == "after":
                say(f"  own files: {own_line(result)}")
            for file, state in found["files"].items():
                say(f"  {state['verdict']:12} {file}: {'; '.join(state['proof']) or 'no evidence'}"
                    + (f" [not seen: {'; '.join(state['missing'])}]" if state["missing"] else ""))
    finally:
        for helper in helpers:
            helper.terminate()
    (work / "result.json").write_text(json.dumps(result, indent=2))
    (work / "result.md").write_text(table([result]))
    say(result_line(result))
    return result


def cell(text):
    return text.replace("|", "\\|").replace("\n", " ")


def table(results):
    lines = ["| App | Version | Files put before the first start | Files put after it |",
             "|---|---|---|---|"]
    for result in results:
        rounds = result["rounds"]
        lines.append(f"| {result['id']} | {cell(result['version'])} | {summary(rounds['before'])} "
                     f"| {summary(rounds['after'])} |")
    for result in results:
        lines += ["", f"### {result['id']}", ""]
        if result["note"]:
            lines += [result["note"], ""]
        lines += [f"Own files at the first start: {own_line(result)}", ""]
        lines += ["| File | Round | Verdict | Evidence | Not seen |", "|---|---|---|---|---|"]
        for name, found in result["rounds"].items():
            if not found["started"]:
                lines.append(f"| | {name} | did not start | titles: {cell(str(found['titles']))} | |")
            for file, state in found["files"].items():
                lines.append(f"| {file} | {name} | {state['verdict']} | {cell('; '.join(state['proof']))} "
                             f"| {cell('; '.join(state['missing']))} |")
    return "\n".join(lines) + "\n"


def control(work):
    """This program has to tell a file that is read from one that is not, and see a change.

    It also has to list the file that the app makes, and not the one that helps it start.
    """
    row = {"id": "control", "source": f"control:{HERE / 'control-app.sh'}", "window": False,
           "support": ["config/control/support.txt"],
           "see": [{"file": "config/control/read.txt", "how": "log", "text": "invented-value"}]}
    result = run_row(App(row), work, with_screen=False)
    files = result["rounds"]["before"]["files"]
    want = {"config/control/read.txt": "read", "config/control/unread.txt": "not read",
            "config/control/replaced.txt": "overwritten", "config/control/kept.txt": "read"}
    found = {name: state["verdict"] for name, state in files.items()}
    if found != want:
        sys.exit(f"the control is wrong\n  want  {want}\n  found {found}")
    want, found = ["config/control/made/own.txt"], result["rounds"]["after"].get("own files")
    if found != want:
        sys.exit(f"the control lists the wrong own files\n  want  {want}\n  found {found}")
    say("the control is right")


def main():
    parser = argparse.ArgumentParser(description=__doc__,
                                     formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("what", choices=["matrix", "packages", "install", "control", "run", "table"])
    parser.add_argument("name", nargs="?", default="")
    parser.add_argument("--work", type=Path)
    given = parser.parse_args()
    if given.what == "matrix":
        only = {name.strip() for name in given.name.split(",") if name.strip()}
        chosen = [row for row in rows() if not only or row["id"] in only]
        if only - {row["id"] for row in chosen}:
            sys.exit(f"no row for {only - {row['id'] for row in chosen}}")
        print(json.dumps([{"id": row["id"], "nix": row["source"].startswith("nix")}
                          for row in chosen]))
    elif given.what == "packages":
        row = row_of(given.name)
        more = ["flatpak"] if row["source"].startswith("flatpak") else []
        print(" ".join(BASE_PACKAGES + more + row.get("packages", [])))
    elif given.what == "install":
        App(row_of(given.name)).install()
    elif given.what == "control":
        control(given.work.resolve())
    elif given.what == "run":
        result = run_row(App(row_of(given.name)), given.work.resolve())
        if not all(found["started"] for found in result["rounds"].values()):
            sys.exit("the app did not start")
    else:
        found = [json.loads(path.read_text()) for path in sorted(Path(given.name).rglob("result.json"))]
        print(table(found))


if __name__ == "__main__":
    main()
