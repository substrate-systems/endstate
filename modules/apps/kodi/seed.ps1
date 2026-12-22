<#
.SYNOPSIS
    Seeds meaningful Kodi configuration for curation testing.

.DESCRIPTION
    Sets up Kodi configuration files with representative non-default values
    WITHOUT creating any credentials or tokens. Used by the curation workflow
    to generate representative config files for module validation.

    Configures:
    - userdata/keymaps/endstate.xml (custom keymaps)

    DOES NOT configure:
    - guisettings.xml, sources.xml and advancedsettings.xml, which the module does not capture
    - Database files
    - Addon binaries
    - Thumbnails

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
Write-Host " Kodi Configuration Seeding (Curation Mode)" -ForegroundColor Cyan
Write-Host "=" * 60 -ForegroundColor Cyan
Write-Host ""

# ============================================================================
# PATHS
# ============================================================================
$kodiDir = Join-Path $env:APPDATA "Kodi"
$userdataDir = Join-Path $kodiDir "userdata"
$keymapsDir = Join-Path $userdataDir "keymaps"

foreach ($dir in @($userdataDir, $keymapsDir)) {
    if (-not (Test-Path $dir)) {
        Write-Step "Creating directory: $dir"
        New-Item -ItemType Directory -Path $dir -Force | Out-Null
    }
}

# ============================================================================
# KEYMAPS
# ============================================================================
Write-Step "Writing userdata/keymaps/endstate.xml..."

$keymapPath = Join-Path $keymapsDir "endstate.xml"
$keymap = @'
<keymap>
  <global>
    <keyboard>
      <backspace>Back</backspace>
      <escape>PreviousMenu</escape>
      <return>Select</return>
      <space>Pause</space>
      <f>ToggleFullscreen</f>
      <m>Mute</m>
      <s>Screenshot</s>
      <i>Info</i>
    </keyboard>
  </global>
  <FullscreenVideo>
    <keyboard>
      <left>StepBack</left>
      <right>StepForward</right>
      <up>BigStepForward</up>
      <down>BigStepBack</down>
      <a>AudioNextLanguage</a>
      <t>NextSubtitle</t>
    </keyboard>
  </FullscreenVideo>
</keymap>
'@
$keymap | Set-Content -Path $keymapPath -Encoding UTF8
Write-Pass "Keymap written"

# ============================================================================
# POST-SEED DIAGNOSTIC
# ============================================================================
Write-Host ""
Write-Step "Post-seed diagnostic:"
$seededFiles = @($keymapPath)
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
Write-Host " Kodi Configuration Seeding Complete" -ForegroundColor Cyan
Write-Host "=" * 60 -ForegroundColor Cyan
Write-Host ""

Write-Step "Files created:"
foreach ($f in $seededFiles) { Write-Host "  - $f" -ForegroundColor Gray }
Write-Host ""

Write-Pass "Seeding complete"
Write-Host ""
exit 0
