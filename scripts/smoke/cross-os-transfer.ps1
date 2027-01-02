# Run on a fresh machine for each leg. Pass only the portable selection between hosts.
param([Parameter(Mandatory)][ValidateSet('source', 'relay', 'return')][string]$Leg, [switch]$DisposableLinux)
$ErrorActionPreference = 'Stop'
if (($Leg -eq 'relay') -ne $IsLinux -or ($env:RUNNER_ENVIRONMENT -ne 'github-hosted' -and !($IsLinux -and $DisposableLinux))) {
    throw 'This test installs software on a disposable host.'
}

function Invoke-Cli {
    Write-Host "Running $Leg $($args[0])"
    $out = & $cli @args --json
    $code = $LASTEXITCODE
    $response = $out | ConvertFrom-Json
    if ($code -ne 0 -or !$response.success) { throw "$($args[0]) failed ($code) $($response.error.code)" }
    return $response.data
}

function Save-Selection($driver, $id) {
    $output = Join-Path $env:RUNNER_TEMP 'outbound.endstate'
    $options = @()
    if ($IsWindows) { $options += '--exclude-store-apps' }
    $saved = Invoke-Cli capture --portable --driver $driver --only $id --out $output @options
    if ($saved.appsIncluded.Count -ne 1 -or $saved.appsIncluded[0].settingIds -notcontains 'editor.fontSize') {
        throw 'Portable selection lost the editor preference.'
    }
}

$env:ENDSTATE_ROOT = $null
$env:ENDSTATE_STATE_ROOT = $null
$source = Join-Path $env:RUNNER_TEMP 'distribution'
Set-Location $env:RUNNER_TEMP
if ($IsWindows) {
    if (Get-Process -Name VSCodium -ErrorAction SilentlyContinue) { throw 'Expected no running editor.' }
    $cli = Join-Path $source 'endstate.exe'
    $preference = Join-Path $env:APPDATA 'VSCodium/User/settings.json'
} else {
    $cli = Join-Path $source 'endstate'
    $preference = Join-Path $HOME '.var/app/com.vscodium.codium/config/VSCodium/User/settings.json'
}
if (Test-Path $preference) { throw 'Expected an empty editor profile.' }
$install = Invoke-Cli bootstrap
if ('catalog' -notin $install.catalogInstalled) { throw 'Bootstrap missed the catalogue.' }
$cli = if ($IsWindows) { Join-Path $install.installPath 'lib/endstate.exe' } else { $install.shimPath }
$manifest = Join-Path $env:RUNNER_TEMP 'inbound.endstate'
if ($Leg -eq 'source') {
    $manifest = Join-Path $env:RUNNER_TEMP 'editor.jsonc'
    Set-Content -LiteralPath $manifest -Value '{"version":1,"apps":[{"id":"editor","refs":{"windows":"VSCodium.VSCodium"}}]}'
}
$flags = @('--manifest', $manifest, '--no-bootstrap', '--enable-restore')
$preview = Invoke-Cli apply @flags --dry-run
if ($preview.actions.Count -ne 1) { throw 'Expected one editor action.' }
$apply = Invoke-Cli apply @flags
if (!$apply.stateRunId -or $apply.actions.Count -ne 1 -or $apply.actions[0].status -ne 'installed') {
    throw 'Expected a new editor installation with an undo record.'
}
if ($Leg -eq 'source') {
    New-Item -ItemType Directory -Force -Path (Split-Path $preference) | Out-Null
    Set-Content -LiteralPath $preference -Value '{"editor.fontSize":17,"editor.wordWrap":"on","editor.fontFamily":"monospace"}'
    Save-Selection 'winget' 'vscodium-vscodium'
    $manifest = Join-Path $env:RUNNER_TEMP 'outbound.endstate'
}
$check = Invoke-Cli verify --manifest $manifest
$value = Get-Content -LiteralPath $preference -Raw | ConvertFrom-Json
if ($check.summary.total -ne 3 -or $check.summary.pass -ne 3 -or $value.'editor.fontSize' -ne 17 -or $value.'editor.wordWrap' -ne 'on') {
    throw 'The verified app and the observed preferences must agree.'
}
if ($Leg -ne 'source' -and $null -ne $value.'editor.fontFamily') { throw 'An undeclared preference crossed hosts.' }
if ($Leg -eq 'relay') { Save-Selection 'flatpak' 'VSCodium' }
$undo = @('--run-id', $apply.stateRunId)
if ($Leg -ne 'source') { $undo += '--enable-restore' }
$null = Invoke-Cli rollback @undo --dry-run
if (!(Test-Path $preference)) { throw 'Preview removed settings.' }
if ($IsWindows) {
    # The installer can launch the editor. Its uninstaller can wait while the editor is open.
    $started = @(Get-Process -Name VSCodium -ErrorAction SilentlyContinue)
    foreach ($process in $started) {
        if ($process.MainWindowHandle) { $null = $process.CloseMainWindow() }
    }
    foreach ($process in $started) {
        if (!$process.WaitForExit(5000)) { $process | Stop-Process -Force }
    }
}
$rolled = Invoke-Cli rollback @undo --confirm
if ($IsWindows) {
    # An undo leaves the apps of Winget and names them. The person picks the ones to remove.
    $left = @($rolled.warnings | Where-Object { $_.code -eq 'package_left' -and $_.ref -eq 'VSCodium.VSCodium' })
    if ($rolled.removedRefs -or $left.Count -ne 1) { throw 'Rollback did not leave and name the editor.' }
    $rolled = Invoke-Cli rollback --remove-apps winget:VSCodium.VSCodium --confirm
}
if ($rolled.removedRefs.Count -ne 1) { throw 'Rollback missed the editor.' }
if ($Leg -ne 'source' -and (Test-Path $preference)) { throw 'Rollback left the preference behind.' }
Write-Host "Verified editor capture, transfer and rollback on $Leg."
