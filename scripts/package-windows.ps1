$ErrorActionPreference = 'Stop'
git archive --format=zip --output=endstate-windows-amd64.zip --add-file=endstate.exe HEAD -- modules catalog bundles
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
$hash = (Get-FileHash endstate-windows-amd64.zip -Algorithm SHA256).Hash.ToLowerInvariant()
Set-Content -Path endstate-windows-amd64.zip.sha256 -Value $hash -NoNewline
