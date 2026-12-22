<#
.SYNOPSIS
    Seeds meaningful PowerToys configuration for curation testing.

.DESCRIPTION
    Sets up PowerToys configuration that represents real-world user preferences.
    Used by the curation workflow to generate representative config files for
    module validation.

    Configures:
    - Main settings.json (enabled modules)
    - FancyZones layout settings
    - PowerRename preferences
    - File Explorer add-ons

    DOES NOT configure:
    - Keyboard Manager remappings (machine-specific)
    - PowerToys Run, which the module does not capture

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
Write-Host " PowerToys Configuration Seeding (Curation Mode)" -ForegroundColor Cyan
Write-Host "=" * 60 -ForegroundColor Cyan
Write-Host ""

# ============================================================================
# STOP POWERTOYS PROCESSES (prevent file locks on settings.json)
# ============================================================================
Write-Step "Stopping PowerToys processes..."
$ptProcesses = @('PowerToys', 'PowerToys.Settings', 'PowerToys.Awake',
                  'PowerToys.FancyZones', 'PowerToys.KeyboardManagerEngine',
                  'PowerToys.PowerLauncher', 'PowerToys.ColorPicker',
                  'PowerToys.MeasureTool', 'PowerToys.Peek')
foreach ($procName in $ptProcesses) {
    Get-Process -Name $procName -ErrorAction SilentlyContinue | ForEach-Object {
        Write-Step "  Stopping $($_.ProcessName) (PID $($_.Id))..."
        $_ | Stop-Process -Force -ErrorAction SilentlyContinue
    }
}
Start-Sleep -Seconds 2
Write-Pass "PowerToys processes stopped"

# ============================================================================
# PATHS
# ============================================================================
$powerToysDir = Join-Path $env:LOCALAPPDATA "Microsoft\PowerToys"
$settingsPath = Join-Path $powerToysDir "settings.json"

# Ensure directory exists
if (-not (Test-Path $powerToysDir)) {
    Write-Step "Creating PowerToys directory..."
    New-Item -ItemType Directory -Path $powerToysDir -Force | Out-Null
}

# ============================================================================
# MAIN SETTINGS.JSON
# ============================================================================
Write-Step "Writing main settings.json..."

$mainSettings = @{
    general = @{
        startup = $true
        enabled = @{
            "Always On Top" = $true
            "Awake" = $false
            "Color Picker" = $true
            "CropAndLock" = $false
            "Environment Variables" = $true
            "FancyZones" = $true
            "File Explorer" = $true
            "File Locksmith" = $true
            "Hosts File Editor" = $false
            "Image Resizer" = $true
            "Keyboard Manager" = $true
            "Mouse Without Borders" = $false
            "Mouse Utilities" = $true
            "Paste As Plain Text" = $true
            "Peek" = $true
            "PowerRename" = $true
            "PowerToys Run" = $true
            "Quick Accent" = $false
            "Registry Preview" = $false
            "Screen Ruler" = $true
            "Shortcut Guide" = $true
            "Text Extractor" = $true
            "Video Conference Mute" = $false
        }
        theme = "system"
        run_elevated = $false
        download_updates_automatically = $true
        show_new_updates_toast_notification = $true
    }
}

$mainSettingsJson = $mainSettings | ConvertTo-Json -Depth 10

# Retry logic for locked file (PowerToys may take time to release handle)
$maxRetries = 3
for ($i = 1; $i -le $maxRetries; $i++) {
    try {
        $mainSettingsJson | Set-Content -Path $settingsPath -Encoding UTF8 -ErrorAction Stop
        break
    } catch {
        if ($i -eq $maxRetries) { throw }
        Write-Step "settings.json locked, retrying in 2s (attempt $i/$maxRetries)..."
        Start-Sleep -Seconds 2
    }
}

Write-Pass "Main settings written to: $settingsPath"

# ============================================================================
# FANCYZONES SETTINGS
# ============================================================================
Write-Step "Writing FancyZones settings..."

$fancyZonesDir = Join-Path $powerToysDir "FancyZones"
if (-not (Test-Path $fancyZonesDir)) {
    New-Item -ItemType Directory -Path $fancyZonesDir -Force | Out-Null
}

