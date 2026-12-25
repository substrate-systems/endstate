#!/usr/bin/env python3
"""A photographer's first pass with the raw viewer: a raw file with its JPEG, a rating, rejects, undo.

    photos.py RUNNER fastrawviewer OUT

The raw file is from raw.pixls.us, given to the public domain (CC0). The original must never change.
"""
import subprocess
import sys
import time

import raw_viewer
import trial as t

URL = "https://raw.pixls.us/data/Sony/ILCE-7RM5/7RM5-LosslessCompressedLarge.ARW"
SHA = "c294c388ad9bccbee169f87b9ceb661001515fb039d63f587dcabba76df5636d"
FOLDER = t.HOME / "Pictures/first-pass"


def sums():
    return {str(p.relative_to(FOLDER)): t.state.sha256(p) for p in sorted(FOLDER.rglob("*")) if p.is_file()}


def prepare():
    import shutil
    FOLDER.mkdir(parents=True)
    shutil.copy(t.state.fetch(URL, SHA), FOLDER / "sample.ARW")
    shutil.copy(raw_viewer.photo(t), FOLDER / "zz-other.CR2")
    for tag in ("-JpgFromRaw", "-PreviewImage"):
        data = subprocess.run(["exiftool", "-b", tag, FOLDER / "sample.ARW"], capture_output=True).stdout
        if data:
            break
    (FOLDER / "sample.JPG").write_bytes(data)
    print("JPEG from the raw file:", tag, len(data), t.sh(["identify", str(FOLDER / "sample.JPG")]))


def begin(program, name):
    began = time.time()
    process = t.launch(program, t.dos(FOLDER / "sample.ARW"))
    ident, _, _ = t.wait_window(r"FastRawViewer.*sample", 120)
    seen = 0
    while ident and seen <= 200 and time.time() - began < 90:
        seen = raw_viewer.colours(t, ident, "seen")
        time.sleep(0.5)
    took = time.time() - began
    time.sleep(12)
    t.shot(name)
    print("windows:", t.windows())
    return process, ident, seen, took


def press(ident, keys, name):
    """Press, look, and answer a question with Return. The title of a question is printed."""
    before = {i for i, _ in t.windows()}
    t.focus(ident)
    t.key(keys)
    time.sleep(5)
    t.shot(name)
    asked = [title for i, title in t.windows() if i not in before]
    if asked:
        print(f"after {keys} it asks:", asked)
        t.key("Return")
        time.sleep(4)
        t.shot(f"{name}-answered")
    return asked


def main():
    prepare()
    want = t.describe("first-pass")
    code, text = t.tool("apply", want)
    program = t.state.Program(want)
    if code:
        return t.note("the raw viewer", "not tried", text[-300:])
    start = sums()
    process, ident, seen, took = begin(program, "raw")
    t.note("2 a raw file of 82 MB with its JPEG", "passed" if seen > 200 else "failed", f"picture after {took:.0f} s, {seen} colours in the middle")
    press(ident, "j", "jpeg")
    press(ident, "j", "raw-again")
    press(ident, "ctrl+1", "one-to-one")
    press(ident, "alt+3", "rated")
    now = sums()
    rating = t.sh(["exiftool", "-s3", "-XMP:Rating", str(FOLDER / "sample.xmp")])
    t.note("2 a rating", "passed" if rating == "3" and all(now.get(k) == v for k, v in start.items()) else "failed",
           f"new: {sorted(set(now) - set(start))}, rating read by another tool: {rating!r}, originals unchanged={all(now.get(k) == v for k, v in start.items())}")
    asked = press(ident, "ctrl+shift+Delete", "rejected")
    moved = sums()
    away = {k: v for k, v in moved.items() if "/" in k}
    whole = sorted(away.values()) == sorted(now[k] for k in ("sample.ARW", "sample.JPG", "sample.xmp") if k in now)
    t.note("2 move to the rejects", "passed" if whole and len(away) == 3 else "failed", f"files now: {sorted(moved)}, the same bytes={whole}, asked: {asked}")
    press(ident, "ctrl+z", "undone")
    back = sums()
    t.note("2 undo the move", "passed" if back == now else "failed", f"files now: {sorted(back)}, the same bytes={back == now}")
    code = t.close(ident, process, "close")
    process, ident, seen, took = begin(program, "again")
    code_again = t.close(ident, process, "again-close")
    t.note("2 start again", "passed" if seen > 200 and code == code_again == 0 else "failed", f"picture after {took:.0f} s, exit codes {code} and {code_again}, look at again.png for the rating")
    code, text = t.tool("plan", want)
    t.note("3 use of the program is no drift", "passed" if code == 0 else "failed", text[-300:])
    kept = sums()
    t.tool("undo", want)
    t.note("4 the photos after the undo", "passed" if sums() == kept and not program.space.exists() else "failed", f"files: {sorted(kept)}")


if __name__ == "__main__":
    main()
    print("\n" + "\n".join(t.RESULTS))
    sys.exit(0)
