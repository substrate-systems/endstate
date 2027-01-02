# Lock a save on Windows and on Linux, and open both on Windows, Linux and macOS, also with another age program.
#   save: install an editor, change its settings, save and lock. Leaves from-<system>.endstate in RUNNER_TEMP.
#   open: refuse both locked saves without the password and with a wrong one. Then open them, and set them up
#         where this test has the editor, which is not on macOS. On Windows and Linux also try the places for
#         an opened save. locked-save-two-accounts.sh does that on macOS.
#   log:  look for the password in the output of all the other jobs of this run.
# Run each leg on a fresh machine. Only the locked saves go from one to the next.
param([Parameter(Mandatory)][ValidateSet('save', 'open', 'log')][string]$Leg)
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false # a refusal is an answer here
if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or ($Leg -eq 'save' -and $IsMacOS)) {
    throw 'This test installs software and writes settings. It runs only on a hosted runner of the right system.'
}

# Invented for this test, and only invented settings are behind it. A terminal or a log can garble the last
# word, so each search is for the first ones.
$searched = 'quaylight kettlemoss 94'
$password = "$searched brücke"
$finished = "Locked save, leg $Leg, finished."

function Assert-NoPassword($text, $what) {
    if ($text.Contains($searched, [StringComparison]::OrdinalIgnoreCase)) { throw "The password is in $what." }
}

if ($Leg -eq 'log') {
    $api = "repos/$env:GITHUB_REPOSITORY/actions"
    $answer = gh api "$api/runs/$env:GITHUB_RUN_ID/jobs?per_page=100"
    if ($LASTEXITCODE) { throw 'The jobs of this run are not known.' }
    $jobs = @(($answer | ConvertFrom-Json).jobs | Where-Object { $_.status -eq 'completed' -and $_.conclusion -ne 'skipped' })
    $searchedJobs = 0
    foreach ($job in $jobs) {
        # A log can come a moment after the end of its job.
        foreach ($try in 1..12) {
            # The program of GitHub refuses a log with colours in it, so this asks the service itself.
            $text = [string](Invoke-RestMethod "$env:GITHUB_API_URL/$api/jobs/$($job.id)/logs" -Headers @{ Authorization = "Bearer $env:GH_TOKEN" } -SkipHttpErrorCheck)
            Assert-NoPassword $text "the output of $($job.name)"
            $whole = $text -match 'Locked save, leg \w+, finished\.'
            if ($whole) { break }
            Start-Sleep -Seconds 10
        }
        Write-Host "No password in the $($whole ? 'whole' : 'known') output of $($job.name)."
        if ($whole) { $searchedJobs++ }
    }
    # A job that failed or did not run has no last line, and a search of nothing finds nothing.
    if ($searchedJobs -ne 5) { throw "Only $searchedJobs of the five jobs before this one have a whole output." }
    return
}

# Gives the answer of the engine, also a refusal. $typed goes to standard input.
function Get-Answer($typed, [string[]]$arguments) {
    Write-Host "Running $($arguments[0])"
    $errors = Join-Path $env:RUNNER_TEMP 'errors.txt'
    $out = ($typed | & $cli @arguments --json 2>$errors) -join "`n"
    $code = $LASTEXITCODE
    Assert-NoPassword ($out + (Get-Content -LiteralPath $errors -Raw)) "the output of $($arguments[0])"
    $answer = $out | ConvertFrom-Json
    if (($code -eq 0) -ne $answer.success) { throw "$($arguments[0]) ended with $code, and its answer says otherwise." }
    return $answer
}

function Invoke-Cli {
    $answer = Get-Answer $null $args
    if (!$answer.success) { throw "$($args[0]) failed: $($answer.error.code)" }
    return $answer.data
}

function Assert-Refused($answer, $code, $what) {
    if ($answer.success -or $answer.error.code -ne $code) { throw "$what gave '$($answer.error.code)' and not $code." }
}

function Get-Names($folder) { @(Get-ChildItem -LiteralPath $folder -Force | ForEach-Object Name | Sort-Object) -join "`n" }

# The installer can start the editor, and Endstate writes no settings of an editor that runs.
function Stop-Editor {
    if ($IsWindows) { Get-Process -Name VSCodium -ErrorAction SilentlyContinue | Stop-Process -Force }
}

function Assert-Settings($want, $what) {
    $got = Get-Content -LiteralPath $preference -Raw | ConvertFrom-Json
    foreach ($name in $want.Keys) {
        if ($got.$name -ne $want[$name]) { throw "$what has $name = '$($got.$name)' and not '$($want[$name])'." }
    }
}

