# Compatibility Matrix

## Platform Support

The CLI maps package identities between platforms through the catalogue.
It reports unavailable applications and settings. A different application needs an explicit destination choice.
Only settings with a declared destination can transfer between operating systems.

Linux release readiness also requires capture without prior Nix state, target-content verification, settings revert, and packaged GUI acceptance. The current acceptance contract is the [Linux product-parity change](../openspec/changes/add-linux-product-parity/proposal.md).

Endstate provisions all three desktop platforms. Windows uses Winget by default and supports explicit
Chocolatey package lanes. Linux and macOS support Nix packages and Home Manager configuration.
macOS also supports Homebrew. Linux supports user Flatpaks and checks packages through the distribution manager.
DNF5 replay requires separate administrator approval. Other native managers provide inventory and presence checks only.
Desktop session support and user scheduling each have their own acceptance checks. Package support does not establish either.
The engine captures and restores one reviewed desktop setting on GNOME and three on KDE Plasma: maximizing a window at the edge of the screen, the wait before a held key repeats, and the speed of the repeat. GNOME needs release 50 or later, and Plasma needs 6.6 or a later release before 7. The oldest releases with a full acceptance run are GNOME 50.1 and Plasma 6.6.7, both on Ubuntu 26.04.1 on 22 December 2026. The two keyboard settings are newer than that run and have none yet. Older Ubuntu releases and Debian 13 ship older desktops, so the engine skips these settings there. Apply, verify and a capture that names the module say why.
A save from Windows brings its wait and its speed of a repeated key to Plasma. The value that Windows starts with does not replace your own choice. No other Windows setting of the keyboard, the mouse, the touchpad, the appearance or the Explorer comes to Linux, and none comes to GNOME or macOS. The answer names each one that stays.
Treat desktop settings and scheduling as unavailable unless the installed CLI advertises them and the session passes its runtime checks.
A successful package change cannot guarantee successful restoration of preferences. Inspect both results before relying on a rebuild.
Between operating systems, a save brings the packages, the declared preferences, and the settings files for which the catalogue names a place on both systems. A save from Windows brings such files to Linux. A save made on Linux holds them too, and brings them to another Linux computer and to Windows. A save made on macOS brings none to another system, and no file goes to macOS. The answer names every file that stays behind.

On a Mac, a save from Windows or Linux brings the programs of the catalogue that Homebrew has, as a cask or as a formula. For each other program of the catalogue the answer says in words why it stays behind and what to do, or offers a stand-in that the person chooses. It installs nothing that the person did not choose when only another program, or another edition, is there. A package of a Linux distribution, of Nix or of Flatpak finds the same program. An app that the person installed without Homebrew counts as installed, except one whose cask has only an installer package.

Windows capture includes both built-in WinGet community and Microsoft Store sources by default. Store access can be explicitly excluded; third-party configured WinGet sources are not swept automatically.

| Capability | Windows (Winget + Chocolatey) | Linux | macOS (Nix + brew lane) |
|------------|------------------|-------------|-------------------------|
| Apply (packages) | ✅ | Nix generations, user Flatpaks and separate DNF5 transactions | ✅ atomic generation + best-effort brew lane |
| Configuration (apply) | ✅ config modules | ✅ home-manager (`settings`/`config`/`flake`) | ✅ home-manager (`settings`/`config`/`flake`) |
| Capture | ✅ | Native inventory, Flatpak, Nix and supported settings | ✅ packages, home-manager config, brew formulae/casks |
| Verify | ✅ | ✅ packages + config presence/drift | ✅ + brew presence (any version), also of apps installed without Homebrew |
| Rollback | ✅ preferences, extensions and tools; an app goes only when the person picks it | Nix generations, recorded additions and declared preferences | ✅ native + config + best-effort brew |
| Version pinning | ✅ strict | ✅ pinned installables | ✅ Nix pinned; brew not held |
| Secrets (boundary) | — | ✅ referenced, never embedded | ✅ referenced, never embedded |
| Backend bootstrap | ✅ Winget ships with the OS; Chocolatey is consent-gated and comes through Winget | ✅ consent-gated Nix install | ✅ consent-gated Nix / Homebrew install |

CI: hermetic Go tests run on windows/macos/ubuntu; real-Nix integration smokes run on macOS and
Linux; a real-Homebrew smoke runs on macOS. Deferred platform scope is recorded in
[the roadmap](roadmap/roadmap.md) §6.

The release workflow packages the executable, modules, catalogue and bundles together.
Use `endstate-windows-amd64.zip` on Windows or the matching `.tar.gz` archive on Unix.
Extract the archive before running `endstate bootstrap`. A standalone executable needs a separate catalogue for mapping and preferences.

GitHub Releases also ship `endstate.exe` for Windows plus per-platform Unix binaries
(`endstate-linux-amd64`, `endstate-linux-arm64`, `endstate-darwin-amd64`, `endstate-darwin-arm64`),
each with a `.sha256` checksum. `endstate bootstrap` self-installs the running binary on all three
platforms: on Windows it installs to `%LOCALAPPDATA%\Endstate\bin` with a `.cmd` shim and a PATH
entry; on Linux/macOS it installs to `${XDG_DATA_HOME:-$HOME/.local/share}/endstate/bin` and creates
a `$HOME/.local/bin/endstate` symlink. No file of a shell is edited: when the folder is not on `PATH`,
bootstrap prints the line to type for zsh, bash or fish. The line can be typed again without harm, and it is not printed once the files of the shell have it. The warning `user_bin_not_on_path` of `apply` has the same line.

## Engine CLI <-> Schema Version

| CLI Version | Schema Version | Notes |
|-------------|---------------|-------|
| 0.1.x       | 1.0           | Initial release |

## Schema Version Changes

- **Schema major bump** -> forces CLI major bump (breaking change)
- **Schema minor bump** -> backwards-compatible schema addition

## GUI Compatibility

| GUI Version | Engine Schema | Notes |
|-------------|--------------|-------|
| 0.1.x       | 1.0          | Initial release |
