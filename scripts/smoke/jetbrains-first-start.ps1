# Starts a real JetBrains IDE for the first time on a fresh Windows runner, with and without a
# settings folder that is already there. See docs/testing/jetbrains-first-start.md.
param([Parameter(Mandatory)][string]$Ide, [Parameter(Mandatory)][string]$Evidence)
$ErrorActionPreference = 'Stop'
if (!$IsWindows -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') {
    throw 'This test removes the JetBrains folders of the account. It runs only on a GitHub runner.'
}

Add-Type -AssemblyName System.Windows.Forms, System.Drawing
Add-Type -TypeDefinition @'
using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
using System.Text;
public static class Desktop {
    delegate bool Callback(IntPtr window, IntPtr unused);
    [DllImport("user32.dll")] static extern bool EnumWindows(Callback callback, IntPtr unused);
    [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr window, out uint process);
    [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr window);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetWindowTextW(IntPtr window, StringBuilder text, int size);
    [DllImport("user32.dll")] static extern bool PostMessageW(IntPtr window, uint message, IntPtr first, IntPtr second);
    public static List<IntPtr> Windows(int id) {
        var found = new List<IntPtr>();
        EnumWindows((window, unused) => {
            uint owner;
            GetWindowThreadProcessId(window, out owner);
            if (owner == id && IsWindowVisible(window) && Title(window) != "") found.Add(window);
            return true;
        }, IntPtr.Zero);
        return found;
    }
    public static string Title(IntPtr window) {
        var text = new StringBuilder(512);
        GetWindowTextW(window, text, text.Capacity);
        return text.ToString();
    }
    public static void Close(IntPtr window) { PostMessageW(window, 0x0010, IntPtr.Zero, IntPtr.Zero); }
}
'@

# The files are at the top of the zip file or in one folder in it.
$Ide = (Get-ChildItem $Ide -Recurse -Depth 1 -Filter 'product-info.json' | Select-Object -First 1).DirectoryName
$info = Get-Content (Join-Path $Ide 'product-info.json') -Raw | ConvertFrom-Json
$launcher = Join-Path $Ide ($info.launch | Where-Object { $_.os -eq 'Windows' } | Select-Object -First 1).launcherPath
$roaming = Join-Path $env:APPDATA 'JetBrains'
$local = Join-Path $env:LOCALAPPDATA 'JetBrains'
$folder = Join-Path $roaming $info.dataDirectoryName
$log = Join-Path $local "$($info.dataDirectoryName)/log/idea.log"
if ((Test-Path $roaming) -or (Test-Path $local)) { throw 'Expected a computer that no JetBrains IDE has used.' }

# JetBrains names these two for tests on GitHub: github.com/JetBrains/intellij-ui-test-robot,
# ui-test-example/README.md. Without them the agreement window waits for a person.
$env:IJ_JAVA_OPTIONS = '-Djb.privacy.policy.text=<!--999.999--> -Djb.consents.confirmation.enabled=false'

New-Item -ItemType Directory -Force $Evidence | Out-Null
$text = Join-Path $env:RUNNER_TEMP 'example.txt'
Set-Content $text 'One line of an example.'

$settings = [ordered]@{
    'options/windows/keymap.xml' = @'
<application>
  <component name="KeymapManager">
    <active_keymap name="Example keys" />
  </component>
</application>
'@
    'keymaps/Example keys.xml'   = @'
<keymap version="1" name="Example keys" parent="$default">
  <action id="Exit">
    <keyboard-shortcut first-keystroke="ctrl alt shift F12" />
  </action>
</keymap>
'@
    'options/editor-font.xml'    = @'
<application>
  <component name="DefaultFont">
    <option name="VERSION" value="1" />
    <option name="FONT_SIZE" value="37" />
    <option name="FONT_SIZE_2D" value="37.0" />
  </component>
</application>
'@
    'options/code.style.schemes.xml' = @'
<application>
  <component name="CodeStyleSchemeSettings">
    <option name="CURRENT_SCHEME_NAME" value="Example style" />
  </component>
</application>
'@
    'codestyles/Example style.xml' = @'
<code_scheme name="Example style" version="173">
  <option name="RIGHT_MARGIN" value="77" />
</code_scheme>
'@
}
# One value of each file. The IDE may write a file again in its own form, so the test looks for the
# value, and takes the keys of a shortcut in each order. It may leave out FONT_SIZE or FONT_SIZE_2D and add decimals.
$kept = @{
    'options/windows/keymap.xml' = 'active_keymap name="Example keys"'
    'keymaps/Example keys.xml'   = '"(?=[^"]*ctrl)(?=[^"]*alt)(?=[^"]*shift)[^"]*\bf12"'
    'options/editor-font.xml'    = 'name="FONT_SIZE(_2D)?" value="37(\.0+)?"'
    'options/code.style.schemes.xml' = 'name="CURRENT_SCHEME_NAME" value="Example style"'
    'codestyles/Example style.xml' = 'name="RIGHT_MARGIN" value="77"'
}

