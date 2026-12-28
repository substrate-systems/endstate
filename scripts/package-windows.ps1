$ErrorActionPreference = 'Stop'
# The release writes the full list of descriptions into the checkout. An archive has only what git knows.
git add -- catalog/app-descriptions.json
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
$tree = git write-tree
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
git archive --format=zip --output=endstate-windows-amd64.zip --add-file=endstate.exe $tree -- modules catalog bundles LICENSE NOTICE THIRD-PARTY-NOTICES
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
$hash = (Get-FileHash endstate-windows-amd64.zip -Algorithm SHA256).Hash.ToLowerInvariant()
Set-Content -Path endstate-windows-amd64.zip.sha256 -Value $hash -NoNewline
