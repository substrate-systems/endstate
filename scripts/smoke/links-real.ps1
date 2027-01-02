# Installs real programs from the links of their makers on two fresh Windows runners, as a person does it:
# the first one installs and starts them and makes the save, the second one sets it up and takes it back.
# See docs/testing/links-real.md.
param([Parameter(Mandatory)][ValidateSet('first', 'second')][string]$Leg, [Parameter(Mandatory)][string]$Folder)
$ErrorActionPreference = 'Stop'
if (!$IsWindows -or $env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') {
    throw 'This test starts programs of other people. It runs only on a GitHub runner.'
}
[Console]::OutputEncoding = [Text.UTF8Encoding]::new()

# Each address has one version. The checksum is the one of the file on the day when the program was chosen, so
# no later file under the same address is ever started. Search is the word for the two package managers.
$programs = @(
    @{ Id = 'x360ce'; Name = 'X360 Controller Emulator'; Search = 'x360ce'; Signer = 'Evaldas Jocys'; Program = 'x360ce.exe'
        Url = 'https://github.com/x360ce/x360ce/releases/download/4.34.0.0/x360ce.zip'; Page = 'https://www.x360ce.com/'
        Sum = '4d407cd3ca16e2b645ca6d1d2096d63c71501b70f31d20595811ea87c6ed973b' }
    @{ Id = 'stability-matrix'; Name = 'Stability Matrix'; Search = 'stabilitymatrix'; Signer = 'Lykos LLC'; Program = 'StabilityMatrix.exe'
        Url = 'https://github.com/LykosAI/StabilityMatrix/releases/download/v2.17.1/StabilityMatrix-win-x64.zip'; Page = 'https://lykos.ai/'
        Sum = 'd0d5ccadf80ccd4614e3656e7339059f1552be36439a0636bd5431de7b920afe' }
    @{ Id = 'ddnet'; Name = 'DDNet'; Search = 'ddnet'; Signer = ''; Program = 'DDNet-20.3-win64/DDNet.exe'
        Url = 'https://ddnet.org/downloads/DDNet-20.3-win64.zip'; Page = 'https://ddnet.org/downloads/'
        Sum = '31c3d361a237614fce1de9e1fb95d950a7ef046a5a1c82ba28c16fb564595b7c' }
    @{ Id = 'goxel'; Name = 'Goxel'; Search = 'goxel'; Signer = ''; Program = 'goxel.exe'
        Url = 'https://github.com/guillaumechereau/goxel/releases/download/v0.15.1/goxel-0.15.1-windows.zip'; Page = 'https://goxel.xyz/'
        Sum = 'd752773e3190b6c4a85bc0ed6426da05fea64e22c1655b632861aa87de15e843' }
    @{ Id = 'netradiant'; Name = 'NetRadiant Custom'; Search = 'netradiant'; Signer = ''; Program = 'radiant.exe'
        Url = 'https://github.com/Garux/netradiant-custom/releases/download/20260114/netradiant-custom-20260114-windows-x86_64.zip'
        Page = 'https://github.com/Garux/netradiant-custom'
        Sum = '25c2e14e2b0bd7a9897b2f943c8821458873c8713973f9c3d68d49f26fe79e35' }
    @{ Id = 'daggerfall-unity'; Name = 'Daggerfall Unity'; Search = 'daggerfall'; Signer = ''; Program = 'DaggerfallUnity.exe'
        Url = 'https://github.com/Interkarma/daggerfall-unity/releases/download/v1.1.1-cve-2025/dfu_windows_64bit-v1.1.1.zip'
        Page = 'https://www.dfworkshop.net/'
        Sum = 'b4eb2620cdf31f973ed1105d06be8a31f21796915d65c253a93eeb02cb1d64bd' }
    @{ Id = 'porymap'; Name = 'Porymap'; Search = 'porymap'; Signer = ''; Program = 'porymap.exe'
        Url = 'https://github.com/huderlem/porymap/releases/download/6.3.1/porymap-windows.zip'; Page = 'https://huderlem.github.io/porymap/'
        Sum = '71eae8f1cd00ed1701fe53e0ede8d2e946f7d9436a66ab3a641870fffb6f8f9a' }
    # Large, with many programs. Chocolatey has a package of it.
    @{ Id = 'meshroom'; Name = 'Meshroom'; Search = 'meshroom'; Signer = ''; Program = 'Meshroom-2026.1.0/Meshroom.exe'
        Url = 'https://github.com/alicevision/Meshroom/releases/download/v2026.1.0/Meshroom-2026.1.0-windows-full.zip'; Page = 'https://alicevision.org/'
        Sum = 'ce975e507852f73d5e8e342939bdf7721f53062061c5756ad13f7686789a1fed' }
)
# The same file also through Explorer: one program with a signature and two without.
$compared = 'x360ce', 'ddnet', 'porymap'
# So many have to go the whole way. A runner has no graphics card, so some of the others end at their start. They
# show what the answer no does.
$wholeWay = 6
# Mesa draws without a graphics card. A program that ends without it and runs with it ended for lack of graphics.
$mesa = @{ Url = 'https://github.com/pal1000/mesa-dist-win/releases/download/26.3.3/mesa3d-26.3.3-release-msvc.7z'
    Sum = '13e1eac06eae95235d9fc539479e76249aae620073db2a9f3724c25a4d92f48c' }