function Add-Settings($target) {
    foreach ($file in $settings.Keys) {
        $path = Join-Path $target $file
        New-Item -ItemType Directory -Force (Split-Path $path) | Out-Null
        [IO.File]::WriteAllText($path, $settings[$file])
    }
}

# The IDE looks at the age of options/other.xml, not at that of our files.
function Add-Older($days) {
    $older = Join-Path $roaming 'PyCharmCE2025.2'
    Add-Settings $older
    $used = Join-Path $older 'options/other.xml'
    [IO.File]::WriteAllText($used, '<application />')
    (Get-Item $used).LastWriteTime = (Get-Date).AddDays(-$days)
}

function Save-Screen($name) {
    $area = [Windows.Forms.SystemInformation]::VirtualScreen
    $picture = [Drawing.Bitmap]::new($area.Width, $area.Height)
    $pen = [Drawing.Graphics]::FromImage($picture)
    try {
        $pen.CopyFromScreen($area.Location, [Drawing.Point]::Empty, $area.Size)
        $picture.Save((Join-Path $Evidence "$name.png"))
    } catch {
        Write-Host "No picture of ${name}: $($_.Exception.Message)"
    } finally {
        $pen.Dispose()
        $picture.Dispose()
    }
}

# Starts the IDE and waits until its windows stay the same for 30 seconds.
function Start-Ide($name, [string[]]$arguments) {
    if (Test-Path $log) { Remove-Item $log }
    $options = @{ FilePath = $launcher; PassThru = $true }
    if ($arguments) { $options.ArgumentList = $arguments }
    $process = Start-Process @options
    $null = $process.Handle # Without this, ExitCode stays empty.
    $titles = ''
    $same = 0
    for ($wait = 0; $wait -lt 300 -and $same -lt 30 -and !$process.HasExited; $wait += 2) {
        Start-Sleep 2
        $now = ([Desktop]::Windows($process.Id) | ForEach-Object { [Desktop]::Title($_) }) -join ' | '
        $same = if ($now -and $now -eq $titles) { $same + 2 } else { 0 }
        $titles = $now
    }
    # The console of the runner lies over the window.
    if (!$process.HasExited) { $null = (New-Object -ComObject WScript.Shell).AppActivate($process.Id) }
    Start-Sleep 2
    Save-Screen $name
    return @{ Process = $process; Titles = $titles }
}

# Asks each window to close, as a click on its cross does, until the IDE has ended.
function Stop-Ide($process) {
    for ($try = 0; $try -lt 12; $try++) {
        if ($process.HasExited) { return $true }
        foreach ($window in [Desktop]::Windows($process.Id)) { [Desktop]::Close($window) }
        if ($process.WaitForExit(10000)) { return $true }
    }
    $process.Kill($true)
    $process.WaitForExit()
    return $false
}

