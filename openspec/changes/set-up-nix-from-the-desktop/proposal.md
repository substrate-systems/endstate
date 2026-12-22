## Why

A new Linux system has no Nix. Programs that the catalogue installs through Nix
are then skipped, and the preview says only "The package backend is unavailable"
on each of them. A person who sets up a fresh machine from the desktop app sees
a finished run with a large part of the programs missing.

The engine can install Nix after consent, but only from a terminal. It runs the
Determinate installer script, which asks for the password through `sudo`. A
desktop app has no terminal, so the script cannot ask and the setup fails.

The check for Nix is also too weak. It runs `nix --version`, which succeeds when
the packages are installed but the daemon does not run. A setup that stopped
half-way then looks finished, and every later run fails.

## What Changes

- **Say it once, before anything runs.** `plan`, `apply --dry-run` and `verify`
  add one warning, `backend_setup_required`, when Nix does not work and programs
  need it. It gives the number of programs, and says that the setup happens once
  and needs the administrator password.
- **Ask for the password with the system's own window.** On Linux, when the
  engine is not root and has no terminal, it runs the whole privileged step in
  one `pkexec` call, so the person is asked once. As root it runs the step
  directly. With a terminal it uses `sudo`.
- **Use Fedora's own Nix on Fedora.** The step installs the signed `nix` and
  `nix-daemon` packages from Fedora's own repositories and enables
  `nix-daemon.service`. It does not enable `nix-daemon.socket`, which SELinux
  stops from listening. An image-based Fedora (`/run/ostree-booted`) and every
  other distribution keep the official installer.
- **Download before asking.** The official installer is downloaded first, with
  `curl` or `wget`, and the step starts only when the download succeeded. The
  person is never asked for a password for a step that cannot run.
- **Set up Flatpak in the same step.** When selected programs need Flatpak and
  the host has none, the step also installs the distribution's `flatpak`
  package. It is one password for everything the run lacks.
- **Prove that it works.** Nix counts as present only when its daemon answers.
  The setup is safe to repeat and finishes one that stopped half-way.
- **Report a refusal as a refusal.** A closed window is reported as cancelled. An
  authorization that could not be obtained is reported as that, with the command
  to run by hand. Both skip the programs that depend on it and continue the run.

The consent flags and the `consent` event keep their meaning. The event's
`details` carry the command that this host would run. A run with consent emits
one progress event when the setup starts, because it can take minutes.

The desktop app shows the warning as one step before the run, passes
`--bootstrap-backends` or `--no-bootstrap`, and gives the engine no terminal, so
a password prompt never appears in a terminal that the person does not see. The
placement of that step belongs to the restore-flow design.

## Alternatives

- **Only the official installer, through `pkexec`.** One path, but it runs a
  downloaded script as root on a distribution that ships the same thing signed.
- **Reuse the distribution package lane** (`endstate native`). It previews
  through PackageKit but installs only as root, and it cannot enable a service.
- **Install every program without Nix.** The command-line tools have no other
  source that works across distributions without an administrator.

## Limits

- Undo removes the programs, not Nix or Flatpak. Removing those stays the
  person's own action.
- Programs that exist only as distribution packages still need a separate
  administrator step, which the app cannot run yet.
- The system's window names the command, not Endstate. The app says beforehand
  that the window will appear.
- The step does not run while the system has an offline update staged.

## Impact

One additive warning code, the setup command on Linux and a stricter check, so
`docs/contracts/cli-json-contract.md`, `docs/contracts/event-contract.md` and
`docs/contracts/gui-integration-contract.md` change together.
