# Prints the raw output and the exit code of each call that `endstate updates` makes to Winget and
# Chocolatey, so that the fixtures of internal/driver/winget and internal/driver/chocolatey can be
# compared with a real run. It installs old packages, pins them, damages an uninstall entry and cuts
# off the package sources, so it runs only on a CI runner that is thrown away afterwards. It has no
# case for the version range of Winget ("< 2.0"), because no small package gives one reliably.
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true') { throw 'This script changes the computer. Run it only on a CI runner.' }

# Runs a program with its output in a file, as the engine does without a terminal, and shows each
# character that would otherwise be invisible.
function Show([string]$Program, [string[]]$Arguments) {
    $out, $err = (New-TemporaryFile), (New-TemporaryFile)
    $run = Start-Process $Program $Arguments -NoNewWindow -Wait -PassThru -RedirectStandardOutput $out -RedirectStandardError $err
    Write-Host ('$ {0} {1}' -f $Program, ($Arguments -join ' '))
    Write-Host ('exit code {0} (0x{0:X8})' -f $run.ExitCode)
    foreach ($file in $out, $err) {
        foreach ($line in [IO.File]::ReadAllText($file).Split("`n")) {
            Write-Host ('  |' + [regex]::Replace($line, '[\p{C}]', { param($m) '<{0:X4}>' -f [int]$m.Value[0] }))
        }
        Write-Host '  ---'
    }
}

function Show-Lists([string]$Case) {
    Write-Host "::group::$Case"
    $list = 'list', '--upgrade-available', '--include-unknown', '--source', 'winget', '--details', '--disable-interactivity'
    Show winget ($list + '--include-pinned')
    Show winget $list
    Show winget ($list -ne '--details')
    Show choco 'outdated', '--limit-output'
    Write-Host '::endgroup::'
}

# These calls prepare a case, so only their exit code matters.
function Prepare([string]$Program, [string[]]$Arguments) {
    & $Program @Arguments | Out-Null
    Write-Host ('prepared with exit code {0}: {1} {2}' -f $LASTEXITCODE, $Program, ($Arguments -join ' '))
}

Show winget '--version'
Show choco '--version'
Prepare winget 'source', 'update', '--name', 'winget', '--accept-source-agreements'
Show-Lists 'the runner as it is'

Prepare winget 'install', '--id', 'jqlang.jq', '--exact', '--version', '1.7.1', '--source', 'winget', '--accept-package-agreements', '--accept-source-agreements', '--disable-interactivity'
Prepare choco 'install', 'jq', '--version', '1.7.1', '--yes', '--no-progress'
Show-Lists 'an old version'

Prepare winget 'pin', 'add', '--id', 'jqlang.jq', '--exact', '--source', 'winget'
Prepare choco 'pin', 'add', '--name', 'jq'
Show-Lists 'an ordinary pin'
Prepare winget 'pin', 'add', '--id', 'jqlang.jq', '--exact', '--source', 'winget', '--blocking', '--force'
Show-Lists 'a blocking pin'
Prepare winget 'pin', 'remove', '--id', 'jqlang.jq', '--exact', '--source', 'winget'
Prepare choco 'pin', 'remove', '--name', 'jq'

Prepare choco 'feature', 'enable', '--name', 'useEnhancedExitCodes'
Show-Lists 'the exit codes that tell more'

# A display language counts from the next start of Winget. Compare the labels to see whether it did.
Set-WinUserLanguageList -LanguageList 'de-DE' -Force
Show-Lists 'another display language'
Set-WinUserLanguageList -LanguageList 'en-US' -Force

$entries = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\jqlang.jq_*', 'HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\jqlang.jq_*'
Get-Item $entries -ErrorAction SilentlyContinue | Remove-ItemProperty -Name DisplayVersion
Show-Lists 'an unknown version'

# Without the names of the sources there is no way to them, and the runner keeps its own connection.
# Both programs answer from a copy for some time, so that copy goes first.
Prepare winget 'source', 'reset', '--force'
Prepare choco 'cache', 'remove', '--yes'
Add-Content "$env:SystemRoot\System32\drivers\etc\hosts" "`n0.0.0.0 cdn.winget.microsoft.com`n0.0.0.0 community.chocolatey.org"
Clear-DnsClientCache
Show-Lists 'offline'