function Get-Files($root) {
    if (!(Test-Path $root)) { return @() }
    return @(Get-ChildItem $root -Recurse -File | ForEach-Object {
        [IO.Path]::GetRelativePath($root, $_.FullName).Replace('\', '/')
    } | Sort-Object)
}

function Test-Log($pattern) { return (Test-Path $log) -and [bool](Select-String $log -Pattern $pattern -SimpleMatch -Quiet) }

function Test-Kept($file) {
    $path = Join-Path $folder $file
    return (Test-Path $path) -and (Get-Content $path -Raw) -match $kept[$file]
}

# Keeps our files as the IDE left them, and names those whose value is gone.
function Save-Lost($name) {
    foreach ($file in $kept.Keys) {
        $path = Join-Path $folder $file
        if (Test-Path $path) {
            $copy = Join-Path $Evidence "$name/$file"
            New-Item -ItemType Directory -Force (Split-Path $copy) | Out-Null
            Copy-Item $path $copy
        }
    }
    return @($kept.Keys | Where-Object { !(Test-Kept $_) } | Sort-Object) -join ', '
}

$cases = [ordered]@{
    # As a restore would leave it.
    'folder-with-marker' = {
        Add-Settings $folder
        [IO.File]::WriteAllText((Join-Path $folder 'migrate.config'), 'merge-configs')
    }
    # As the engine 2.39.0 leaves it for PyCharm Professional.
    'folder-alone'       = { Add-Settings $folder }
    # A person who installs the IDE and has nothing.
    'no-folder'          = {}
    # A restore that also brought the settings of another JetBrains IDE.
    'marker-and-another' = {
        Add-Settings $folder
        [IO.File]::WriteAllText((Join-Path $folder 'migrate.config'), 'merge-configs')
        Add-Settings (Join-Path $roaming 'WebStorm2026.3')
    }
    # A restore into the folder of an older version, used last week and 200 days ago.
    'older-in-use'       = { Add-Older 7 }
    'older-unused'       = { Add-Older 200 }
}

$results = [ordered]@{}
foreach ($case in $cases.Keys) {
    Write-Host "::group::$case"
    foreach ($old in $roaming, $local) { if (Test-Path $old) { Remove-Item $old -Recurse -Force } }
    & $cases[$case]

    $first = Start-Ide "$case-1"
    $result = [ordered]@{
        'Windows of the first start'                     = $first.Titles
        'Skipped the first steps ("Will skip the config import")' = Test-Log 'Will skip the config import'
        'Read the marker ("Custom migration option")'    = Test-Log 'Custom migration option: merge-configs'
        'Did the first steps ("entering the initial app wizard flow")' = Test-Log 'entering the initial app wizard flow'
        'Offered an import from another program'         = Test-Log 'we should show the import wizard'
    }
    $result['First start closed by itself'] = Stop-Ide $first.Process
    if (Test-Path $log) { Copy-Item $log (Join-Path $Evidence "$case-1.log") }
    $result['The marker is still there'] = Test-Path (Join-Path $folder 'migrate.config')
    $early = Join-Path $folder 'early-access-registry.txt'
    $result['New look switched on'] = (Test-Path $early) -and ((Get-Content $early -Raw) -match 'ide\.experimental\.ui\s+true')
    $result['Our values are in the files'] = @($kept.Keys | Where-Object { Test-Kept $_ }).Count
    $result['Lost after the first start'] = Save-Lost "$case-1-settings"
    $files = Get-Files $folder
    Set-Content (Join-Path $Evidence "$case-files.txt") $files
    $result['Files in the folder'] = $files.Count

    # The key that ends the IDE is in our keymap alone, so an end shows that the IDE uses the keymap.
    # The picture shows the size of the editor font.
    $second = Start-Ide "$case-2" @('-e', "`"$text`"")
    $result['Windows of the second start'] = $second.Titles
    if (!$second.Process.HasExited) {
        $shell = New-Object -ComObject WScript.Shell
        $result['The window came to the front'] = $shell.AppActivate($second.Process.Id)
        Start-Sleep 2
        $shell.SendKeys('^%+{F12}')
    }
    $result['Our key ended the IDE'] = $second.Process.WaitForExit(30000)
    $null = Stop-Ide $second.Process
    if (Test-Path $log) { Copy-Item $log (Join-Path $Evidence "$case-2.log") }
    $result['Our values are in the files after the second start'] = @($kept.Keys | Where-Object { Test-Kept $_ }).Count
    $result['Lost after the second start'] = Save-Lost "$case-2-settings"
    $results[$case] = $result
    $result.GetEnumerator() | ForEach-Object { Write-Host "$($_.Key): $($_.Value)" }
    Write-Host '::endgroup::'
}

$rows = @("# First start of $($info.name) $($info.version) ($($info.productCode), folder $($info.dataDirectoryName))", '')
$rows += "| | $($results.Keys -join ' | ') |"
$rows += "|---|$('---|' * $results.Count)"
foreach ($question in $results['no-folder'].Keys) {
    $rows += "| $question | $(($results.Values | ForEach-Object { "$($_[$question])".Replace('|', '/') }) -join ' | ') |"
}
$plain = Get-Content (Join-Path $Evidence 'no-folder-files.txt')
foreach ($case in 'folder-with-marker', 'folder-alone') {
    $rows += '', "Files that $case has and a start with no folder does not, or the other way round:", ''
    $changes = @(Compare-Object @($plain) @(Get-Content (Join-Path $Evidence "$case-files.txt")))
    $rows += $changes | ForEach-Object { "- $($_.SideIndicator -eq '=>' ? $case : 'no-folder'): ``$($_.InputObject)``" }
}
Set-Content (Join-Path $Evidence 'result.md') $rows
if ($env:GITHUB_STEP_SUMMARY) { Add-Content $env:GITHUB_STEP_SUMMARY $rows }
$results | ConvertTo-Json -Depth 4 | Set-Content (Join-Path $Evidence 'result.json')

$faults = @()
$made = $results['folder-with-marker']
if (!$made['Did the first steps ("entering the initial app wizard flow")']) { $faults += 'With the marker, the IDE did not do its first steps.' }
if (!$made['Read the marker ("Custom migration option")']) { $faults += 'The IDE did not read the marker.' }
if ($made['The marker is still there']) { $faults += 'The IDE left the marker.' }
if ($made['Offered an import from another program']) { $faults += 'With the marker, the IDE offered an import.' }
if (!$made['New look switched on']) { $faults += 'With the marker, the new look is off.' }
if ($made['Our values are in the files'] -ne $kept.Count) { $faults += 'The first start lost a setting of the save.' }
if ($made['Our values are in the files after the second start'] -ne $kept.Count) { $faults += 'The second start lost a setting of the save.' }
if (!$made['Our key ended the IDE']) { $faults += 'The IDE does not use the keymap of the save.' }
if (!$made['First start closed by itself']) { $faults += 'The IDE did not close when its windows were closed.' }
# The two controls: without them, a row above could be true for every start.
if ($results['no-folder']['Our key ended the IDE']) { $faults += 'The key ends the IDE without our keymap, so it proves nothing.' }
if (!$results['folder-alone']['Skipped the first steps ("Will skip the config import")']) { $faults += 'A folder without the marker did not skip the first steps, so the marker is not needed.' }
if ($faults) { throw ($faults -join "`n") }
