# Carry settings files of real apps from one Linux computer to a second one and to Windows, and see that
# each answer names the settings that do not come.
# Run each leg on a fresh machine. The two saves are the only things that go from one to the next.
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

# The settings files of a module that are in the archive $save. configModules of the answer also has the modules
# of which the capture found no file.
function Get-SavedFiles($save, $module) {
    $archive = [IO.Compression.ZipFile]::OpenRead($save)
    try { $archive.Entries.FullName | Where-Object { $_.StartsWith("configs/$module/") -and !$_.EndsWith('/') } }
    finally { $archive.Dispose() }
}

# The one warning about apps of a save without their settings, or with a part of them, names $app.
function Assert-Missing($answer, $app, $what) {
    $said = @($answer.warnings | Where-Object code -eq 'settings_files_in_part')
    if ($said.Count -ne 1 -or !$said[0].message.Contains($app)) { throw "$what does not name $app." }
}

# No app lacks settings, so the warning is absent.
function Assert-NothingMissing($answer, $what) {
    if ($answer.warnings | Where-Object code -eq 'settings_files_in_part') { throw "$what names an app, and no settings are missing." }
}

# The warning about a program that this computer lacks is there for the tasks of the editor, or for nothing.
function Assert-MissingProgram($answer, $want, $what) {
    $said = @($answer.warnings | Where-Object code -eq 'file_names_other_system')
    $found = $said.Count -eq 1 -and $said[0].moduleId -eq 'apps.vscodium' -and $said[0].path -like '*tasks.json'
    if ($want ? !$found : $said.Count) { throw "$what names a missing program: expected $want." }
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
$named = Join-Path $env:RUNNER_TEMP 'named.endstate' # with apps of which settings stay behind
Set-Location $env:RUNNER_TEMP
if ($IsWindows) {
    $cli = Join-Path $distribution 'endstate.exe'
    $batSettings = Join-Path $env:APPDATA 'bat/config'
    $editor = Join-Path $env:APPDATA 'VSCodium/User'
} else {
    $cli = Join-Path $distribution 'endstate'
    $bat = 'batcat' # the name of the command in the packages of Debian and Ubuntu
    $batSettings = Join-Path $HOME '.config/bat/config'
    $editor = Join-Path $HOME '.var/app/com.vscodium.codium/config/VSCodium/User'
}
$editorKeys = Join-Path $editor 'keybindings.json'
$editorTasks = Join-Path $editor 'tasks.json'
if ((Test-Path $batSettings) -or (Test-Path $editorKeys) -or (Test-Path $editorTasks)) { throw 'Expected a computer without these settings.' }
$install = Invoke-Cli bootstrap
if ('catalog' -notin $install.catalogInstalled) { throw 'Bootstrap missed the catalogue.' }
$cli = if ($IsWindows) { Join-Path $install.installPath 'lib/endstate.exe' } else { $install.shimPath }

$batText = "--style=numbers`n--decorations=always`n"
$keysText = "[`n  // one key of the person`n  { `"key`": `"ctrl+alt+q`", `"command`": `"workbench.action.quickOpen`" }`n]`n"
$program = '/opt/settings-test/bin/git' # on no computer, while each of them has git in another folder
$tasksText = "{`n  `"version`": `"2.0.0`",`n  `"tasks`": [{ `"label`": `"look`", `"type`": `"process`", `"command`": `"$program`" }]`n}`n"
if ($Leg -eq 'save') {
    $manifest = Join-Path $env:RUNNER_TEMP 'editor.jsonc'
    $flatpaks = 'com.vscodium.codium', 'com.sublimehq.SublimeText', 'org.claws_mail.Claws-Mail'
    $apps = foreach ($ref in $flatpaks) { @{ id = $ref; driver = 'flatpak'; refs = @{ linux = $ref } } }
    Set-Content -LiteralPath $manifest -Value (@{ version = 1; apps = @($apps) } | ConvertTo-Json -Depth 5)
    $apply = Invoke-Cli apply --manifest $manifest --no-bootstrap
    if (@($apply.actions | Where-Object status -eq 'installed').Count -ne $flatpaks.Count) { throw 'A Flatpak is not installed.' }
    Assert-BatNumbersLines $false
    Write-Text $batSettings $batText
    Write-Text $editorKeys $keysText
    Write-Text $editorTasks $tasksText
    Assert-BatNumbersLines $true
    $capture = Invoke-Cli capture --only 'VSCodium,bat' --out $saved
    foreach ($module in 'bat', 'vscodium') {
        if (!(Get-SavedFiles $saved $module)) { throw "The save has no settings files of $module." }
    }
    # The extensions of VSCodium are in the list of the save, so nothing of the two apps is missing.
    Assert-NothingMissing $capture 'The save'

    # The person uses the snap of Sublime Text, and the Flatpak is there unused. The module of Claws Mail knows
    # no place on Linux. A person reads both names, and no settings are lost without a word.
    Write-Text (Join-Path $HOME '.config/sublime-text/Packages/User/Preferences.sublime-settings') "{ `"tab_size`": 5 }`n"
    $ids = @{}
    foreach ($row in & flatpak list --app --columns=application,name) {
        $ref, $name = $row -split "`t"
        $ids[$ref] = $name
    }
    $capture = Invoke-Cli capture --only "bat,$($ids['com.sublimehq.SublimeText']),$($ids['org.claws_mail.Claws-Mail'])" --out $named
    $unread = @($capture.warnings | Where-Object { $_.code -eq 'setting_owner_unavailable' -and !$_.moduleId })
    if ($unread.Count -ne 1 -or !$unread[0].message.Contains('Sublime Text')) { throw 'The save does not name the settings beside the unused Flatpak.' }
    if (Get-SavedFiles $named 'sublime-text') { throw 'The save has settings of the unused Flatpak.' }
    Assert-Missing $capture 'Claws Mail' 'The save'
    Write-Host 'Saved the settings files of two apps on Linux.'
    return
}

