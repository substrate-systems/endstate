# The round trip of apps that no package manager knows, with the packaged Endstate and the real Winget.
# It writes into the list of installed software and Program Files, so it needs a machine that nobody uses.
$ErrorActionPreference = 'Stop'
if (!$IsWindows -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') { throw 'This test changes the list of installed software, so it runs on a disposable host only.' }
[Console]::OutputEncoding = [Text.UTF8Encoding]::new()
$env:ENDSTATE_ROOT = $null
$env:ENDSTATE_STATE_ROOT = $null
Set-Location $env:RUNNER_TEMP

# Not shown here: a start of the real apps with their settings, and the same app from another installer on another computer.

$failures = [Collections.Generic.List[string]]::new()

function Confirm-That([string]$what, $expected, $seen) {
    $wanted, $got = $expected, $seen | ForEach-Object { ConvertTo-Json -InputObject $_ -Compress -Depth 8 }
    if ($wanted -ceq $got) { Write-Host "ok: $what"; return }
    Write-Host "FAILED: $what`n  expected $wanted`n  seen     $got"
    $failures.Add($what)
}

# A step that cannot end does not stop the next one, so that one run shows every fault.
function Invoke-Step([string]$name, [scriptblock]$do) {
    Write-Host "== $name"
    try { & $do } catch {
        Write-Host "FAILED: $name stopped: $_`n$($_.ScriptStackTrace)"
        $failures.Add("$name stopped")
    }
}

function Invoke-Cli {
    $log = Join-Path $env:RUNNER_TEMP 'by-hand.log'
    $out = & $cli @args --json 2> $log
    $code = $LASTEXITCODE
    $response = $out | ConvertFrom-Json
    if ($code -ne 0 -or !$response.success) {
        throw "$($args[0]) ended with $code and $($response.error | ConvertTo-Json -Compress -Depth 8)`n$(Get-Content $log -Tail 10 | Out-String)"
    }
    return $response.data
}

# The programs. Their publisher and their keys are invented, because Winget knows an app by these too.
# Each neighbour has a longer name. One key is before that of the app and one after it, so the order cannot help.
$list = @{
    machine = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall'
    machine32 = 'HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall'
    user = 'HKCU:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall'
}
$tuner = Join-Path ${env:ProgramFiles(x86)} 'MSI Afterburner'
$cursor = Join-Path $env:LOCALAPPDATA 'Programs\cursor'
$programs = [ordered]@{
    afterburner = @{ list = 'machine32'; key = 'mmm-afterburner'; name = 'MSI Afterburner 4.6.6'; version = '4.6.6'; exe = Join-Path $tuner 'MSIAfterburner.exe' }
    afterburnerBefore = @{ list = 'machine32'; key = 'aaa-afterburner-beta'; name = 'MSI Afterburner Beta 4.6.6'; version = '4.6.6' }
    afterburnerAfter = @{ list = 'machine32'; key = 'zzz-afterburner-skins'; name = 'MSI Afterburner Skins 4.6.6'; version = '4.6.6' }
    obs = @{ list = 'machine'; key = 'mmm-obs-studio'; name = 'OBS Studio'; version = '32.1.0' }
    obsBefore = @{ list = 'machine'; key = 'aaa-obs-studio-beta'; name = 'OBS Studio Beta'; version = '32.1.0' }
    obsAfter = @{ list = 'machine'; key = 'zzz-obs-studio-tools'; name = 'OBS Studio Tools'; version = '32.1.0' }
    cursor = @{ list = 'user'; key = 'mmm-cursor'; name = 'Cursor (User)'; version = '2.1.0'; exe = Join-Path $cursor 'cursor.exe' }
    vlc = @{ list = 'machine'; key = 'mmm-vlc'; name = 'VLC media player'; version = '3.0.21'; noMaker = $true }
}
$apps = 'afterburner', 'obs', 'cursor'
$neighbours = 'afterburnerBefore', 'afterburnerAfter', 'obsBefore', 'obsAfter'

function Add-Program([string]$id) {
    $program = $programs[$id]
    $path = Join-Path $list[$program.list] $program.key
    New-Item -Path $path -Force | Out-Null
    $values = @{ DisplayName = $program.name; DisplayVersion = $program.version; UninstallString = '"C:\Example Works\uninstall.exe"' }
    if (!$program.noMaker) { $values.Publisher = 'Example Works' }
    if ($program.exe) {
        New-Item -ItemType Directory -Force -Path (Split-Path $program.exe) | Out-Null
        Copy-Item -LiteralPath (Join-Path $env:SystemRoot 'System32\where.exe') -Destination $program.exe -Force
        $values.InstallLocation = Split-Path $program.exe
        $values.DisplayIcon = $program.exe
    }
    foreach ($name in $values.Keys) { New-ItemProperty -Path $path -Name $name -Value $values[$name] -PropertyType String -Force | Out-Null }
}

function Remove-Program([string]$id) { Remove-Item -LiteralPath (Join-Path $list[$programs[$id].list] $programs[$id].key) -Recurse -Force }

# The settings. Each text differs between the save and the change.
$watched = [ordered]@{
    config = Join-Path $tuner 'MSIAfterburner.cfg'
    profile = Join-Path $tuner 'Profiles\ordinary.cfg'
    card = Join-Path $tuner 'Profiles\VEN_10DE&DEV_0000.cfg'
    obs = Join-Path $env:APPDATA 'obs-studio\user.ini'
    cursor = Join-Path $env:APPDATA 'Cursor\User\settings.json'
}
$saved = @{
    config = "[Settings]`r`nExample=saved`r`n"
    profile = "[Profile]`r`nExample=saved`r`n"
    card = "[Card]`r`nExample=saved`r`n"
    obs = "[BasicWindow]`r`nSysTrayEnabled=false`r`n"
    cursor = '{"editor.tabSize":3,"editor.wordWrap":"on","workbench.colorTheme":"Example"}'
}
$changed = @{
    config = "[Settings]`r`nExample=changed on this machine`r`n"
    profile = "[Profile]`r`nExample=changed on this machine`r`n"
    card = "[Card]`r`nExample=changed on this machine`r`n"
    obs = "[BasicWindow]`r`nSysTrayEnabled=true`r`n"
    cursor = '{"editor.tabSize":8,"editor.wordWrap":"off"}'
}

function Set-Settings($texts) {
    foreach ($id in $watched.Keys) {
        New-Item -ItemType Directory -Force -Path (Split-Path $watched[$id]) | Out-Null
        [IO.File]::WriteAllBytes($watched[$id], [Text.Encoding]::UTF8.GetBytes($texts[$id]))
    }
}

# Get-Settings gives the files as they are, so that a mark of the encoding or another line end counts too.
function Get-Settings {
    $files = [ordered]@{}
    foreach ($id in $watched.Keys) {
        $files[$id] = if (Test-Path -LiteralPath $watched[$id]) { [Text.Encoding]::Latin1.GetString([IO.File]::ReadAllBytes($watched[$id])) } else { 'no file' }
    }
    $files['folder'] = (@(Get-ChildItem -LiteralPath $tuner -Recurse -File | ForEach-Object Name | Sort-Object) -join ', ')
    return $files
}

function Expect-Settings($texts, $but = @{}) {
    $files = [ordered]@{}
    foreach ($id in $watched.Keys) { $files[$id] = if ($but.ContainsKey($id)) { $but[$id] } else { $texts[$id] } }
    $files['folder'] = (@('MSIAfterburner.cfg', 'MSIAfterburner.exe', 'ordinary.cfg', 'VEN_10DE&DEV_0000.cfg' | Sort-Object) -join ', ')
    return $files
}

# Read-Save gives the files and the preferences of the apps in a save, by what is in the file itself.
Add-Type -AssemblyName System.IO.Compression.FileSystem
function Read-Save([string]$path) {
    $archive = [IO.Compression.ZipFile]::OpenRead($path)
    try {
        $text = {
            param($entry)
            $reader = [IO.StreamReader]::new($entry.Open(), [Text.Encoding]::Latin1)
            try { $reader.ReadToEnd() } finally { $reader.Dispose() }
        }
        $manifest = & $text ($archive.GetEntry('manifest.jsonc')) | ConvertFrom-Json
        $held = [ordered]@{ apps = @($manifest.apps.id) }
        $places = @{ config = '^configs/msi-afterburner[^/]*/(.+/)?MSIAfterburner\.cfg$'; profile = '^configs/msi-afterburner[^/]*/(.+/)?Profiles/ordinary\.cfg$'
            card = '^configs/msi-afterburner[^/]*/(.+/)?Profiles/VEN_[^/]*\.cfg$'; cursor = '^configs/cursor[^/]*/(.+/)?settings\.json$' }
        foreach ($id in $places.Keys) { $held[$id] = @($archive.Entries | Where-Object FullName -Match $places[$id] | ForEach-Object { & $text $_ }) -join ' and ' }
        $held.preferences = @($manifest.settings | Where-Object moduleId -In 'apps.obs-studio', 'apps.cursor', 'apps.vlc' |
            ForEach-Object { "$($_.appId): $($_.moduleId) $($_.id) = $($_.value | ConvertTo-Json -Compress)" } | Sort-Object)
        return $held
    } finally { $archive.Dispose() }
}

$source = Join-Path $env:RUNNER_TEMP 'distribution'
$cli = Join-Path $source 'endstate.exe'
$install = Invoke-Cli bootstrap
if ('catalog' -notin $install.catalogInstalled) { throw 'Bootstrap missed the catalogue.' }
$cli = Join-Path $install.installPath 'lib/endstate.exe'
foreach ($place in @($watched.Values) + $tuner + $cursor) { if (Test-Path -LiteralPath $place) { throw "Expected a machine without $place." } }

foreach ($id in $programs.Keys) { Add-Program $id }
$env:PATH += ";$cursor" # the check of the Cursor module looks for its command
Set-Settings $saved
$ids = @{}
foreach ($name in $programs.Keys) { $ids[$name] = $programs[$name].key }
$chosen = @(($apps + $neighbours) | ForEach-Object { $ids[$_] }) -join ','
$ours = @('apps.msi-afterburner', 'apps.obs-studio', 'apps.cursor')
$save = Join-Path $env:RUNNER_TEMP 'by-hand.endstate'
$updated = Join-Path $env:RUNNER_TEMP 'by-hand-updated.endstate'
$similar = Join-Path $env:RUNNER_TEMP 'similar.endstate'
$arrived = Join-Path $env:RUNNER_TEMP 'similar-updated.endstate'
$preferences = @("$($ids.cursor): apps.cursor editor.tabSize = 3", "$($ids.cursor): apps.cursor editor.wordWrap = `"on`"", "$($ids.obs): apps.obs-studio tray.show = false")

Invoke-Step '1. Winget has no package for these programs' {
    foreach ($program in $programs.Values) {
        $out = winget list --name $program.name --exact --accept-source-agreements --disable-interactivity | Out-String
        $row = @($out -split "`r?`n" | Where-Object { $_.Contains($program.name) }) -join ' / '
        Confirm-That "Winget lists $($program.name) as an entry without a package" $true ($row -match '\sARP\\' -and $row -notmatch '\swinget\s*$')
        if ($row -notmatch '\sARP\\') { Write-Host "  Winget said: $out" }
    }
}

Invoke-Step '2. A whole save has the files and the preferences' {
    $watch = [Diagnostics.Stopwatch]::StartNew()
    $capture = Invoke-Cli capture --WithConfig --out $save --events jsonl
    Write-Host ('The capture took {0:n1} seconds.' -f $watch.Elapsed.TotalSeconds)
    $owners = [ordered]@{}
    foreach ($name in $apps + $neighbours) {
        $row = @($capture.appsIncluded | Where-Object manifestId -EQ $ids[$name])
        $owners[$name] = if ($row.Count -eq 1) { @($row[0].moduleIds) -join ' ' } else { "$($row.Count) rows" }
    }
    Confirm-That 'each app has its module, and a neighbour has none, whatever key comes first' ([ordered]@{ afterburner = 'apps.msi-afterburner'; obs = 'apps.obs-studio'; cursor = 'apps.cursor'
            afterburnerBefore = ''; afterburnerAfter = ''; obsBefore = ''; obsAfter = '' }) $owners
    $holds = Read-Save $save
    Confirm-That 'the save has the files of MSI Afterburner, also the one of the graphics card' @($saved.config, $saved.profile, $saved.card) @($holds.config, $holds.profile, $holds.card)
    Confirm-That 'the save has the file of Cursor' $saved.cursor $holds.cursor
    Confirm-That 'the save has the preferences of Cursor and OBS Studio with their apps' $preferences $holds.preferences
    Confirm-That 'the program without a maker has no entry' $false ($ids.vlc -in $holds.apps)
    $said = @($capture.warnings | Where-Object { $_.moduleId -in $ours + 'apps.vlc' } | ForEach-Object { "$($_.code) $($_.moduleId)" })
    Confirm-That 'the save warns about the program without a maker, and about none of the others' @('app_identity_unavailable apps.vlc') $said
    $kept = @(($capture.configModules | Where-Object id -EQ 'apps.msi-afterburner').keptOnly)
    Confirm-That 'the save says that it keeps the file of the graphics card and never sets it' @($true, $true) @(($kept.Count -eq 1 -and $kept[0].saved), ("$($kept.message)" -match 'keeps it and never sets it'))
}

# Only these programs, so that a setup changes nothing else on the machine.
function Invoke-Setup { Invoke-Cli apply --manifest $save --enable-restore --only $chosen }

function Get-Preferences($result) {
    $rows = [ordered]@{}
    foreach ($row in $result.settings | Sort-Object moduleId, id) { $rows["$($row.appId): $($row.id)"] = "$($row.status) $($row.reason)".Trim() }
    return $rows
}

Invoke-Step '3. A setup gives files and preferences back, and an undo takes them away' {
    Set-Settings $changed
    $before = Get-Settings
    $apply = Invoke-Setup
    $rows = @($apply.actions | ForEach-Object { "$($_.id) $($_.status) $($_.reason)" } | Sort-Object)
    Confirm-That 'every program is there, and nothing installs' @($chosen -split ',' | Sort-Object | ForEach-Object { "$_ present already_installed" }) $rows
    Confirm-That 'files and preferences are back, and the file of the graphics card was not touched' (Expect-Settings $saved @{ card = $changed.card }) (Get-Settings)
    $given = Get-Preferences $apply
    Confirm-That 'the setup wrote the preference of OBS Studio' 'applied' $given["$($ids.obs): tray.show"]
    Confirm-That 'no neighbour got a preference' @() @($apply.settings | Where-Object { $_.appId -in @($neighbours | ForEach-Object { $ids[$_] }) } | ForEach-Object id)
    Confirm-That 'the setup says that the file of the graphics card stays in the save' $true ('apps.msi-afterburner kept_only' -in @($apply.staying | ForEach-Object { "$($_.moduleId) $($_.reason)" }))
    $check = Invoke-Cli verify --manifest $save --only $chosen
    Confirm-That 'verify looks at each program and each preference' @(7, 3) @('app', 'setting' | ForEach-Object { @($check.results | Where-Object type -EQ $_).Count })
    # The save also has settings of Windows that the setup of these programs leaves out, so verify skips those.
    Confirm-That 'verify passes' @() @($check.results | Where-Object { $_.status -ne 'pass' -and ($_.status -ne 'skipped' -or $_.type -in 'app', 'setting' -or
                "$($_.ref) $($_.message)" -match 'afterburner|obs-studio|\bcursor\b') } | ForEach-Object { "$($_.type) $($_.id) $($_.status) $($_.reason) $($_.message)" })
    $null = Invoke-Cli rollback --run-id $apply.stateRunId --enable-restore --confirm
    $null = Invoke-Cli revert
    Confirm-That 'the undo brings back every byte of before' $before (Get-Settings)
}

Invoke-Step '4. Preferences wait for their app' {
    Remove-Program obs
    Remove-Item -LiteralPath $watched.obs
    $without = Get-Preferences (Invoke-Setup)
    Confirm-That 'without the app the preference is not applied, although two neighbours are there' 'skipped setting_owner_unavailable' $without["$($ids.obs): tray.show"]
    Confirm-That 'nothing wrote the settings of the missing app' 'no file' (Get-Settings).obs
    Add-Program obs
    $with = Get-Preferences (Invoke-Setup)
    Confirm-That 'with the app the same setup applies the preference' 'applied' $with["$($ids.obs): tray.show"]
    Confirm-That 'the settings of the app have the saved value' $true ((Get-Settings).obs -match '(?m)^SysTrayEnabled\s*=\s*false\s*$')
}

Invoke-Step '5. An update keeps the settings of an app when only similar programs are here' {
    Set-Settings $changed
    Remove-Program obs
    Remove-Program afterburner
    $update = Invoke-Cli capture --WithConfig --update --manifest $save --out $updated --events jsonl
    $holds = Read-Save $updated
    Confirm-That 'the files of MSI Afterburner are as saved, not as left on the machine' @($saved.config, $saved.profile, $saved.card) @($holds.config, $holds.profile, $holds.card)
    Confirm-That 'the preference of OBS Studio is as saved, and Cursor has its settings of now' @("$($ids.cursor): apps.cursor editor.tabSize = 8", "$($ids.cursor): apps.cursor editor.wordWrap = `"off`"",
        "$($ids.obs): apps.obs-studio tray.show = false") $holds.preferences
    Confirm-That 'the apps that are gone stay in the save' @($true, $true) @(($ids.obs -in $holds.apps), ($ids.afterburner -in $holds.apps))
    $said = @($update.warnings | Where-Object moduleId -In $ours | ForEach-Object { "$($_.code) $($_.moduleId)" } | Sort-Object)
    Confirm-That 'the update says once for each app that its settings stayed, and nothing about Cursor' @('setting_owner_unavailable apps.msi-afterburner', 'setting_owner_unavailable apps.obs-studio') $said
    $takers = @($update.appsIncluded | Where-Object { $_.manifestId -in @($neighbours | ForEach-Object { $ids[$_] }) -and (@($_.moduleIds) + @($_.settingIds) | Where-Object { $_ }) } | ForEach-Object manifestId)
    Confirm-That 'no neighbour took the settings over' @() $takers
}