# Who can read a file: on Windows the accounts with an entry, else the mode, and on macOS also the access list.
function Get-Readers($path) {
    if ($IsWindows) {
        $entries = (Get-Acl -LiteralPath $path).GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier])
        return @($entries.IdentityReference.Value | Sort-Object -Unique) -join ' '
    }
    $mode = [string][IO.File]::GetUnixFileMode($path)
    if (!$IsMacOS) { return $mode }
    return (@($mode) + @(/bin/ls -le $path | Select-Object -Skip 1)) -join ' '
}

# Only this person, and on Windows also the system and the administrators.
function Get-PrivateReaders {
    if (!$IsWindows) { return [string][IO.UnixFileMode]'UserRead, UserWrite' }
    return @('S-1-5-18', 'S-1-5-32-544', [Security.Principal.WindowsIdentity]::GetCurrent().User.Value | Sort-Object -Unique) -join ' '
}

# A new folder whose ordinary files everybody can read. Else the rights of the opened save show nothing.
function New-OpenFolder {
    $folder = (New-Item -ItemType Directory -Path (Join-Path $env:RUNNER_TEMP 'opened')).FullName
    if ($IsWindows) { icacls $folder /grant '*S-1-1-0:(OI)(CI)R' | Out-Null }
    elseif ($IsMacOS) { /bin/chmod +a 'everyone allow read,file_inherit' $folder }
    else { chmod 755 $folder }
    if ($LASTEXITCODE) { throw 'The folder did not get its rights.' }
    $ordinary = Join-Path $folder 'ordinary'
    [IO.File]::WriteAllText($ordinary, '')
    if ((Get-Readers $ordinary) -eq (Get-PrivateReaders)) { throw 'An ordinary file is private in this folder, so the test shows nothing.' }
    return $folder
}

# Opens a locked save without Endstate.
#   Linux:   age of the distribution, at a terminal.
#   macOS:   rage of Homebrew, at a terminal. It shares no code with Endstate, while age is made with the same library.
#   Windows: age of WinGet with the plugin that comes with it and takes a password without a terminal. The question
#            of age itself is not tried there: it needs a console with a person, or a program that plays one.
function Open-WithoutEndstate($locked, $out) {
    $env:AGE_PASSPHRASE = $password
    try {
        if ($IsWindows) {
            $said = age -d -j batchpass -o $out $locked 2>&1
        } else {
            $env:PINENTRY_PROGRAM = '' # rage then asks at the terminal and in no window
            $typist = Join-Path $env:RUNNER_TEMP 'typist.exp'
            # expect shows nothing of the terminal, because the password can be there for a moment.
            Set-Content -LiteralPath $typist -Value @'
log_user 0
set timeout 120
lassign $argv program locked out
spawn -noecho $program -d -o $out $locked
expect {
  -nocase "passphrase" { send -- "$env(AGE_PASSPHRASE)\r" }
  eof { exit 98 }
  timeout { exit 97 }
}
expect {
  eof { exit [lindex [wait] 3] }
  timeout { exit 96 }
}
'@
            $said = expect -f $typist ($IsMacOS ? 'rage' : 'age') $locked $out 2>&1
        }
        $code = $LASTEXITCODE
    } finally {
        Remove-Item Env:AGE_PASSPHRASE
    }
    $said = $said -join "`n"
    Assert-NoPassword $said 'the output of the other program'
    if ($code) { throw "The other program did not open the save ($code). $said" }
}

# The locked file shows nothing of the save: no name of a file in it, no part of a ZIP, no app and no setting.
function Assert-Unreadable($locked, $ordinary) {
    $plain = [Text.Encoding]::Latin1.GetString([IO.File]::ReadAllBytes($ordinary))
    $hidden = [Text.Encoding]::Latin1.GetString([IO.File]::ReadAllBytes($locked))
    if (!$hidden.StartsWith("age-encryption.org/v1`n-> scrypt ", [StringComparison]::Ordinal)) { throw 'The locked save does not start as a file of age with a password.' }
    $archive = [IO.Compression.ZipFile]::OpenRead($ordinary)
    try { $inside = @($archive.Entries.FullName) + "PK$([char]3)$([char]4)" } finally { $archive.Dispose() }
    if ($inside.Count -lt 2) { throw 'The ordinary save is empty.' }
    foreach ($text in $inside) {
        if (!$plain.Contains($text, [StringComparison]::Ordinal)) { throw 'The search does not find a name that is in the ordinary save.' }
    }
    foreach ($text in $inside + 'VSCodium' + 'editor.fontSize' + 'editor.wordWrap') {
        if ($hidden.Contains($text, [StringComparison]::OrdinalIgnoreCase)) { throw "The locked save shows '$text'." }
    }
}

