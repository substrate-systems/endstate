#!/usr/bin/env python3
"""Show what the first start of LibreOffice on Windows does with files that are there already.

It puts the invented files of the row "libreoffice" at the place of a restore,
%APPDATA%\\LibreOffice\\4\\user, starts the app, asks it what it knows, ends it, and
compares the files. Four rounds, each with a new profile:

    before   the files are there before the first start, without a window
    window   the same, with a window
    after    the app was started and ended once, and then the files came
    sign     the files are there before the first start, with a registrymodifications.xcu
             of a started profile

    first_start.py --work DIR     write DIR/result.json and DIR/result.md

Run it on a machine that exists for the test alone. It stops when a profile is there.
"""

import argparse
import hashlib
import json
import os
import shutil
import subprocess
import sys
import time
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent))
import check  # noqa: E402  pylint: disable=wrong-import-position

INSTALLED = Path(os.environ.get("ProgramFiles", r"C:\Program Files")) / "LibreOffice"
PROGRAM = INSTALLED / "program"
PRESETS = INSTALLED / "presets"
PROFILE = Path(os.environ.get("APPDATA", "")) / "LibreOffice"
USER = PROFILE / "4" / "user"
OPTIONS = USER / "registrymodifications.xcu"
IN_ROW = "config/libreoffice/4/user/"
SIGN = "ooSetupInstCompleted"
ARGS = ["--writer", "--norestore", "--nologo",
        "--accept=socket,host=127.0.0.1,port=2002;urp;"]


def digest(data):
    return hashlib.sha256(data).hexdigest()


def runs():
    found = check.output(["tasklist", "/FI", "IMAGENAME eq soffice.bin", "/NH"])
    return "soffice.bin" in found


def wait(what, test, seconds):
    end = time.time() + seconds
    while time.time() < end:
        if test():
            return
        time.sleep(1)
    sys.exit(f"{what}: not within {seconds} seconds")


def start_and_ask(window):
    """Start the app, ask it what it knows, and end it as a person does."""
    command = [str(PROGRAM / "soffice.exe"), *([] if window else ["--headless"]), *ARGS]
    check.say("+ " + " ".join(command))
    with subprocess.Popen(command) as app:
        wait("the start", runs, 120)
        python = str(PROGRAM / "python.exe")
        answers = check.output([python, str(HERE.parent / "ask" / "libreoffice.py")], timeout=180)
        check.say(answers)
        ended = check.output([python, str(HERE / "end.py")], timeout=60)
        check.say(ended)
        wait("the end", lambda: not runs(), 60)
        app.wait(timeout=60)
    # An app without the invented files has less to say. end.py writes this line only after it
    # has reached the app, so it counts as the answer in each round.
    if not any(line.startswith("end: ") for line in ended.splitlines()):
        sys.exit("LibreOffice gave no answers")
    return [line for line in answers.splitlines() if line.strip()]


def place(row, work):
    """Put the files of the row at their places. Give {name: bytes}."""
    roots = {"home": work / "home", "config": work, "data": work}
    put = {}
    for found, source in check.every_file(row):
        name = Path(found).as_posix()
        if not name.startswith(IN_ROW):
            sys.exit(f"{name} has no place on Windows")
        name = name[len(IN_ROW):]
        target = USER / name
        target.parent.mkdir(parents=True, exist_ok=True)
        put[name] = check.content(source, roots)
        target.write_bytes(put[name])
    return put


def compare(put):
    """What became of each file."""
    found = {}
    for name, data in sorted(put.items()):
        path = USER / name
        preset = PRESETS / name
        if not path.is_file():
            found[name] = "gone"
        elif path.read_bytes() == data:
            found[name] = "kept"
        elif preset.is_file() and digest(path.read_bytes()) == digest(preset.read_bytes()):
            found[name] = "replaced by the file in presets"
        else:
            kept = "still there" if check.keeps_mark(path, "invented") else "lost"
            found[name] = f"written again, the invented content is {kept}"
    return found


def sign():
    if not OPTIONS.is_file():
        return "no registrymodifications.xcu"
    text = OPTIONS.read_text(encoding="utf-8", errors="replace")
    for line in text.splitlines():
        if SIGN in line:
            return line.strip()
    return f"no {SIGN}"


def round_of(name, row, work):
    check.say(f"== {name}")
    if PROFILE.exists():
        sys.exit("a profile is there already")
    if name == "after":
        start_and_ask(window=False)
    if name == "sign":
        USER.mkdir(parents=True)
        shutil.copyfile(work / "after" / "4" / "user" / OPTIONS.name, OPTIONS)
    before = sign()
    put = place(row, work)
    answers = start_and_ask(window=name == "window")
    result = {"sign_before": before, "sign_after": sign(), "files": compare(put),
              "answers": answers}
    # The next round needs a new profile, and this one is the evidence.
    shutil.move(str(PROFILE), str(work / name))
    for file, what in result["files"].items():
        check.say(f"{name:8} {what:45} {file}")
    check.say(f"{name:8} sign before: {result['sign_before']}")
    check.say(f"{name:8} sign after:  {result['sign_after']}")
    return result


def table(version, rounds):
    names = list(rounds)
    lines = [f"LibreOffice {version} on Windows: files that were there before the app started",
             "", "| File | " + " | ".join(names) + " |", "|---|" + "---|" * len(names)]
    for file in next(iter(rounds.values()))["files"]:
        lines.append(f"| `{file}` | "
                     + " | ".join(rounds[name]["files"][file] for name in names) + " |")
    lines.append("| the sign before the start | " + " | ".join(
        "yes" if SIGN in r["sign_before"] and "true" in r["sign_before"] else "no"
        for r in rounds.values()) + " |")
    return "\n".join(lines) + "\n"


def main():
    parser = argparse.ArgumentParser(description=__doc__,
                                     formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--work", required=True, type=Path)
    work = parser.parse_args().work.resolve()
    if sys.platform != "win32":
        sys.exit("this check needs Windows")
    if not (PROGRAM / "soffice.exe").is_file():
        sys.exit("LibreOffice is not installed")
    work.mkdir(parents=True)
    row = {"id": "libreoffice"}
    version = check.output([str(PROGRAM / "soffice.com"), "--version"]).strip()
    check.say(version)
    # The question for the version must not leave a profile behind.
    if PROFILE.exists():
        shutil.move(str(PROFILE), str(work / "version"))
    presets = sorted(str(p.relative_to(PRESETS)) for p in PRESETS.rglob("*") if p.is_file())
    check.say(f"{len(presets)} files in presets: " + ", ".join(presets[:40]))
    rounds = {name: round_of(name, row, work) for name in ("before", "window", "after", "sign")}
    (work / "result.json").write_text(
        json.dumps({"version": version, "presets": presets, "rounds": rounds}, indent=1),
        encoding="utf-8")
    result = table(version.removeprefix("LibreOffice ").split(" ")[0], rounds)
    (work / "result.md").write_text(result, encoding="utf-8")
    check.say(result)


if __name__ == "__main__":
    main()
