<#
.SYNOPSIS
    Seeds meaningful foobar2000 configuration for curation testing.

.DESCRIPTION
    Sets up foobar2000 configuration files with representative non-default values.
    Used by the curation workflow to generate representative config files
    for module validation.

    Configures:
    - playlists-v1.4/ (sample playlist)

    DOES NOT configure:
    - configuration/ (components keep logins there, so the module does not capture it)
    - Media library index (rebuilt on scan)
    - Component DLLs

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
Write-Host " foobar2000 Configuration Seeding (Curation Mode)" -ForegroundColor Cyan
Write-Host "=" * 60 -ForegroundColor Cyan
Write-Host ""

# ============================================================================
# PATHS
# ============================================================================
$fb2kDir = Join-Path $env:APPDATA "foobar2000"
$playlistsDir = Join-Path $fb2kDir "playlists-v1.4"

foreach ($dir in @($playlistsDir)) {
    if (-not (Test-Path $dir)) {
        Write-Step "Creating directory: $dir"
        New-Item -ItemType Directory -Path $dir -Force | Out-Null
    }
}

# ============================================================================
# SAMPLE PLAYLIST
# ============================================================================
Write-Step "Writing sample playlist..."

$playlistPath = Join-Path $playlistsDir "00000000.fpl"
# Create a minimal text-based placeholder (real .fpl is binary)
$playlist = @"
# foobar2000 Playlist Placeholder - Endstate Seed
# Real playlists are binary format; this is a representative placeholder
# Playlist: Endstate Favorites
# Track count: 0 (placeholder)
"@
$playlist | Set-Content -Path $playlistPath -Encoding UTF8
Write-Pass "Playlist placeholder written to: $playlistPath"

# ============================================================================
# POST-SEED DIAGNOSTIC
# ============================================================================
Write-Host ""
Write-Step "Post-seed diagnostic:"
$seededFiles = @($playlistPath)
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
Write-Host " foobar2000 Configuration Seeding Complete" -ForegroundColor Cyan
Write-Host "=" * 60 -ForegroundColor Cyan
Write-Host ""

Write-Step "Files created:"
foreach ($f in $seededFiles) { Write-Host "  - $f" -ForegroundColor Gray }
Write-Host ""

Write-Pass "Seeding complete"
Write-Host ""
exit 0