Invoke-Step '6. The real app arrives from Winget beside a similar program' { # the entry of the app is gone since step 5
    # The app is no invented entry here: an update adds no new entry while a package of the machine does not say which ones it has.
    $ofObs = { param($path) @((Read-Save $path).preferences | Where-Object { $_.Contains('apps.obs-studio') }) }
    Set-Settings $changed
    $null = Invoke-Cli capture --WithConfig --out $similar --events jsonl
    Confirm-That 'without the app, a new save has the preference with the similar program' @("$($ids.obsBefore): apps.obs-studio tray.show = true") @(& $ofObs $similar)
    $out = winget install --id OBSProject.OBSStudio --exact --source winget --silent --accept-package-agreements --accept-source-agreements --disable-interactivity | Out-String
    if ($LASTEXITCODE -ne 0) { throw "Winget did not install OBS Studio: $out" }
    Set-Settings $saved
    $update = Invoke-Cli capture --WithConfig --update --manifest $similar --out $arrived --events jsonl
    $row = @($update.appsIncluded | Where-Object id -EQ 'OBSProject.OBSStudio')
    Confirm-That 'the update has the app of Winget with its module' @('apps.obs-studio') @($row | ForEach-Object { @($_.moduleIds) -join ' ' })
    $id = "$($row.manifestId)"
    Confirm-That 'the update has the preference of now with the app itself' @("${id}: apps.obs-studio tray.show = false") @(& $ofObs $arrived)
    Confirm-That 'the update warns about nothing of OBS Studio' @() @($update.warnings | Where-Object moduleId -EQ 'apps.obs-studio' | ForEach-Object { "$($_.code)" })
    Remove-Program obsBefore
    Remove-Program obsAfter
    Set-Settings $changed
    $given = Get-Preferences (Invoke-Cli apply --manifest $arrived --enable-restore --only $id)
    Confirm-That 'a setup gives the app its preference, and no similar program is here' 'applied' $given["${id}: tray.show"]
    Confirm-That 'the settings of the app have the value of the update' $true ((Get-Settings).obs -match '(?m)^SysTrayEnabled\s*=\s*false\s*$')
}

if ($failures.Count) { throw "$($failures.Count) checks failed: $($failures -join '; ')" }
Write-Host 'Verified the round trip of apps installed by hand.'
