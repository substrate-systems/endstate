#!/usr/bin/env python3
"""Build the same description three times at the same place, and once without a network. What differs?

    thrice.py RUNNER PROGRAM OUT
"""
import os
import shutil
import subprocess
import sys
import time
from pathlib import Path

import trial as t


def picture(program):
    """Every file and link of the space, and the registry as values instead of text."""
    files, values = {}, {}
    for base, folders, names in os.walk(program.space):
        for name in names + [f for f in folders if (Path(base) / f).is_symlink()]:
            path = Path(base) / name
            short = str(path.relative_to(program.space))
            files[short] = "-> " + os.readlink(path) if path.is_symlink() else t.state.sha256(path)
    for hive in ("system.reg", "user.reg", "userdef.reg"):
        for key, entries in t.state.registry(program.space, hive).items():
            for name, value in entries.items():
                values[f"{hive} {key}\\{name}"] = value
    return files, values


def differences(first, second):
    return sorted(k for k in set(first) | set(second) if first.get(k) != second.get(k))


def main():
    want = t.describe(t.NAME)
    program = t.state.Program(want)
    pictures = []
    for number in (1, 2, 3, "without a network"):
        began = time.time()
        command = [sys.executable, t.HERE / "state.py", "apply", want]
        if number == "without a network":
            command = ["bwrap", "--dev-bind", "/", "/", "--unshare-net", *command]
        done = subprocess.run(command, capture_output=True, text=True)
        print(f"build {number}: exit {done.returncode}, {time.time() - began:.0f} s, {(done.stdout + done.stderr).strip().splitlines()[-1:]}")
        if number == "without a network":
            t.note("7 the same description without a network", "passed" if done.returncode == 0 else "failed", (done.stdout + done.stderr).strip()[-200:])
        if (program.space / "system.reg").exists():
            pictures.append(picture(program))
        t.stop(program)
        shutil.rmtree(program.space, ignore_errors=True)
    for number, (files, values) in enumerate(pictures[1:], 2):
        other, texts = differences(pictures[0][0], files), differences(pictures[0][1], values)
        folder = program.want["folder"]
        inside = [f for f in other if f.startswith(f"drive_c/{folder}/")]
        t.note(f"7 build 1 against build {number if number < 4 else 'without a network'}", "passed" if not inside else "look",
               f"{len(files)} files, {len(other)} differ, {len(inside)} of them in the program folder; registry: {len(values)} values, {len(texts)} differ")
        for f in other[:40]:
            print("  file ", f, "" if f in files and f in pictures[0][0] else "(only in one)")
        for v in texts[:40]:
            print("  value", v[:200], "|", str(pictures[0][1].get(v))[:60], "|", str(values.get(v))[:60])


if __name__ == "__main__":
    main()
    print("\n" + "\n".join(t.RESULTS))
