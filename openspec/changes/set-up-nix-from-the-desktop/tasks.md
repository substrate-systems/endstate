## 1. Setup step

- [ ] 1.1 Treat Nix on Linux as present only when its daemon answers, with a short retry after a setup
- [ ] 1.2 Add the Fedora step: unprivileged checks, one fixed command with absolute paths, safe to repeat, shown in the consent details
- [ ] 1.3 Run it as root, through `sudo` or through `pkexec`, and tell a closed window, a missing authorization and a failed step apart
- [ ] 1.4 Add the six warning codes to plan, dry run, verify and apply, with contract text

## 2. Desktop app

- [ ] 2.1 Show the setup as one step before the run, where the restore-flow design places it, and pass the person's answer as `--bootstrap-backends` or `--no-bootstrap`
- [ ] 2.2 Start the engine without a terminal, and show each outcome in plain words

## 3. Proof

- [ ] 3.1 On a clean Fedora desktop system without Nix: the preview shows the warning, one password sets Nix up, and the same run installs the Nix programs
- [ ] 3.2 On the same system: a closed window leaves the other programs installed and no Nix behind, a stopped daemon is repaired by the next run, and an offline host is not asked
- [ ] 3.3 On a clean Ubuntu system: the preview shows the command, and running it makes the next run install the Nix programs
