# Copyright 2026 Substrate Systems OÜ
# SPDX-License-Identifier: Apache-2.0

"""Use the distribution's own APT solver and commit exactly the inspected cache."""
import contextlib
import json
import os
import subprocess
import sys
from urllib.parse import urlsplit

# Keep dpkg and package script output out of the protocol.
reply = os.fdopen(os.dup(1), "w")
os.dup2(2, 1)


def refuse(message):
    json.dump({"error": message}, reply)
    sys.exit(1)


def answer(**reason):
    json.dump(reason, reply)
    sys.exit(1)


try:
    import apt
    import apt_pkg
except ImportError:
    refuse("The native APT transaction requires the distribution's python3-apt package.")


def package_id(pkg, version):
    # APT expands architecture-independent packages to the host architecture.
    # dpkg retains their actual archive architecture, "all".
    return f"{pkg.name}:{version.architecture}={version.version}"


def package_name(key):
    return key.partition("=")[0].removesuffix(":all")


def dpkg_rows(identities):
    fields = "\t".join(("${Package}:${Architecture}", "${binary:Package}", "${db:Status-Abbrev}", "${Version}"))
    names = [name.removesuffix(":all") for name in identities]
    output = subprocess.check_output(["/usr/bin/dpkg-query", "-W", "-f=" + fields + "\n", *names], text=True)
    return [line.split("\t") for line in output.splitlines()]


def instances(cache, effects):
    present = {}
    for effect in effects:
        key = effect["deb"]
        name = package_name(key)
        pkg = cache[name] if name in cache else None
        if not (pkg and pkg.is_installed):
            if effect["action"] != "Remove":
                refuse("An approved package is missing.")
            continue
        if effect["action"] != "Install" or package_id(pkg, pkg.installed) != key:
            refuse("The installed package version or architecture changed.")
        present[key.partition("=")[0]] = pkg

    if not present:
        return {}
    # Reinstalling the same version replaces the dpkg file list. An operator
    # can also adopt a dependency without reinstalling it via apt-mark.
    result = {}
    for identity, filename, status, version in dpkg_rows(present):
        pkg = present.get(identity)
        if pkg is None or status != "ii " or version != pkg.installed.version or filename not in (pkg.name, pkg.fullname):
            refuse("Cannot confirm the installed dpkg package.")
        info = os.stat("/var/lib/dpkg/info/" + filename + ".list", follow_symlinks=False)
        result[package_id(pkg, pkg.installed)] = f"{info.st_dev}:{info.st_ino}:{info.st_ctime_ns}:{int(pkg.is_auto_installed)}"
    if len(result) != len(effects):
        refuse("Incomplete dpkg inventory.")
    return result


def has_list(repository):
    # An index alone does not say it: a repository can lack one for good, for example of a
    # second architecture, and one without a Release file has only the index.
    dist = repository.dist if repository.dist.endswith("/") else "dists/" + repository.dist + "/"
    name = os.path.join(apt_pkg.config.find_dir("Dir::State::lists"), apt_pkg.uri_to_filename(repository.uri + dist))
    return any(os.path.exists(name + file) for file in ("InRelease", "Release")) or \
        any(index.exists for index in repository.index_files)


def source(version, origin):
    # A repository on this computer, or a file with mirrors, has no host.
    files = [uri.removesuffix(version.filename).rstrip("/") for uri in version.uris if not urlsplit(uri).netloc]
    return "/".join((origin.site or ", ".join(files), origin.origin, origin.archive, origin.component))


