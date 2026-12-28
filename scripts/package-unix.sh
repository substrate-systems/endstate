#!/usr/bin/env bash
# Package the built CLI, the licences and only the runtime data tracked by this release.
set -euo pipefail

binary="${1:?Supply the Unix CLI binary}"
staging="$(mktemp -d)"
trap 'rm -rf -- "$staging"' EXIT
install -m 755 "$binary" "$staging/endstate"
git ls-files -z -- modules bundles catalog LICENSE NOTICE THIRD-PARTY-NOTICES |
  tar --create --no-recursion --null --files-from=- |
  tar --extract --directory="$staging"
test -f "$staging/catalog/alternatives.json"
test -f "$staging/catalog/app-facts.json"
test -f "$staging/catalog/app-descriptions.json"
test -s "$staging/catalog/app-descriptions.LICENSE.txt"
test -f "$staging/catalog/native-packages.json"
test -f "$staging/catalog/former-targets.json"
test -d "$staging/modules/apps"
test -d "$staging/catalog/packages"
test -d "$staging/catalog/home-manager"
test -d "$staging/bundles"
test -s "$staging/LICENSE"
test -s "$staging/NOTICE"
test -s "$staging/THIRD-PARTY-NOTICES"

# Bind the embedded version and schema to the shipped catalogue.
(
  cd "$staging"
  find modules catalog bundles endstate -type f -print0 |
    LC_ALL=C sort -z | xargs -0 sha256sum | sha256sum | cut -d ' ' -f 1 > runtime.sha256
  mv runtime.sha256 catalog/
)

# Discard builder-specific identities, timestamps and umasks.
tar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner --mode='u+rwX,go+rX,go-w' \
  -cf - -C "$staging" . | gzip -n > "$binary.tar.gz"
sha256sum "$binary.tar.gz" | cut -d ' ' -f 1 | tr -d '\n' > "$binary.tar.gz.sha256"