# No password comes in, so another refusal shows that the engine asked for it first.
function Assert-NoPlace($locked, $folder) {
    Write-Host "An opened save in $folder"
    Assert-Refused (Get-Answer $null 'unlock', '--from', $locked, '--out', (Join-Path $folder 'opened.endstate')) 'MANIFEST_WRITE_FAILED' $folder
    if (Get-ChildItem -LiteralPath $folder -Force -Filter '*endstate*') { throw "The refusal left something in $folder." }
}

# A disk that knows no rights, directly and behind a link, is refused. So is a network folder. The folders of an
# ordinary person work.
function Test-Places($locked) {
    $link = Join-Path $env:RUNNER_TEMP 'link'
    if ($IsWindows) {
        $target = (New-Item -ItemType Directory -Path (Join-Path $env:RUNNER_TEMP 'shared')).FullName
        $share = "\\localhost\$($target.Replace(':', '$'))"
        foreach ($kind in 'exfat', 'fat32') {
            $steps = Join-Path $env:RUNNER_TEMP 'diskpart.txt'
            $image = Join-Path $env:RUNNER_TEMP "$kind.vhd"
            Set-Content -LiteralPath $steps -Value "create vdisk file=`"$image`" maximum=128", 'attach vdisk', 'create partition primary', "format fs=$kind quick", 'assign letter=S'
            diskpart /s $steps | Out-Host
            if ($LASTEXITCODE -or (Get-Volume -DriveLetter S).FileSystem -ne $kind) { throw "There is no disk with $kind." }
            New-Item -ItemType Junction -Path $link -Target 'S:\' | Out-Null
            Assert-NoPlace $locked 'S:\'
            Assert-NoPlace $locked $link
            [IO.Directory]::Delete($link)
            Set-Content -LiteralPath $steps -Value "select vdisk file=`"$image`"", 'detach vdisk'
            diskpart /s $steps | Out-Host
            if ($LASTEXITCODE) { throw "The disk with $kind stays." }
        }
        New-Item -ItemType SymbolicLink -Path $link -Target $share | Out-Null
        Assert-NoPlace $locked $share
        Assert-NoPlace $locked $link
        $works = $HOME, $env:TEMP, [Environment]::GetFolderPath('MyDocuments'), $env:LOCALAPPDATA
    } else {
        $disk = Join-Path $env:RUNNER_TEMP 'disk'
        New-Item -ItemType Directory -Path $disk | Out-Null
        New-Item -ItemType SymbolicLink -Path $link -Target $disk | Out-Null
        truncate -s 64M "$disk.img" && mkfs.vfat "$disk.img" && sudo mount -o "loop,uid=$(id -u)" "$disk.img" $disk | Out-Host
        if ($LASTEXITCODE) { throw 'There is no disk with FAT.' }
        Assert-NoPlace $locked $disk
        Assert-NoPlace $locked $link
        # Here only this person gets in, whatever the disk knows.
        sudo umount $disk && sudo mount -o "loop,uid=$(id -u),umask=077" "$disk.img" $disk
        if ($LASTEXITCODE) { throw 'The disk with FAT is not closed to others.' }
        $works = $HOME, '/tmp', '/dev/shm', $disk
    }
    foreach ($folder in $works) {
        Write-Host "An opened save in $folder"
        $opened = Join-Path $folder 'opened.endstate'
        $answer = Get-Answer $password 'unlock', '--from', $locked, '--out', $opened
        if (!$answer.success) { throw "unlock failed: $($answer.error.code)" }
        Remove-Item -LiteralPath $opened
    }
}

$env:ENDSTATE_ROOT = $null
$env:ENDSTATE_STATE_ROOT = $null
Set-Location $env:RUNNER_TEMP
$cli = Join-Path $env:RUNNER_TEMP "distribution/endstate$($IsWindows ? '.exe' : '')"
# Each system saves values of its own, so the settings show which save was set up.
$settings = [ordered]@{
    windows = @{ 'editor.fontSize' = 17; 'editor.wordWrap' = 'on' }
    linux   = @{ 'editor.fontSize' = 19; 'editor.wordWrap' = 'bounded' }
}
if (!$IsMacOS) {
    $preference = if ($IsWindows) { Join-Path $env:APPDATA 'VSCodium/User/settings.json' }
    else { Join-Path $HOME '.var/app/com.vscodium.codium/config/VSCodium/User/settings.json' }
    if (Test-Path $preference) { throw 'Expected a computer without these settings.' }
    $install = Invoke-Cli bootstrap
    if ('catalog' -notin $install.catalogInstalled) { throw 'Bootstrap missed the catalogue.' }
    $cli = if ($IsWindows) { Join-Path $install.installPath 'lib/endstate.exe' } else { $install.shimPath }
}