def plan(cache, names, undo):
    if cache.broken_count or cache.dpkg_journal_dirty or cache.req_reinstall_pkgs:
        refuse("Resolve pending package changes before running the native transaction.")
    if subprocess.check_output(["/usr/bin/dpkg", "--audit"]):
        refuse("The package database contains unfinished work.")
    requested = set(names)
    if not names or len(names) != len(requested):
        refuse("A native transaction needs distinct packages.")
    if not undo:
        missing = [name for name in names if name not in cache or not (cache[name].is_installed or cache[name].candidate)]
        if missing:
            # The package can be in a repository whose list APT has not read yet.
            if not all(has_list(repository) for repository in cache._list.list):
                answer(updateFirst={"missing": missing})
            answer(notFound={"packages": missing})
    for key in names:
        name = package_name(key) if undo else key
        if name not in cache:
            refuse("No matching package in the system APT cache.")
        pkg = cache[name]
        if undo:
            if not pkg.is_installed or package_id(pkg, pkg.installed) != key or pkg.essential:
                refuse("The recorded package is missing, changed or essential.")
            pkg.mark_delete(auto_fix=False, purge=False)
        else:
            if name != pkg.name or pkg.is_installed:
                refuse("Only new packages can be installed.")
            pkg.mark_install(auto_fix=False, auto_inst=True, from_user=True)

    effects = []
    residual = {}
    changes = sorted(cache.get_changes(), key=lambda p: p.fullname)
    # APT also marks a new package as an upgrade. The name has the architecture when it is not
    # the one of the system.
    updated = [pkg.name for pkg in changes if pkg.marked_upgrade and pkg.is_installed]
    if updated and not undo and not any(pkg.marked_delete or pkg.marked_downgrade for pkg in changes):
        answer(updateFirst={"packages": updated})
    for pkg in changes:
        if undo:
            if not pkg.marked_delete or package_id(pkg, pkg.installed) not in requested:
                refuse("APT requested removal outside the recorded transaction.")
            requested.remove(package_id(pkg, pkg.installed))
            effects.append(dict(deb=package_id(pkg, pkg.installed), action="Remove", reason="User", repository="@System"))
            continue
        if not pkg.marked_install or pkg.is_installed or pkg.marked_delete:
            refuse("The APT plan is not limited to new packages.")
        version = pkg.candidate
        # APT adds the local dpkg status file as a non-downloadable "now"
        # origin when removal retained conffiles. It supplies no archive.
        origins = [o for o in version.origins if not (
            pkg.has_config_files and o.archive == o.component == "now" and
            not o.site and not o.origin and o.not_automatic
        )]
        if not origins or not all(o.trusted for o in origins) or len(version.sha256) != 64:
            refuse("APT needs a trusted source with an archive SHA-256.")
        direct = pkg.name in requested
        if direct:
            requested.remove(pkg.name)
        elif not pkg.is_auto_installed:
            refuse("An unrequested package is not an automatic dependency.")
        sources = sorted({source(version, o) for o in origins})
        effect = dict(deb=package_id(pkg, version), action="Install",
                      reason="User" if direct else "Dependency", repository=", ".join(sources),
                      sha256=version.sha256)
        if pkg.has_config_files:
            effect["residualConfig"] = True
            residual[effect["deb"].partition("=")[0]] = version.version
        effects.append(effect)
    # Removal leaves conffiles behind. Reapply can reuse them at the same
    # version without authorizing a configuration upgrade or purge.
    if residual:
        for identity, _, status, version in dpkg_rows(residual):
            if status != "rc " or residual.pop(identity, None) != version:
                refuse("A previous configuration belongs to another package version or is held.")
        if residual:
            refuse("Cannot establish the previous package configuration version.")
    if requested or cache.broken_count:
        refuse("APT cannot resolve exactly the requested changes.")
    return effects


def main():
    request = json.load(sys.stdin)
    commit = request.get("commit", False)
    if commit and (os.geteuid() != 0 or os.path.lexists("/system-update")):
        refuse("Native changes require an administrator and no pending offline update.")
    apt_pkg.config.set("APT::Install-Recommends", "false")
    with apt_pkg.SystemLock() if commit else contextlib.nullcontext():
        with apt.Cache(memonly=True) as cache:
            if request.get("verify"):
                return {"instances": instances(cache, request["effects"])}
            undo = request.get("previous")
            if undo and instances(cache, undo["effects"]) != undo["instances"]:
                refuse("The recorded installation changed. No packages were removed.")
            effects = plan(cache, request["names"], bool(undo))
            if commit:
                if effects != request["effects"]:
                    refuse("APT selections changed. Preview the transaction again.")
                # From here, any exception or interrupted helper has an uncertain outcome.
                if not cache.commit(allow_unauthenticated=False):
                    sys.exit(2)
            return {"effects": effects}


try:
    result = main()
except Exception as error:  # Without a reply, the engine shows these words of APT.
    sys.exit(str(error) or type(error).__name__)
json.dump(result, reply)
