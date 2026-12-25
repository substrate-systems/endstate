#!/usr/bin/env python3
"""How often does the raw viewer open a photo, with which runner and which way of drawing?

    starts.py RUNNER fastrawviewer OUT

The maker ships two registry files for the way of drawing: DirectX 11 (3) and OpenGL (2).
"""
import re
import sys
import time

import raw_viewer
import trial as t

PREFS = "HKCU\\Software\\LibRaw LLC\\FastRawViewer\\Prefs"
WAYS = {"as installed": None, "DirectX 11": 3, "OpenGL": 2}
TIMES = 5


def start(program, file, name, env=None):
    process = t.launch(program, t.dos(file), env=env)
    ident, _, _ = t.wait_window(r"FastRawViewer", 90)
    time.sleep(14)
    names = [title for _, title in t.windows()]
    ident = next((i for i, title in t.windows() if "target" in title), ident)
    crashed = any(re.search("Program Error|Debugger", n) for n in names)
    seen = raw_viewer.colours(t, ident, "seen") if ident and not crashed else 0
    if name:
        t.shot(name)
    if crashed or t.close(ident, process, f"{name or 'start'}-close") is None:
        t.stop(program, process)
    return "crash" if crashed else "photo" if seen > 200 else f"no photo ({seen} colours)"


def module_of_crash(program, file):
    """Which library holds the address of the crash? Only asked when it crashes."""
    log = t.OUT / "programs.log"
    for _ in range(4):
        size = log.stat().st_size
        if start(program, file, None, {"WINEDEBUG": "+loaddll,err+all"}) != "crash":
            continue
        text = log.read_bytes()[size:].decode("utf-8", "replace")
        address = re.search(r"at address (?:0x)?([0-9A-Fa-f]+)", text)
        loaded = [(int(m[2], 16), m[1]) for m in re.finditer(r'Loaded L"([^"]+)" at ([0-9A-Fa-f]+)', text)]
        if not address or not loaded:
            return text[-600:]
        at = int(address[1], 16)
        below = max((x for x in loaded if x[0] <= at), default=(0, "?"))
        return f"address {address[1]} is {at - below[0]:#x} bytes behind the start of {below[1]}"
    return "no crash in four more starts"


def main():
    file = raw_viewer.photo(t)
    for runner in (t.RUNNER, f"{t.RUNNER}-other"):
        want = t.describe(f"starts-{runner}", runner=runner, registry=False)
        code, text = t.tool("apply", want)
        program = t.state.Program(want)
        label = f"{program.runner['name']} {program.runner['version']}"
        if code:
            t.note(f"starts with {label}", "not tried", text[-200:])
            continue
        crashed_with = None
        for way, value in WAYS.items():
            if value:
                program.run("reg", "add", PREFS, "/v", "GraphicsEngine3", "/t", "REG_DWORD", "/d", value, "/f")
                program.run("reg", "add", PREFS, "/v", "GPUProcessing2", "/t", "REG_DWORD", "/d", 0, "/f")
                program.settle()
            results = [start(program, file, f"{runner}-{way.replace(' ', '-')}" if n == 0 else None) for n in range(TIMES)]
            program.settle()
            kept = t.state.registry(program.space, "user.reg").get("software\\libraw llc\\fastrawviewer\\prefs", {}).get("GraphicsEngine3")
            if "crash" in results and crashed_with is None:
                crashed_with = value or int((kept or "0").split(":")[-1], 16)
            t.note(f"2 {TIMES} starts with {label}, {way}", "passed" if results == ["photo"] * TIMES else "failed", f"{results}, GraphicsEngine3 afterwards: {kept}")
        if crashed_with is not None:
            program.run("reg", "add", PREFS, "/v", "GraphicsEngine3", "/t", "REG_DWORD", "/d", crashed_with, "/f")
            program.settle()
            t.note(f"2 the crash with {label}", "look", module_of_crash(program, file))
        t.tool("undo", want)


if __name__ == "__main__":
    main()
    print("\n" + "\n".join(t.RESULTS))
    sys.exit(0)
