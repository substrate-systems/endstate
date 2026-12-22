## Why

A new Linux system has no Nix. Programs that the catalogue installs through Nix
are then skipped, and the preview says only "The package backend is unavailable"
on each of them. A person who sets up a fresh machine from the desktop app sees
a finished run with a large part of the programs missing.

The engine can install Nix after consent, but only from a terminal. It runs the
Determinate installer script, which asks for the password through `sudo`. A
desktop app has no terminal, so the script cannot ask and the setup fails.

## What Changes

- **Say it once, before anything runs.** `plan`, `apply --dry-run` and `verify`
  add one warning, `backend_setup_required`, when Nix is absent and programs
  need it. It gives the number of programs, and says that the setup happens once
  and needs the administrator password.
- **Ask for the password with the system's own window.** On Linux, when the
  engine runs without a terminal, it runs the privileged step through `pkexec`.
  With a terminal, nothing changes. Without either, setup fails with a message
  that names the command to run by hand.
- **Prefer the distribution's own Nix where it is good enough.** On Fedora the
  step installs the signed `nix` and `nix-daemon` packages and enables the
  daemon socket. The system then updates and removes Nix as it does any other
  package. Every other distribution keeps the official installer.
- **Report a refusal as a refusal.** When the person closes the password window,
  the run continues without those programs, as it does for a declined consent,
  and says that the setup was cancelled.

The consent flags and the `consent` event keep their meaning. The event's
`details` carry the command that this host would run.

## Alternatives

- **Only the official installer, through `pkexec`.** One path, but it runs a
  downloaded script as root on a distribution that ships the same thing signed.
- **Fold the setup into the PackageKit transaction** that already installs
  distribution packages. PackageKit cannot enable the daemon, so the person would
  still get a second privileged step.
- **Install every program without Nix.** The command-line tools have no other
  source that works across distributions without an administrator.

## Limits

- Undo removes the programs, not Nix. Removing Nix stays the person's own action.
- A distribution without a polkit agent and without a terminal cannot be set up
  by the app.

## Impact

One additive warning code and the installer command on Linux, so
`docs/contracts/cli-json-contract.md` and `docs/contracts/event-contract.md`
change together. The desktop app shows the warning as one step before the run and
passes the existing `--bootstrap-backends` or `--no-bootstrap`.
