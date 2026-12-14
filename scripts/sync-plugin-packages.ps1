# Mirror all *.yingce-plugin archives from Yingce plugin-packages into this repo (Wave 4).
param(
    [string]$YingceRoot = (Join-Path (Split-Path $PSScriptRoot -Parent) '..\open-ai-canvas-main'),
    [switch]$Copy,
    [switch]$IncludeDevFolders
)

$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path $PSScriptRoot -Parent
$targetDir = Join-Path $repoRoot 'plugin-packages'
$sourceDir = Join-Path $YingceRoot 'plugin-packages'

if (-not (Test-Path $sourceDir)) {
    Write-Error "Yingce plugin-packages not found: $sourceDir"
}

New-Item -ItemType Directory -Force -Path $targetDir | Out-Null

$pattern = '*.yingce-plugin'
$sourceFiles = Get-ChildItem -Path $sourceDir -Filter $pattern -File | Sort-Object Name
if ($sourceFiles.Count -eq 0) {
    Write-Error "No $pattern under $sourceDir"
}

$diff = @()
foreach ($src in $sourceFiles) {
    $dst = Join-Path $targetDir $src.Name
    $srcHash = (Get-FileHash -Path $src.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
    if (-not (Test-Path $dst)) {
        $diff += [pscustomobject]@{ Name = $src.Name; Status = 'missing'; SourceSHA256 = $srcHash; TargetSHA256 = '' }
        if ($Copy) { Copy-Item -Force $src.FullName $dst }
        continue
    }
    $dstHash = (Get-FileHash -Path $dst -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($srcHash -ne $dstHash) {
        $diff += [pscustomobject]@{ Name = $src.Name; Status = 'different'; SourceSHA256 = $srcHash; TargetSHA256 = $dstHash }
        if ($Copy) { Copy-Item -Force $src.FullName $dst }
    }
}

$localExtra = Get-ChildItem -Path $targetDir -Filter $pattern -File -ErrorAction SilentlyContinue | Where-Object {
    -not (Test-Path (Join-Path $sourceDir $_.Name))
}
foreach ($extra in $localExtra) {
    $diff += [pscustomobject]@{
        Name         = $extra.Name
        Status       = 'extra_local'
        SourceSHA256 = ''
        TargetSHA256 = (Get-FileHash $extra.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
    }
}

if ($IncludeDevFolders -and $Copy) {
    $dirs = Get-ChildItem -Path $sourceDir -Directory | Where-Object { $_.Name -notmatch '^(node_modules|\.git)$' }
    foreach ($d in $dirs) {
        $dest = Join-Path $targetDir $d.Name
        robocopy $d.FullName $dest /MIR /NFL /NDL /NJH /NJS /NC /NS /NP | Out-Null
    }
    Write-Host "Mirrored $($dirs.Count) source folders (IncludeDevFolders)"
}

$total = $sourceFiles.Count
$changed = $diff.Count
if ($changed -eq 0) {
    Write-Host "OK: all $total .yingce-plugin archives match Yingce"
    exit 0
}

Write-Host "Diff: $changed of $total archives"
$diff | Group-Object Status | ForEach-Object { Write-Host "  $($_.Name): $($_.Count)" }
$diff | Select-Object -First 30 | Format-Table -AutoSize
if ($diff.Count -gt 30) { Write-Host "... and $($diff.Count - 30) more" }

if ($Copy) {
    Write-Host "Copied into $targetDir"
    exit 0
}

Write-Host 'Re-run with -Copy to sync archives from Yingce'
exit 2