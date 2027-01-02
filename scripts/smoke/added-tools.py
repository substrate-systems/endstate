#!/usr/bin/env python3
"""Try the extensions and tools of a save on real programs and their real shops.

    added-tools.py save  <engine> <folder>   on Windows: add one of each kind, and make the save
    added-tools.py setup <engine> <folder>   on Linux or macOS: set the save up, try each, and undo it

It installs apps and tools and removes them again, so it runs only on a computer that GitHub throws away.
The workflow cross-os-transfer.yml starts it by hand.
"""

import json
import os
import pathlib
import shutil
import subprocess
import sys

EXTENSION = "vscode:editorconfig.editorconfig"
# Each tool with the command that it brings.
TOOLS = {"npm:semver": "semver", "pipx:pycowsay": "pycowsay", "uv:ruff": "ruff"}
APPS = {"Microsoft.VisualStudioCode": "code", "astral-sh.uv": "uv"}


def run(*command, must=True, seconds=1800):
    print("$", " ".join(map(str, command)), flush=True)
    done = subprocess.run(list(map(str, command)), capture_output=True, text=True, encoding="utf-8", errors="replace", timeout=seconds)
    if must and done.returncode:
        sys.exit(f"exit code {done.returncode}\n{done.stdout[-4000:]}\n{done.stderr[-4000:]}")
    return done


def endstate(engine, *args):
    answer = run(engine, *args, "--json", must=False)
    try:
        envelope = json.loads(answer.stdout)
    except ValueError:
        sys.exit(f"no answer from {args[0]}: {answer.stdout[-4000:]}\n{answer.stderr[-4000:]}")
    if not envelope.get("success"):
        sys.exit(f"{args[0]} failed: {json.dumps(envelope.get('error'))}\n{json.dumps((envelope.get('data') or {}).get('additions'), indent=1)}")
    return envelope["data"]


def check(what, good, detail=""):
    print("yes " if good else "NO  ", what, detail, flush=True)
    if not good:
        sys.exit(1)


def key(row):
    return f"{row['kind']}:{row['name']}".lower()


def program(name, *folders):
    found = shutil.which(name, path=os.pathsep.join([*map(str, folders), os.environ["PATH"]]))
    if not found:
        sys.exit(f"{name} is not on this computer")
    return found


def save(engine, folder):
    for ref in APPS:
        run("winget", "install", "--id", ref, "--exact", "--silent", "--source", "winget",
            "--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity")
    local = pathlib.Path(os.environ["LOCALAPPDATA"])
    run(program("npm"), "install", "--global", "semver")
    run(program("pipx"), "install", "pycowsay")
    run(program("uv", local / "Microsoft/WinGet/Links"), "tool", "install", "ruff")
    run(program("code.cmd", local / "Programs/Microsoft VS Code/bin", r"C:\Program Files\Microsoft VS Code\bin"),
        "--install-extension", EXTENSION.partition(":")[2])

    captured = endstate(engine, "capture", "--out", folder / "save.endstate")
    added = {key(row): row for row in captured.get("additions", [])}
    for name in (EXTENSION, *TOOLS):
        check(f"{name} is in the save", name in added and added[name].get("version"), json.dumps(added.get(name)))
    rows = {APPS[app["id"]]: app["manifestId"] for app in captured["appsIncluded"] if app["id"] in APPS}
    check("both apps are in the save", len(rows) == len(APPS), json.dumps(rows))
    (folder / "rows.json").write_text(json.dumps(rows), encoding="utf-8")


def setup(engine, folder):
    rows = json.loads((folder / "rows.json").read_text(encoding="utf-8"))
    wanted = (EXTENSION, *TOOLS)
    args = ["--manifest", folder / "save.endstate", "--only", ",".join(rows.values()), "--bootstrap-backends", "--install-added", ",".join(wanted)]

    preview = {key(row): row for row in endstate(engine, "apply", *args, "--dry-run")["additions"]}
    for name in wanted:
        check(f"{name} can be installed", preview[name]["status"] == "can_install", json.dumps(preview[name]))

    applied = endstate(engine, "apply", *args)
    after = {key(row): row for row in applied["additions"]}
    for action in applied.get("actions") or []:
        print("app ", action.get("id"), action.get("status"), action.get("reason") or "", action.get("message") or "")
    for name in wanted:
        check(f"{name} is installed", after[name]["status"] == "installed", json.dumps(after[name]))
    others = [name for name, row in after.items() if name not in wanted and row["status"] not in ("not_asked", "present", "refused", "by_hand")]
    check("nothing else was installed", not others, ", ".join(others))
    commands = {name: program(command, after[name].get("commandsIn") or "") for name, command in TOOLS.items()}
    for name, command in commands.items():
        option = ["--version"] if name == "uv:ruff" else ["1.2.3"]
        answer = run(command, *option)
        check(f"{name} answers", bool(answer.stdout.strip()))
    lists = [pathlib.Path(after[EXTENSION]["place"]) / "extensions.json"]
    check("the editor lists the extension", EXTENSION.partition(":")[2] in lists[0].read_text(encoding="utf-8").lower())

    undo = ["rollback", "--run-id", applied["stateRunId"]]
    endstate(engine, *undo, "--dry-run")
    undone = {key(row): row for row in endstate(engine, *undo, "--confirm")["additions"]}
    for name in wanted:
        check(f"the undo removed {name}", undone[name]["status"] == "removed", json.dumps(undone[name]))
    for name, command in commands.items():
        check(f"{name} is gone", not os.path.lexists(command))
    left = lists[0].read_text(encoding="utf-8").lower() if lists[0].exists() else ""
    check("the editor no longer lists the extension", EXTENSION.partition(":")[2] not in left)


def main():
    if os.environ.get("GITHUB_ACTIONS") != "true" or os.environ.get("RUNNER_ENVIRONMENT") != "github-hosted":
        sys.exit("This installs and removes apps. It runs only on a computer that GitHub throws away afterwards.")
    if len(sys.argv) != 4 or sys.argv[1] not in ("save", "setup"):
        sys.exit(__doc__)
    step = {"save": save, "setup": setup}[sys.argv[1]]
    step(pathlib.Path(sys.argv[2]).resolve(), pathlib.Path(sys.argv[3]).resolve())


if __name__ == "__main__":
    main()
