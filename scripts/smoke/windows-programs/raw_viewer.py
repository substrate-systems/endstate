"""FastRawViewer: open a raw photo, give it a rating, look for the rating beside the photo.

The photo is a colour target from raw.pixls.us, given to the public domain (CC0).
The first start asks the maker's server for the free trial, without a name or an address.
"""
import re
import shutil
import time

URL = "https://raw.pixls.us/getfile.php/1182/nice/Canon%20-%20EOS%205D%20Mark%20II%20-%20RAW%20(3%3A2).CR2"
SHA = "81c5ee6da45c4e22584c5344807ac32e2c9ba82ad274486ba64745ef8dd4f69c"


def photo(t):
    file = t.HOME / "Pictures/shoot/target.CR2"
    if not file.exists():
        file.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy(t.state.fetch(URL, SHA), file)
    return file


def rating(file):
    """The rating in the sidecar files beside the photo."""
    found = {}
    for one in sorted(file.parent.iterdir()):
        if one.suffix.lower() == ".xmp":
            text = one.read_text("utf-8", "replace")
            got = re.search(r'xmp:Rating(?:="|>)(-?\d)', text)
            found[one.name] = got[1] if got else None
    return found


def colours(t, ident, name):
    """How many colours does the middle of the window show? A black picture has one."""
    t.sh(["import", "-window", ident, f"/tmp/{name}.png"], timeout=30)
    size = t.sh(["identify", "-format", "%w %h", f"/tmp/{name}.png"]).split()
    if len(size) != 2:
        return 0
    w, h = map(int, size)
    crop = f"{w // 3}x{h // 3}+{w // 3}+{h // 3}"
    count = t.sh(["convert", f"/tmp/{name}.png", "-crop", crop, "+repage", "-format", "%k", "info:"])
    return int(count or 0)


def use_raw_viewer(t, program, again=False, tag=""):
    file = photo(t)
    process = t.launch(program, t.dos(file))
    ident, title, seconds = t.wait_window(r"FastRawViewer|target", 120)
    for wait in (4, 15, 15):
        time.sleep(wait)
        t.shot(f"open{tag}-{wait}" if wait == 4 else f"open{tag}")
        print("windows:", t.windows())
    if not ident:
        return False, "no window", process
    main = [w for w in t.windows() if "target" in w[1]] or t.windows()
    if not main:
        return False, f"window '{title}' went away, exit code {process.poll()}", process
    ident, title = main[0]
    seen = colours(t, ident, "raw")
    if not again:
        t.focus(ident)
        t.key("alt+3")
        time.sleep(4)
        t.shot("rated")
    got = rating(file)
    code = t.close(ident, process, f"close{tag}")
    good = "3" in got.values() and seen > 200 and code == 0
    return good, f"window '{title}' after {seconds:.0f} s, {seen} colours in the middle, rating beside the photo {got}, exit code {code}", process
