<#
.SYNOPSIS
    Seeds meaningful Directory Opus configuration for curation testing.

.DESCRIPTION
    Sets up Directory Opus configuration files with representative non-default values
    WITHOUT creating any license data. Used by the curation workflow
    to generate representative config files for module validation.

    Configures:
    - ConfigFiles/hotkeys.oxc (keyboard shortcuts)

    DOES NOT configure:
    - The main preferences and the buttons of a toolbar, which the module does not capture
    - License certificate
    - MRU/state data

.EXAMPLE
    .\seed.ps1
#>
[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'

function Write-Step {
    param([string]$Message)
    Write-Host "[SEED] $Message" -ForegroundColor Yellow
}

function Write-Pass {
    param([string]$Message)
    Write-Host "[PASS] $Message" -ForegroundColor Green
}

Write-Host ""
Write-Host "=" * 60 -ForegroundColor Cyan
Write-Host " Directory Opus Configuration Seeding (Curation Mode)" -ForegroundColor Cyan
Write-Host "=" * 60 -ForegroundColor Cyan
Write-Host ""

# ============================================================================
# PATHS
# ============================================================================
$dopusDir = Join-Path $env:APPDATA "GPSoftware\Directory Opus"
$configDir = Join-Path $dopusDir "ConfigFiles"

if (-not (Test-Path $configDir)) {
    Write-Step "Creating ConfigFiles directory..."
    New-Item -ItemType Directory -Path $configDir -Force | Out-Null
}

# ============================================================================
# HOTKEYS
# ============================================================================
Write-Step "Writing hotkeys.oxc..."

$hotkeysPath = Join-Path $configDir "hotkeys.oxc"
$hotkeys = @'
<?xml version="1.0" encoding="UTF-8"?>
<oxc version="1" type="hotkeys">
    <Hotkey key="F2" command="Rename INLINE" description="Inline rename" />
    <Hotkey key="F5" command="Copy" description="Copy files" />
    <Hotkey key="F6" command="Move" description="Move files" />
    <Hotkey key="F7" command="CreateFolder" description="New folder" />
    <Hotkey key="F8" command="Delete" description="Delete" />
    <Hotkey key="Ctrl+F" command="Find" description="Find files" />
    <Hotkey key="Ctrl+G" command="Go PATH" description="Go to path" />
    <Hotkey key="Ctrl+T" command="Go NEW" description="New tab" />
    <Hotkey key="Ctrl+W" command="Go TABCLOSE" description="Close tab" />
    <Hotkey key="Ctrl+Shift+N" command="CreateFolder" description="New folder" />
    <Hotkey key="Alt+Enter" command="Properties" description="Properties" />
    <Hotkey key="Ctrl+L" command="Go ADDRESSBAR" description="Focus address bar" />
</oxc>
'@
$hotkeys | Set-Content -Path $hotkeysPath -Encoding UTF8
Write-Pass "Hotkeys written to: $hotkeysPath"

# ============================================================================
# POST-SEED DIAGNOSTIC
# ============================================================================
Write-Host ""
Write-Step "Post-seed diagnostic:"
$seededFiles = @($hotkeysPath)
foreach ($f in $seededFiles) {
    $exists = Test-Path $f
    $size = if ($exists) { (Get-Item $f).Length } else { 'N/A' }
    Write-Host "  $f exists=$exists size=$size" -ForegroundColor Gray
}

# ============================================================================
# SUMMARY
# ============================================================================
Write-Host ""
Write-Host "=" * 60 -ForegroundColor Cyan
Write-Host " Directory Opus Configuration Seeding Complete" -ForegroundColor Cyan
Write-Host "=" * 60 -ForegroundColor Cyan
Write-Host ""

Write-Step "Files created:"
foreach ($f in $seededFiles) { Write-Host "  - $f" -ForegroundColor Gray }
Write-Host ""
Write-Step "Excluded (sensitive):"
Write-Host "  - dopus.cert (license)" -ForegroundColor DarkYellow
Write-Host ""

Write-Pass "Seeding complete"
Write-Host ""
exit 0
