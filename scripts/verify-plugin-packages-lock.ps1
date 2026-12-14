# Verify plugin-packages/*.yingce-plugin against scripts/yingce-plugin-packages.lock.json (CI-friendly, no Yingce tree).
$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path $PSScriptRoot -Parent
$targetDir = Join-Path $repoRoot 'plugin-packages'
$lockPath = Join-Path $PSScriptRoot 'yingce-plugin-packages.lock.json'

if (-not (Test-Path $lockPath)) {
    Write-Error "Missing lockfile: $lockPath"
}
$lock = Get-Content -Raw $lockPath | ConvertFrom-Json
if (-not $lock.packages) {
    Write-Error "Lockfile has no packages"
}

$expected = @{}
foreach ($pkg in $lock.packages) {
    $expected[$pkg.name] = $pkg.sha256.ToLowerInvariant()
}

$actualFiles = Get-ChildItem -Path $targetDir -Filter '*.yingce-plugin' -File -ErrorAction SilentlyContinue
$actual = @{}
foreach ($f in $actualFiles) {
    $actual[$f.Name] = (Get-FileHash $f.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
}

$errors = @()
foreach ($name in ($expected.Keys | Sort-Object)) {
    if (-not $actual.ContainsKey($name)) {
        $errors += "missing: $name"
        continue
    }
    if ($actual[$name] -ne $expected[$name]) {
        $errors += "hash mismatch: $name"
    }
}
foreach ($name in ($actual.Keys | Sort-Object)) {
    if (-not $expected.ContainsKey($name)) {
        $errors += "extra local: $name"
    }
}

if ($errors.Count -gt 0) {
    Write-Host "FAIL: $($errors.Count) plugin-package drift(s)"
    $errors | Select-Object -First 40 | ForEach-Object { Write-Host "  $_" }
    if ($errors.Count -gt 40) { Write-Host "  ... and $($errors.Count - 40) more" }
    exit 2
}

Write-Host "OK: $($actual.Count) archives match yingce-plugin-packages.lock.json"
exit 0