$before = "--style=plain`n"
Write-Text $batSettings $before
# Nothing of the second save is installed here. Each answer names both apps whose settings stayed.
$plan = Invoke-Cli plan --manifest $named
$preview = Invoke-Cli apply --manifest $named --no-bootstrap --dry-run
foreach ($app in 'Claws Mail', 'Sublime Text') {
    Assert-Missing $plan $app 'The plan'
    Assert-Missing $preview $app 'The preview'
}

$flags = @('--manifest', $saved, '--no-bootstrap', '--enable-restore')
if (!$IsWindows) {
    # The path in the tasks of the editor counts, and not the git of another folder.
    $git = (Get-Command git).Source
    & sudo install -D $git $program
    if ($LASTEXITCODE) { throw 'The test program was not placed.' }
    Assert-MissingProgram (Invoke-Cli apply @flags --dry-run) $false 'With the program, the preview'
    & sudo rm $program
    if ($LASTEXITCODE -or !(Get-Command git)) { throw 'The test program was not removed.' }
}
$preview = Invoke-Cli apply @flags --dry-run
Assert-Text $batSettings $before 'After a preview, the settings file of bat'
$apply = Invoke-Cli apply @flags
Assert-Text $batSettings $batText 'The settings file of bat'
Assert-Text $editorKeys $keysText 'The keyboard shortcuts of the editor'
Assert-Text $editorTasks $tasksText 'The tasks of the editor'
Assert-NothingMissing $apply 'The apply'
if (!$IsWindows) {
    Assert-MissingProgram $preview $true 'The preview'
    Assert-MissingProgram $apply $true 'The apply'
}
if ($apply.staying.Count) { throw 'A settings file stayed in the save.' }
if ($IsWindows) {
    # This process still has the PATH from before the installation.
    $env:PATH = [Environment]::GetEnvironmentVariable('PATH', 'Machine') + ';' + [Environment]::GetEnvironmentVariable('PATH', 'User')
    $bat = (Get-Command bat).Source
}
Assert-BatNumbersLines $true
$null = Invoke-Cli revert
Assert-Text $batSettings $before 'After the undo, the settings file of bat'
if ((Test-Path $editorKeys) -or (Test-Path $editorTasks)) { throw 'The undo left a new file of the editor.' }
Assert-BatNumbersLines $false
Write-Host "Verified the settings files from Linux and their undo on $Leg."