Add-Type -TypeDefinition @'
using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
using System.Text;
public static class Desktop {
    delegate bool Callback(IntPtr window, IntPtr unused);
    [DllImport("user32.dll")] static extern bool EnumWindows(Callback callback, IntPtr unused);
    [DllImport("user32.dll")] static extern bool EnumChildWindows(IntPtr parent, Callback callback, IntPtr unused);
    [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr window, out uint process);
    [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr window);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetWindowTextW(IntPtr window, StringBuilder text, int size);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetClassNameW(IntPtr window, StringBuilder text, int size);
    // The title of each window of a process, and the words in it when it is a plain message.
    public static List<string> Windows(int id) {
        var found = new List<string>();
        EnumWindows((window, unused) => {
            uint owner;
            GetWindowThreadProcessId(window, out owner);
            if (owner != id || !IsWindowVisible(window) || Text(window) == "") return true;
            var said = Text(window);
            var kind = new StringBuilder(64);
            GetClassNameW(window, kind, kind.Capacity);
            if (kind.ToString() == "#32770") EnumChildWindows(window, (child, none) => {
                if (Text(child) != "") said += " / " + Text(child).Replace("\r", " ").Replace("\n", " ");
                return true;
            }, IntPtr.Zero);
            found.Add(said);
            return true;
        }, IntPtr.Zero);
        return found;
    }
    static string Text(IntPtr window) {
        var text = new StringBuilder(1024);
        GetWindowTextW(window, text, text.Capacity);
        return text.ToString();
    }
}
'@

$faults = [Collections.Generic.List[string]]::new()
function Assert-That([bool]$holds, [string]$what) {
    if ($holds) { Write-Host "  ok: $what" } else { $faults.Add($what); Write-Host "  FAULT: $what" }
}

# Invoke-Cli gives the whole answer, also of a command that refuses.
function Invoke-Cli {
    $answer = (& $cli @args --json) -join "`n" | ConvertFrom-Json
    if (!$answer) { throw "endstate $($args[0]) gave no answer." }
    if (!$answer.success) { Write-Host "  endstate $($args[0..1]): $($answer.error.code) $($answer.error.detail.reason): $($answer.error.message)" }
    return $answer
}

function Invoke-Good {
    $answer = Invoke-Cli @args
    if (!$answer.success) { throw "endstate $($args[0..1]) failed: $($answer.error.message)" }
    return $answer.data
}