if ($Leg -eq 'save') {
    $system = $IsWindows ? 'windows' : 'linux'
    $app = if ($IsWindows) { @{ id = 'editor'; refs = @{ windows = 'VSCodium.VSCodium' } } }
    else { @{ id = 'editor'; driver = 'flatpak'; refs = @{ linux = 'com.vscodium.codium' } } }
    $manifest = Join-Path $env:RUNNER_TEMP 'editor.jsonc'
    Set-Content -LiteralPath $manifest -Value (@{ version = 1; apps = @($app) } | ConvertTo-Json -Depth 5)
    $apply = Invoke-Cli apply --manifest $manifest --no-bootstrap
    if ($apply.actions.Count -ne 1 -or $apply.actions[0].status -ne 'installed') { throw 'The editor is not installed.' }
    Stop-Editor
    New-Item -ItemType Directory -Force -Path (Split-Path $preference) | Out-Null
    Set-Content -LiteralPath $preference -Value ($settings[$system] | ConvertTo-Json)

    $ordinary = Join-Path $env:RUNNER_TEMP 'ordinary.endstate'
    # Only a portable save brings settings from Linux to Windows too.
    $choice = if ($IsWindows) { '--driver', 'winget', '--only', 'vscodium-vscodium', '--exclude-store-apps' } else { '--driver', 'flatpak', '--only', 'VSCodium' }
    $saved = Invoke-Cli capture --portable --out $ordinary @choice
    foreach ($name in $settings[$system].Keys) {
        if ($saved.appsIncluded.Count -ne 1 -or $name -notin $saved.appsIncluded[0].settingIds) { throw "The save has no $name." }
    }
    $locked = Join-Path $env:RUNNER_TEMP "from-$system.endstate"
    $answer = Get-Answer $password 'lock', '--from', $ordinary, '--out', $locked
    if (!$answer.success) { throw "lock failed: $($answer.error.code)" }
    Assert-Unreadable $locked $ordinary
    Write-Host $finished
    return
}

$folder = New-OpenFolder
foreach ($system in $settings.Keys) {
    Write-Host "The save from $system"
    $locked = Join-Path $env:RUNNER_TEMP "from-$system.endstate"
    $ordinary = Join-Path $folder "$system.endstate"
    $before = Get-Names $folder
    Assert-Refused (Get-Answer $null 'plan', '--manifest', $locked) 'SAVE_LOCKED' 'plan'
    Assert-Refused (Get-Answer $null 'apply', '--manifest', $locked, '--no-bootstrap', '--enable-restore') 'SAVE_LOCKED' 'apply'
    Assert-Refused (Get-Answer "$password." 'unlock', '--from', $locked, '--out', $ordinary) 'SAVE_PASSWORD_WRONG' 'A wrong password'
    if ((Get-Names $folder) -cne $before) { throw 'A wrong password left a file.' }

    $answer = Get-Answer $password 'unlock', '--from', $locked, '--out', $ordinary
    if (!$answer.success) { throw "unlock failed: $($answer.error.code)" }
    if ((Get-Names $folder) -cne (@($before -split "`n") + "$system.endstate" | Sort-Object | Join-String -Separator "`n")) { throw 'unlock left another file than the save.' }
    $readers = Get-Readers $ordinary
    if ($readers -ne (Get-PrivateReaders)) { throw "Others can read the opened save: $readers" }

    $other = Join-Path $env:RUNNER_TEMP "other-$system.zip"
    Open-WithoutEndstate $locked $other
    if ((Get-FileHash $other).Hash -ne (Get-FileHash $ordinary).Hash) { throw 'The other program reads other bytes than Endstate.' }

    if (!$IsMacOS) {
        $null = Invoke-Cli apply --manifest $ordinary --no-bootstrap --enable-restore
        Assert-Settings $settings[$system] "The editor after the save from $system"
        Stop-Editor
    }
}
if (!$IsMacOS) { Test-Places $locked }
Write-Host $finished
