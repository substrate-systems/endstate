## 1. Setup step

- [ ] 1.1 Choose the Linux setup command by distribution and show exactly that command in the consent details
- [ ] 1.2 Run it through `pkexec` without a terminal, and report a dismissed prompt as cancelled
- [ ] 1.3 Add `backend_setup_required` to plan, dry run and verify, with contract text

## 2. Proof

- [ ] 2.1 On a clean Fedora desktop system without Nix: preview shows the warning, one password prompt sets Nix up, and the same run installs the Nix programs
- [ ] 2.2 On the same system: a closed prompt leaves the other programs installed and no Nix behind
- [ ] 2.3 On a clean distribution that keeps the official installer: the same first check