# Get-Files gives the checksum of each file below a folder.
function Get-Files([string]$root) {
    $files = @{}
    foreach ($file in Get-ChildItem -LiteralPath $root -Recurse -File -Force) {
        $files[[IO.Path]::GetRelativePath($root, $file.FullName)] = (Get-FileHash -LiteralPath $file.FullName).Hash
    }
    return $files
}

# Get-Marks gives the mark of a file from the internet of each file below a folder, or nothing.
function Get-Marks([string]$root) {
    $marks = @{}
    foreach ($file in Get-ChildItem -LiteralPath $root -Recurse -File -Force) {
        $marks[[IO.Path]::GetRelativePath($root, $file.FullName)] =
            Get-Content -LiteralPath $file.FullName -Stream Zone.Identifier -Raw -ErrorAction SilentlyContinue
    }
    return $marks
}

function Get-Running([string]$root) {
    return @(Get-Process | Where-Object { $_.Path -and $_.Path.StartsWith("$root\", 'OrdinalIgnoreCase') })
}

function Stop-Programs([string]$root) {
    foreach ($try in 1..20) {
        $running = Get-Running $root
        if (!$running) { return }
        $running | Stop-Process -Force -ErrorAction SilentlyContinue
        Start-Sleep -Milliseconds 500
    }
    throw "A program of $root does not end."
}

# Get-Entry finds what the person clicks in the start menu.
function Get-Entry([string]$name) {
    return Get-ChildItem ([Environment]::GetFolderPath('Programs')) -Recurse -Filter '*.lnk' | Where-Object BaseName -EQ $name | Select-Object -First 1
}

# Start-Program starts an app from the start menu and says what is there after some seconds. Windows can ask first
# about a file from the internet. The person says yes then, and here the variable stands for this yes.
function Start-Program([string]$name, [string]$root) {
    $entry = Get-Entry $name
    if (!$entry) { return @{ Up = $false; Said = 'no entry in the start menu' } }
    $click = "Start-Process -FilePath '$($entry.FullName.Replace("'", "''"))'"
    $asked = ''
    $asker = Start-Process pwsh -ArgumentList '-NoProfile', '-Command', "`"$click`"" -PassThru
    $end = (Get-Date).AddSeconds(25)
    while (!(Get-Running $root) -and (Get-Date) -lt $end) { Start-Sleep -Milliseconds 300 }
    if (!(Get-Running $root)) {
        $words = @(if (!$asker.HasExited) { [Desktop]::Windows($asker.Id) }) -join ' | '
        $asked = if ($words) { "Windows asked first: $words" } else { 'nothing came at the first click' }
        Stop-Process -Id $asker.Id -Force -ErrorAction SilentlyContinue
        $env:SEE_MASK_NOZONECHECKS = '1'
        try { $asker = Start-Process pwsh -ArgumentList '-NoProfile', '-Command', "`"$click`"" -PassThru } finally { $env:SEE_MASK_NOZONECHECKS = $null }
    }
    $windows, $end = @(), (Get-Date).AddSeconds(60)
    while (!$windows -and (Get-Date) -lt $end) {
        Start-Sleep -Seconds 1
        $windows = @(Get-Running $root | ForEach-Object { [Desktop]::Windows($_.Id) })
    }
    Start-Sleep -Seconds 10 # a program that ends soon after its start did not start
    $running = Get-Running $root
    $windows = @($running | ForEach-Object { [Desktop]::Windows($_.Id) })
    $said = if (!$running) { 'it ended again' } elseif ($windows) { "window: $($windows -join ' | ')" } else { 'a process without a window' }
    if ($asked) { $said += " ($asked)" }
    return @{ Up = $running.Count -gt 0; Said = $said }
}

# Start-Direct starts a program without the shell, which keeps its exit code and what it writes.
function Start-Direct([string]$file, [string]$root, [int]$seconds) {
    $out, $problems = (Join-Path $env:RUNNER_TEMP 'program-out.txt'), (Join-Path $env:RUNNER_TEMP 'program-problems.txt')
    $process = Start-Process $file -WorkingDirectory (Split-Path $file) -RedirectStandardOutput $out -RedirectStandardError $problems -PassThru
    $null = $process.Handle # else the exit code is gone with the process
    $windows, $end = @(), (Get-Date).AddSeconds($seconds)
    while (!$windows -and !$process.HasExited -and (Get-Date) -lt $end) {
        Start-Sleep -Seconds 1
        $windows = @(Get-Running $root | ForEach-Object { [Desktop]::Windows($_.Id) })
    }
    Start-Sleep -Seconds 10
    $windows = @(Get-Running $root | ForEach-Object { [Desktop]::Windows($_.Id) })
    $said = if ($process.HasExited) { 'exit code 0x{0:X8}' -f $process.ExitCode } else { "it runs, window: $($windows -join ' | ')" }
    Stop-Programs $root
    Write-Host "  $said"
    Get-Content $out, $problems -Tail 15 -ErrorAction SilentlyContinue | ForEach-Object { Write-Host "    it wrote: $_" }
    return $said
}

# Get-Cause finds out why a program ended: its exit code, its last words, what Windows wrote into its event log,
# and whether it runs with a driver that draws without a graphics card. Nothing here changes what the trial expects.
function Get-Cause($program, [string]$root, [datetime]$since) {
    $file = Join-Path $root $program.Program
    Write-Host '  once more, without the shell:'
    $alone = Start-Direct $file $root 60
    Get-WinEvent -FilterHashtable @{ LogName = 'Application'; StartTime = $since } -ErrorAction SilentlyContinue |
        Where-Object { $_.Message -match [regex]::Escape((Split-Path $file -Leaf)) } | Select-Object -First 3 |
        ForEach-Object { Write-Host "    event log: $(($_.Message -split "`r?`n" | Select-Object -First 9) -join ' ')" }
    $drivers = Join-Path $env:RUNNER_TEMP 'mesa'
    if (!(Test-Path $drivers)) {
        curl.exe --fail --location --silent --show-error --output "$drivers.7z" $mesa.Url
        if ($LASTEXITCODE -or (Get-FileHash "$drivers.7z").Hash -ne $mesa.Sum) { throw 'The driver without a graphics card did not come.' }
        $null = 7z x "$drivers.7z" "-o$drivers" -y
        if ($LASTEXITCODE) { throw "7z ended with $LASTEXITCODE" }
    }
    $beside = Split-Path $file
    $added = @('opengl32.dll', 'libgallium_wgl.dll' | Where-Object { !(Test-Path (Join-Path $beside $_)) })
    $added | ForEach-Object { Copy-Item (Join-Path $drivers "x64/$_") $beside }
    $env:GALLIUM_DRIVER = 'llvmpipe'
    try {
        Write-Host '  once more, with a driver that draws without a graphics card:'
        $drawn = Start-Direct $file $root 120
    }
    finally {
        $env:GALLIUM_DRIVER = $null
        $added | ForEach-Object { Remove-Item (Join-Path $beside $_) -Force -ErrorAction SilentlyContinue }
    }
    return "${alone}; with Mesa: $drawn"
}

function Get-Save([string]$path) {
    $zip = [IO.Compression.ZipFile]::OpenRead($path)
    try {
        $reader = [IO.StreamReader]::new($zip.GetEntry('manifest.jsonc').Open())
        try { return $reader.ReadToEnd() | ConvertFrom-Json } finally { $reader.Dispose() }
    }
    finally { $zip.Dispose() }
}

# Find-Package says under which names the two package managers have a program today.
function Find-Package([string]$word) {
    $found = @()
    foreach ($field in '--id', '--name') {
        $lines = winget search $field $word --source winget --accept-source-agreements --disable-interactivity 2>&1 | ForEach-Object { "$_" }
        $none = $LASTEXITCODE -eq -1978335212 # no package
        if ($LASTEXITCODE -and !$none) { $found += "Winget did not answer ($LASTEXITCODE)" }
        elseif (!$none) { $found += $lines | Where-Object { $_ -match [regex]::Escape($word) } | ForEach-Object { "Winget: $_" } }
    }
    $lines = choco search $word --limit-output 2>&1 | ForEach-Object { "$_" }
    if ($LASTEXITCODE -notin 0, 2) { $found += "Chocolatey did not answer ($LASTEXITCODE)" }
    $found += $lines | Where-Object { ($_ -split '\|')[0] -match [regex]::Escape($word) } | ForEach-Object { "Chocolatey: $_" }
    if (!$found) { return 'none' }
    return ($found | Select-Object -Unique) -join '; '
}

# Compare-WithExplorer unpacks the same file as a person does it: a file with the mark that a browser gives a
# download, unpacked by the shell of Windows. Then it compares each file and its mark with the folder of Endstate.
function Compare-WithExplorer($program, [string]$installed) {
    $place = New-Item -ItemType Directory (Join-Path $env:RUNNER_TEMP "explorer/$($program.Id)")
    $file, $target = (Join-Path $place 'download.zip'), (New-Item -ItemType Directory (Join-Path $place 'unpacked'))
    curl.exe --fail --location --silent --show-error --output $file $program.Url
    if ($LASTEXITCODE) { throw "curl ended with $LASTEXITCODE" }
    if ((Get-FileHash $file).Hash -ne $program.Sum) { throw 'The file for Explorer is another one.' }
    Set-Content -LiteralPath $file -Stream Zone.Identifier -Value "[ZoneTransfer]`r`nZoneId=3`r`nReferrerUrl=$($program.Page)`r`nHostUrl=$($program.Url)"
    $endstate = Get-Marks $installed
    $shell = New-Object -ComObject Shell.Application
    $shell.NameSpace("$target").CopyHere($shell.NameSpace("$file").Items(), 0x614) # no questions, and no window for a fault
    $end = (Get-Date).AddMinutes(8)
    do {
        $before = (Get-ChildItem $target -Recurse -File -Force | Measure-Object Length -Sum)
        Start-Sleep -Seconds 4
        $now = (Get-ChildItem $target -Recurse -File -Force | Measure-Object Length -Sum)
    } until (($now.Count -ge $endstate.Count -and $now.Sum -eq $before.Sum) -or (Get-Date) -gt $end)
    $explorer = Get-Marks $target
    $mine, $theirs = (Get-Files $installed), (Get-Files $target)
    Assert-That ($mine.Count -eq $theirs.Count -and !($theirs.Keys | Where-Object { $mine[$_] -ne $theirs[$_] })) "$($program.Name): Explorer and Endstate unpack the same $($mine.Count) files"
    $marked = @($explorer.Keys | Where-Object { $explorer[$_] -match 'ZoneId=3' })
    $weaker = @($explorer.Keys | Where-Object { $explorer[$_] -match 'ZoneId=3' -and $endstate[$_] -notmatch 'ZoneId=3' })
    $all = @($endstate.Keys | Where-Object { $endstate[$_] -match 'ZoneId=3' })
    Assert-That ($marked.Count -gt 0) "$($program.Name): Explorer marks $($marked.Count) of $($explorer.Count) files"
    Assert-That ($weaker.Count -eq 0 -and $all.Count -eq $endstate.Count) "$($program.Name): Endstate marks $($all.Count) of $($endstate.Count) files, and each one that Explorer marks"
    Write-Host "  mark of Explorer: $(("$($explorer[($program.Program -replace '/', '\')])" -split "`r?`n") -join ' ')"
    Write-Host "  mark of Endstate: $(("$($endstate[($program.Program -replace '/', '\')])" -split "`r?`n") -join ' ')"
    return "Explorer $($marked.Count), Endstate $($all.Count) of $($endstate.Count)"
}

# Test-Refusal checks that a removal is refused for this reason, and that the app stays.
function Test-Refusal($name, [int]$number, [string]$root, [string]$reason) {
    $answer = Invoke-Cli links remove "$number"
    Assert-That (!$answer.success -and $answer.error.detail.reason -eq $reason) "${name}: a removal is refused with $reason"
    Assert-That ((Test-Path $root) -and (Get-Entry $name)) "${name}: the folder and the entry stay after $reason"
}

function Remove-App($name, [int]$number, [string]$root) {
    $gone = Invoke-Good links remove "$number"
    Assert-That ($gone.apps[0].status -eq 'removed' -and !(Test-Path $root) -and !(Get-Entry $name) -and (Test-Path $gone.apps[0].folder)) "${name}: the removal moves the folder and the entry aside"
}

function Write-Table($rows) {
    $columns = $rows[0].Keys
    $lines = @("| $($columns -join ' | ') |", "|$('---|' * $columns.Count)")
    foreach ($row in $rows) { $lines += "| $(($columns | ForEach-Object { "$($row[$_])" -replace '\|', '/' }) -join ' | ') |" }
    $lines | ForEach-Object { Write-Host $_; $_ } | Out-File $env:GITHUB_STEP_SUMMARY -Append -Encoding utf8
}

$env:ENDSTATE_ROOT = $null
$env:ENDSTATE_STATE_ROOT = $null
$null = New-Item -ItemType Directory -Force $Folder
$cli = Join-Path $env:RUNNER_TEMP 'distribution/endstate.exe'
$cli = Join-Path (Invoke-Good bootstrap).installPath 'lib/endstate.exe'
$apps = Join-Path $env:LOCALAPPDATA 'Programs/Endstate Apps' | ForEach-Object { [IO.Path]::GetFullPath($_) }
Assert-That (!(Test-Path $apps)) 'the computer has no app from a link yet'
$save = Join-Path $Folder 'save.endstate'
$rows = @()

if ($Leg -eq 'first') {
    $added = @()
    foreach ($program in $programs) {
        Write-Host "::group::$($program.Name)"
        $row = [ordered]@{ Program = $program.Name; 'In a package manager' = ''; Signature = ''; Start = ''; 'Why it ended' = ''; Answer = ''; Marks = '' }
        try {
            $row['In a package manager'] = Find-Package $program.Search
            $look = Invoke-Good links look $program.Url
            Assert-That ($look.sha256 -eq $program.Sum -and $look.programs -contains $program.Program) "$($program.Name): the look gives the checksum and the program, one of $($look.programs.Count)"
            $look = Invoke-Good links look $program.Url --program $program.Program
            Write-Host "  $($look.message)"
            $row.Signature = "$($look.signature) $($look.signer)"
            Assert-That ($null -ne $look.signer -and $look.signer -ceq $program.Signer) "$($program.Name): the look names the publisher '$($program.Signer)'"
            $new = (Invoke-Good links add $program.Url --id $program.Id --name $program.Name --sha256 $look.sha256 --program $look.program "--signer=$($look.signer)" --page $program.Page).apps[0]
            Write-Host "  $($new.message)"
            $root = $new.folder
            Assert-That ($new.status -eq 'installed' -and (Test-Path (Join-Path $root $program.Program))) "$($program.Name): the app is at its place"
            $added += @{ Program = $program; Number = $new.number; Root = $root; Up = $false }
            if ($program.Id -in $compared) { $row.Marks = Compare-WithExplorer $program $root }
            $files = Get-Files $root

            $since = Get-Date
            $start = Start-Program $program.Name $root
            $row.Start, $added[-1].Up = $start.Said, $start.Up
            Write-Host "  start: $($start.Said)"
            if (!$start.Up) { Write-Host "  shown: $($program.Name) ended, so its answer is no" }
            if ($start.Up) { Test-Refusal $program.Name $new.number $root 'app_running' }
            Stop-Programs $root
            $after = Get-Files $root
            $own = @($after.Keys | Where-Object { $after[$_] -ne $files[$_] }) + @($files.Keys | Where-Object { !$after.ContainsKey($_) })
            if ($own) { Write-Host "  the program wrote, changed or deleted in its folder: $(($own | Select-Object -First 8) -join ', ')" }

            # A file that somebody holds, as an editor or a scanner does.
            $held = [IO.File]::Open((Join-Path $root $program.Program), 'Open', 'Read', 'Read')
            try { Test-Refusal $program.Name $new.number $root 'link_not_moved' } finally { $held.Dispose() }

            $row.Answer = if ($start.Up) { 'yes' } else { 'no' }
            $null = Invoke-Good links answer "$($new.number)" $row.Answer
            if (!$start.Up) {
                try { $row['Why it ended'] = Get-Cause $program $root $since }
                catch { Write-Host "  why it ended stays open: $_"; $row['Why it ended'] = 'unknown' }
                Stop-Programs $root
            }
        }
        catch { Assert-That $false "$($program.Name): $_" }
        $rows += $row
        Write-Host '::endgroup::'
    }

    $up = @($added | Where-Object { $_.Up })
    Assert-That ($up.Count -ge $wholeWay) "$($up.Count) programs started, and at least $wholeWay have to"

    try {
        $ids = ($added | ForEach-Object { $_.Program.Id }) -join ','
        $null = Invoke-Good capture --only $ids --out $save
        $saved = (Get-Save $save).apps
        foreach ($app in $added) {
            $row = $saved | Where-Object id -EQ $app.Program.Id
            $link = $row.download
            $right = $link.url -ceq $app.Program.Url -and $link.sha256 -eq $app.Program.Sum -and $link.program -ceq $app.Program.Program -and $link.signer -ceq $app.Program.Signer
            Assert-That ($row -and $row.manual.launch -ceq $app.Program.Page -and $right -eq $app.Up) "$($app.Program.Name): the save has its page, and its link: $($app.Up)"
        }
        # No for an app that started, in a save of the whole computer.
        $no = $added | Where-Object { $_.Program.Id -eq 'netradiant' }
        $null = Invoke-Good links answer "$($no.Number)" no
        $whole = Join-Path $env:RUNNER_TEMP 'whole.endstate'
        $answer = Invoke-Good capture --out $whole
        $row = (Get-Save $whole).apps | Where-Object id -EQ $no.Program.Id
        $warning = $answer.warnings | Where-Object ref -EQ $no.Program.Id
        Write-Host "  after no, the save has: $($row | ConvertTo-Json -Compress -Depth 5)"
        Write-Host "  and the answer says: $($warning.message)"
        Assert-That ($row -and !$row.download -and $row.manual.launch -ceq $no.Program.Page -and !("$($row | ConvertTo-Json -Depth 5)").Contains($no.Program.Url)) 'after no, the save has the page and not the link'
        Assert-That ($warning.code -eq 'link_not_started') 'after no, the answer says why'
        $null = Invoke-Good links answer "$($no.Number)" $(if ($no.Up) { 'yes' } else { 'no' })
    }
    catch { Assert-That $false "the save: $_" }

    foreach ($app in $added) {
        try { Remove-App $app.Program.Name $app.Number $app.Root } catch { Assert-That $false "$($app.Program.Name): $_" }
    }
}
else {
    $saved = (Get-Save $save).apps
    $linked = @($saved | Where-Object download)
    Assert-That ($linked.Count -ge $wholeWay) "the save of the other computer has $($linked.Count) links in $($saved.Count) apps, and at least $wholeWay have to be there"
    $plan = @((Invoke-Good plan --manifest $save).actions | Where-Object link)
    Assert-That ($plan.Count -eq $linked.Count -and !($plan | Where-Object { $_.link.state -ne 'can_install' })) 'plan offers each link'
    $none = Invoke-Good rebuild --from $save --no-bootstrap --confirm
    Assert-That (!(Test-Path $apps) -and !($none.apply.actions | Where-Object { $_.link -and $_.reason -ne 'link_not_approved' })) 'without the approval nothing comes'

    # What the person ticks, out of the answer of plan.
    $approved = Join-Path $env:RUNNER_TEMP 'approved.json'
    ConvertTo-Json -InputObject @($plan | ForEach-Object { [ordered]@{ id = $_.id; name = $_.displayName; url = $_.link.url; sha256 = $_.link.sha256; program = $_.link.program; version = $_.link.version; signer = "$($_.link.signer)"; page = "$($_.link.page)" } }) | Set-Content $approved
    $built = Invoke-Good rebuild --from $save --links $approved --no-bootstrap --confirm
    $number = @{}
    foreach ($app in (Invoke-Good links).apps) { $number[$app.id] = $app }
    foreach ($app in $linked) {
        Write-Host "::group::$($app.displayName)"
        $row = [ordered]@{ Program = $app.displayName; Installed = ''; Start = ''; 'Own files' = ''; Undo = '' }
        try {
            $action = $built.apply.actions | Where-Object id -EQ $app.id
            $row.Installed = "$($action.status) $($action.reason)".Trim()
            Write-Host "  $($action.message)"
            $root = $number[$app.id].folder
            Assert-That ($action.status -eq 'installed' -and $root -and (Test-Path (Join-Path $root $app.download.program))) "$($app.displayName): rebuild installs it"
            $files = Get-Files $root
            $start = Start-Program $app.displayName $root
            $row.Start = $start.Said
            Write-Host "  start: $($start.Said)"
            Assert-That $start.Up "$($app.displayName): it runs on the second computer"
            Stop-Programs $root
            $after = Get-Files $root
            $own = @($after.Keys | Where-Object { $after[$_] -ne $files[$_] }) + @($files.Keys | Where-Object { !$after.ContainsKey($_) })
            $row['Own files'] = $own.Count
            if ($own) { Write-Host "  the program wrote, changed or deleted in its folder: $(($own | Select-Object -First 8) -join ', ')" }
        }
        catch { Assert-That $false "$($app.displayName): $_" }
        $rows += $row
        Write-Host '::endgroup::'
    }

    try {
        $undo = Invoke-Good rollback --confirm
        foreach ($app in $undo.links) {
            $row = $rows | Where-Object { $_.Program -eq $app.name }
            $row.Undo = "$($app.status) $($app.reason)".Trim()
            Write-Host "  $($app.name): $($app.message)"
            $want = if ($row['Own files']) { 'kept' } else { 'removed' }
            Assert-That ($app.status -eq $want) "$($app.name): the undo of the run leaves it $want"
            if ($app.status -eq 'kept') {
                Remove-App $app.name $app.number $number[$app.id].folder
                $row.Undo += ', then links remove'
            }
        }
        Assert-That ($undo.links.Count -eq $linked.Count) 'the undo speaks of each app'
        $left = @(Get-ChildItem $apps -Force | Where-Object Name -NE 'Removed')
        Assert-That ($left.Count -eq 0) "nothing is left at the places of the apps: $($left.Name -join ', ')"
    }
    catch { Assert-That $false "the undo: $_" }
}

if ($rows) { Write-Table $rows }
if ($faults) {
    Write-Host "$($faults.Count) faults:"
    $faults | ForEach-Object { Write-Host "  $_"; "- FAULT: $_" } | Out-File $env:GITHUB_STEP_SUMMARY -Append -Encoding utf8
    exit 1
}
Write-Host 'Every point holds.'
