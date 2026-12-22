<#
.SYNOPSIS
    Seeds meaningful REAPER configuration for curation testing.

.DESCRIPTION
    Sets up REAPER configuration files with representative non-default values
    WITHOUT creating any license keys or credentials. Used by the curation workflow
    to generate representative config files for module validation.

    Configures:
    - reaper-kb.ini (keybindings)

    DOES NOT configure:
    - reaper.ini, Effects and Scripts, which the module does not capture
    - License/registration files
    - Plugin scan caches
    - Auto-save files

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
Write-Host " REAPER Configuration Seeding (Curation Mode)" -ForegroundColor Cyan
Write-Host "=" * 60 -ForegroundColor Cyan
Write-Host ""

# ============================================================================
# PATHS
# ============================================================================
$reaperDir = Join-Path $env:APPDATA "REAPER"
$reaperKbPath = Join-Path $reaperDir "reaper-kb.ini"

if (-not (Test-Path $reaperDir)) {
    Write-Step "Creating directory: $reaperDir"
    New-Item -ItemType Directory -Path $reaperDir -Force | Out-Null
}

# ============================================================================
# REAPER-KB.INI (keybindings)
# ============================================================================
Write-Step "Writing reaper-kb.ini..."

$reaperKb = @"
# REAPER Key Bindings - Endstate Seed
# Format: KEY <flags> <key> <command_id> <section>
# Common custom keybindings

# Transport
KEY 0 32 40044 0
# Space = Play/Stop

KEY 0 82 40015 0
# R = Toggle Record

KEY 8 83 40026 0
# Ctrl+S = Save project

KEY 8 90 40029 0
# Ctrl+Z = Undo

KEY 9 90 40030 0
# Ctrl+Shift+Z = Redo

KEY 8 68 40697 0
# Ctrl+D = Duplicate items

KEY 0 83 40135 0
# S = Split items at cursor

KEY 8 65 40296 0
# Ctrl+A = Select all items

KEY 8 77 40917 0
# Ctrl+M = Toggle metronome

KEY 8 84 40218 0
# Ctrl+T = Insert new track
"@

$reaperKb | Set-Content -Path $reaperKbPath -Encoding UTF8

Write-Pass "reaper-kb.ini written to: $reaperKbPath"

# ============================================================================
# POST-SEED DIAGNOSTIC
# ============================================================================
Write-Host ""
Write-Step "Post-seed diagnostic:"
$seededFiles = @($reaperKbPath)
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
Write-Host " REAPER Configuration Seeding Complete" -ForegroundColor Cyan
Write-Host "=" * 60 -ForegroundColor Cyan
Write-Host ""

Write-Step "Files created:"
Write-Host "  - $reaperKbPath" -ForegroundColor Gray
Write-Host ""
Write-Step "Excluded (sensitive):"
Write-Host "  - reaper-reginfo2.ini (license)" -ForegroundColor DarkYellow
Write-Host "  - reaper-license.rk (license key)" -ForegroundColor DarkYellow
Write-Host ""

Write-Pass "Seeding complete"
Write-Host ""
exit 0
