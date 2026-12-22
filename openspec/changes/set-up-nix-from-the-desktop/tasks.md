## 1. Setup step

- [ ] 1.1 Treat Nix on Linux as present only when its daemon answers
- [ ] 1.2 Choose the setup command by distribution, show exactly that command in the consent details, and make it safe to repeat
- [ ] 1.3 Run it in one call as root, through `sudo` with a terminal, or through `pkexec` without one; tell a closed window from a missing authorization and from a failed step
- [ ] 1.4 Install Flatpak in the same call when selected programs need it
- [ ] 1.5 Add `backend_setup_required` to plan, dry run and verify, and one progress event, with contract text

## 2. Desktop app

- [ ] 2.1 Show the setup as one step before the run, where the restore-flow design places it, and pass the person's answer as `--bootstrap-backends` or `--no-bootstrap`
- [ ] 2.2 Start the engine without a terminal

## 3. Proof

- [ ] 3.1 On a clean Fedora desktop system without Nix: the preview shows the warning, one password sets Nix up, and the same run installs the Nix programs
- [ ] 3.2 On the same system: a closed window leaves the other programs installed and no Nix behind, and a daemon stopped half-way is repaired by the next run
- [ ] 3.3 On a clean Ubuntu desktop system without Nix, `curl` or Flatpak: the same first check
