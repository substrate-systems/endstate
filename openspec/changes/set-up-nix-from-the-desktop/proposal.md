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

The automatic step covers package-based Fedora. Other distributions keep the
official installer in a terminal, and the app shows its command.

- **Say it once, before anything runs.** `plan`, `apply --dry-run` and `verify`
  add one warning, `backend_setup_required`, when Nix does not work and programs
  need it. It gives the number of programs, and says that the setup happens once
  and needs the administrator password. Where the engine cannot run the setup
  without a terminal, the code is `backend_setup_manual` and the message has the
  command: the official installer through `curl` or `wget`, whichever the host
  has, or the start of the daemon when Nix is already installed. A run as root
  needs no terminal and keeps using the official installer.
- **Use Fedora's own Nix.** The step installs the signed `nix` and `nix-daemon`
  packages from Fedora's own repositories and enables `nix-daemon.service`. It
  does not enable `nix-daemon.socket`, which SELinux stops from listening.
- **Ask for the password once, with the system's own window.** The engine runs
  the step in one privileged call: directly as root, through `sudo` with a
  terminal, and through `pkexec` without one.
- **Check first what can be checked without the password.** The engine asks
  Fedora's repositories for both packages, without cached answers, and looks for a staged system update.
  When either stops the step, the person sees why and is not asked.
- **Prove that it works.** Nix counts as present only when the store that
  the engine uses answers, so a single-user Nix without a daemon still works. A
  repeated step finishes one that stopped half-way.
- **Say how it ended.** Apply adds one warning with its own code when the setup
  did not succeed: `backend_setup_cancelled`, `backend_setup_not_authorized`,
  `backend_setup_blocked` or `backend_setup_failed`. The run skips the programs
  that need Nix and continues.

The consent flags and the `consent` event keep their meaning. The event's
`details` carry the command that this host would run.

The desktop app shows the warning as one step before the run, passes
`--bootstrap-backends` or `--no-bootstrap`, shows that the setup is running, and
starts the engine without a terminal. The placement of that step belongs to the
restore-flow design.

## Alternatives

- **All distributions at once.** The official installer refuses to repeat over
  its own receipt, downloads its binary while it runs, and would run as root
  from a file that the person's other programs can change. Each needs its own
  answer and its own proof, in a later change.
- **Only the official installer, through `pkexec`.** It runs a downloaded script
  as root on a distribution that ships the same thing signed.
- **Reuse the distribution package lane** (`endstate native`). It previews
  through PackageKit but installs only as root, and it cannot enable a service.
- **Install every program without Nix.** The command-line tools have no other
  source that works across distributions without an administrator.

## Limits

- Image-based Fedora and other distributions need one command in a terminal.
- A missing Flatpak is reported with its install command, as today. Fedora's
  desktop editions include it.
- Undo removes the programs, not Nix. Removing Nix stays the person's own action.
- Programs that exist only as distribution packages still need a separate
  administrator step, which the app cannot run yet.
- The system's window names the command, not Endstate. The app says beforehand
  that the window will appear.

## Impact

Six additive warning codes, the setup command on Fedora and a stricter check, so
`docs/contracts/cli-json-contract.md`, `docs/contracts/event-contract.md` and
`docs/contracts/gui-integration-contract.md` change together.