$fancyZonesSettings = @{
    properties = @{
        "fancyzones_shiftDrag" = @{ value = $true }
        "fancyzones_mouseSwitch" = @{ value = $false }
        "fancyzones_overrideSnapHotkeys" = @{ value = $false }
        "fancyzones_moveWindowAcrossMonitors" = @{ value = $false }
        "fancyzones_moveWindowsBasedOnPosition" = @{ value = $true }
        "fancyzones_overlappingZonesAlgorithm" = @{ value = 0 }
        "fancyzones_displayChange_moveWindows" = @{ value = $true }
        "fancyzones_zoneSetChange_flashZones" = @{ value = $false }
        "fancyzones_zoneSetChange_moveWindows" = @{ value = $true }
        "fancyzones_appLastZone_moveWindows" = @{ value = $true }
        "fancyzones_openWindowOnActiveMonitor" = @{ value = $false }
        "fancyzones_restoreSize" = @{ value = $false }
        "fancyzones_quickLayoutSwitch" = @{ value = $true }
        "fancyzones_flashZonesOnQuickSwitch" = @{ value = $true }
        "fancyzones_use_cursorpos_editor_startupscreen" = @{ value = $true }
        "fancyzones_show_on_all_monitors" = @{ value = $false }
        "fancyzones_span_zones_across_monitors" = @{ value = $false }
        "fancyzones_makeDraggedWindowTransparent" = @{ value = $true }
        "fancyzones_allowPopupWindowSnap" = @{ value = $false }
        "fancyzones_allowChildWindowSnap" = @{ value = $false }
        "fancyzones_disableRoundCornersOnSnap" = @{ value = $false }
        "fancyzones_zoneHighlightColor" = @{ value = "#0078D4" }
        "fancyzones_zoneColor" = @{ value = "#F5FCFF" }
        "fancyzones_zoneBorderColor" = @{ value = "#FFFFFF" }
        "fancyzones_zoneNumberColor" = @{ value = "#000000" }
        "fancyzones_editor_hotkey" = @{ value = @{ win = $true; ctrl = $false; alt = $false; shift = $false; code = 192; key = "~" } }
        "fancyzones_windowSwitching" = @{ value = $true }
        "fancyzones_nextTab_hotkey" = @{ value = @{ win = $true; ctrl = $false; alt = $false; shift = $false; code = 34; key = "Page Down" } }
        "fancyzones_prevTab_hotkey" = @{ value = @{ win = $true; ctrl = $false; alt = $false; shift = $false; code = 33; key = "Page Up" } }
        "fancyzones_excluded_apps" = @{ value = "" }
        "fancyzones_highlight_opacity" = @{ value = 50 }
    }
    name = "FancyZones"
    version = "1.0"
}

$fancyZonesPath = Join-Path $fancyZonesDir "settings.json"
$fancyZonesSettings | ConvertTo-Json -Depth 10 | Set-Content -Path $fancyZonesPath -Encoding UTF8

Write-Pass "FancyZones settings written to: $fancyZonesPath"

# ============================================================================
# POWERRENAME SETTINGS
# ============================================================================
Write-Step "Writing PowerRename settings..."

$powerRenameDir = Join-Path $powerToysDir "PowerRename"
if (-not (Test-Path $powerRenameDir)) {
    New-Item -ItemType Directory -Path $powerRenameDir -Force | Out-Null
}

$powerRenameSettings = @{
    "ShowIcon" = $true
    "ExtendedContextMenuOnly" = $true
    "PersistState" = $true
    "MRUEnabled" = $true
    "MaxMRUSize" = 10
    "UseBoostLib" = $false
}

$powerRenamePath = Join-Path $powerRenameDir "power-rename-settings.json"
$powerRenameSettings | ConvertTo-Json -Depth 10 | Set-Content -Path $powerRenamePath -Encoding UTF8

Write-Pass "PowerRename settings written to: $powerRenamePath"

# ============================================================================
# POST-SEED DIAGNOSTIC
# ============================================================================
Write-Host ""
Write-Step "Post-seed diagnostic:"
$seededFiles = @($settingsPath, $fancyZonesPath, $powerRenamePath)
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
Write-Host " PowerToys Configuration Seeding Complete" -ForegroundColor Cyan
Write-Host "=" * 60 -ForegroundColor Cyan
Write-Host ""

Write-Step "Files created:"
foreach ($f in $seededFiles) {
    Write-Host "  - $f" -ForegroundColor Gray
}
Write-Host ""

Write-Pass "Seeding complete"
Write-Host ""
exit 0
