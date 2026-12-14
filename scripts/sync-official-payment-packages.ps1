# Sync official-payment-*.yingce-plugin from Yingce (open-ai-canvas-main) into this repo.
param(
    [string]$YingceRoot = (Join-Path (Split-Path $PSScriptRoot -Parent) '..\open-ai-canvas-main'),
    [switch]$Copy
)

$ErrorActionPreference = 'Stop'
$targetDir = Join-Path (Split-Path $PSScriptRoot -Parent) 'plugin-packages'
$sourceDir = Join-Path $YingceRoot 'plugin-packages'

if (-not (Test-Path $sourceDir)) {
    Write-Error "Yingce plugin-packages not found: $sourceDir"
}

$pattern = 'official-payment-*.yingce-plugin'
$sourceFiles = Get-ChildItem -Path $sourceDir -Filter $pattern -File | Sort-Object Name
if ($sourceFiles.Count -eq 0) {
    Write-Error "No files matching $pattern under $sourceDir"
}

New-Item -ItemType Directory -Force -Path $targetDir | Out-Null
$diff = @()

foreach ($src in $sourceFiles) {
    $dst = Join-Path $targetDir $src.Name
    $srcHash = (Get-FileHash -Path $src.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
    if (-not (Test-Path $dst)) {
        $diff += [pscustomobject]@{ Name = $src.Name; Status = 'missing'; SourceSHA256 = $srcHash; TargetSHA256 = '' }
        if ($Copy) {
            Copy-Item -Force $src.FullName $dst
        }
        continue
    }
    $dstHash = (Get-FileHash -Path $dst -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($srcHash -ne $dstHash) {
        $diff += [pscustomobject]@{ Name = $src.Name; Status = 'different'; SourceSHA256 = $srcHash; TargetSHA256 = $dstHash }
        if ($Copy) {
            Copy-Item -Force $src.FullName $dst
        }
    }
}

$localExtra = Get-ChildItem -Path $targetDir -Filter $pattern -File -ErrorAction SilentlyContinue | Where-Object {
    -not (Test-Path (Join-Path $sourceDir $_.Name))
}
foreach ($extra in $localExtra) {
    $diff += [pscustomobject]@{
        Name          = $extra.Name
        Status        = 'extra_local'
        SourceSHA256  = ''
        TargetSHA256  = (Get-FileHash $extra.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
    }
}

if ($diff.Count -eq 0) {
    Write-Host "OK: payment official packages match Yingce ($($sourceFiles.Count) files)"
    exit 0
}

$diff | Format-Table -AutoSize
if ($Copy) {
    Write-Host "Copied from Yingce into $targetDir"
    exit 0
}

Write-Host 'Re-run with -Copy to overwrite from Yingce'
exit 2