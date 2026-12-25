## 1. Setup step

- [x] 1.1 Treat Nix on Linux as present only when its store answers, with a short retry after a setup
- [x] 1.2 Add the Fedora step: unprivileged checks, one fixed command with absolute paths, safe to repeat, shown in the consent details
- [x] 1.3 Run it as root, through `sudo` or through `pkexec`, and tell a closed window, a missing authorization and a failed step apart
- [x] 1.4 Add the six warning codes to plan, dry run, verify and apply, with contract text
- [x] 1.5 Give an apply without a bootstrap flag the warning of its preview

## 2. Desktop app

- [ ] 2.1 Show the setup as one step before the run, where the restore-flow design places it, and pass the person's answer as `--bootstrap-backends` or `--no-bootstrap`
- [ ] 2.2 Start the engine without a terminal, and show each outcome in plain words

## 3. Proof

- [x] 3.1 On a clean Fedora desktop system without Nix: the preview shows the warning, one password sets Nix up, and the same run installs the Nix programs
- [x] 3.2 On the same system: a closed window leaves the other programs installed and no Nix behind, a stopped daemon is repaired by the next run, and an offline host is not asked
- [x] 3.3 On a clean Ubuntu system: the preview shows the command, and running it makes the next run install the Nix programs
