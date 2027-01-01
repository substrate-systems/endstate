# Carry settings files of real apps from one Linux computer to a second one and to Windows.
# Run each leg on a fresh machine. The save is the only thing that goes from one to the next.
param([Parameter(Mandatory)][ValidateSet('save', 'linux', 'windows')][string]$Leg)
$ErrorActionPreference = 'Stop'
if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or ($Leg -eq 'windows') -ne $IsWindows) {
    throw 'This test installs software and writes settings. It runs only on a hosted runner of the right system.'
}

function Invoke-Cli {
    Write-Host "Running $Leg $($args[0])"
    $out = & $cli @args --json
    $code = $LASTEXITCODE
    $response = $out | ConvertFrom-Json
    if ($code -ne 0 -or !$response.success) { throw "$($args[0]) failed ($code) $($response.error.code)" }
    return $response.data
}

function Assert-Text($path, $want, $what) {
    $got = if (Test-Path -LiteralPath $path) { [IO.File]::ReadAllText($path) } else { $null }
    if ($got -cne $want) { throw "$what does not have the expected content." }
}

function Write-Text($path, $text) {
    New-Item -ItemType Directory -Force -Path (Split-Path $path) | Out-Null
    [IO.File]::WriteAllText($path, $text)
}

# bat numbers the lines only because of its settings file.
function Assert-BatNumbersLines($want) {
    $sample = Join-Path $env:RUNNER_TEMP 'sample.txt'
    [IO.File]::WriteAllText($sample, "one`n")
    $shown = (& $bat --color=never $sample) -join "`n"
    if ($LASTEXITCODE) { throw 'bat failed.' }
    if (($shown -match '^\s*1\s+one') -ne $want) { throw "bat numbers lines: expected $want." }
}

$env:ENDSTATE_ROOT = $null
$env:ENDSTATE_STATE_ROOT = $null
$distribution = Join-Path $env:RUNNER_TEMP 'distribution'
$saved = Join-Path $env:RUNNER_TEMP 'settings.endstate'
Set-Location $env:RUNNER_TEMP
if ($IsWindows) {
    $cli = Join-Path $distribution 'endstate.exe'
    $batSettings = Join-Path $env:APPDATA 'bat/config'
    $editorKeys = Join-Path $env:APPDATA 'VSCodium/User/keybindings.json'
} else {
    $cli = Join-Path $distribution 'endstate'
    $bat = 'batcat' # the name of the command in the packages of Debian and Ubuntu
    $batSettings = Join-Path $HOME '.config/bat/config'
    $editorKeys = Join-Path $HOME '.var/app/com.vscodium.codium/config/VSCodium/User/keybindings.json'
}
if ((Test-Path $batSettings) -or (Test-Path $editorKeys)) { throw 'Expected a computer without these settings.' }
$install = Invoke-Cli bootstrap
if ('catalog' -notin $install.catalogInstalled) { throw 'Bootstrap missed the catalogue.' }
$cli = if ($IsWindows) { Join-Path $install.installPath 'lib/endstate.exe' } else { $install.shimPath }

$batText = "--style=numbers`n--decorations=always`n"
$keysText = "[`n  // one key of the person`n  { `"key`": `"ctrl+alt+q`", `"command`": `"workbench.action.quickOpen`" }`n]`n"
if ($Leg -eq 'save') {
    $manifest = Join-Path $env:RUNNER_TEMP 'editor.jsonc'
    Set-Content -LiteralPath $manifest -Value '{"version":1,"apps":[{"id":"editor","driver":"flatpak","refs":{"linux":"com.vscodium.codium"}}]}'
    $apply = Invoke-Cli apply --manifest $manifest --no-bootstrap
    if ($apply.actions[0].status -ne 'installed') { throw 'The editor is not installed.' }
    Assert-BatNumbersLines $false
    Write-Text $batSettings $batText
    Write-Text $editorKeys $keysText
    Assert-BatNumbersLines $true
    $capture = Invoke-Cli capture --only 'VSCodium,bat' --out $saved
    foreach ($module in 'apps.bat', 'apps.vscodium') {
        if ($module -notin $capture.configModules.id) { throw "The save has no settings files of $module." }
    }
    Write-Host 'Saved the settings files of two apps on Linux.'
    return
}

$before = "--style=plain`n"
Write-Text $batSettings $before
$flags = @('--manifest', $saved, '--no-bootstrap', '--enable-restore')
$null = Invoke-Cli apply @flags --dry-run
Assert-Text $batSettings $before 'After a preview, the settings file of bat'
$apply = Invoke-Cli apply @flags
Assert-Text $batSettings $batText 'The settings file of bat'
Assert-Text $editorKeys $keysText 'The keyboard shortcuts of the editor'
if ($apply.staying.Count) { throw 'A settings file stayed in the save.' }
if ($IsWindows) {
    # This process still has the PATH from before the installation.
    $env:PATH = [Environment]::GetEnvironmentVariable('PATH', 'Machine') + ';' + [Environment]::GetEnvironmentVariable('PATH', 'User')
    $bat = (Get-Command bat).Source
}
Assert-BatNumbersLines $true
$null = Invoke-Cli revert
Assert-Text $batSettings $before 'After the undo, the settings file of bat'
if (Test-Path $editorKeys) { throw 'The undo left the new file of the editor.' }
Assert-BatNumbersLines $false
Write-Host "Verified the settings files from Linux and their undo on $Leg."
