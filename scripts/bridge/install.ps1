# 没烦恼创作 mfn-bridge (mfn) Windows 一键安装脚本
# 强制校验 SHA256SUMS，安装 mfn-bridge.exe 并创建 mfn.cmd 短命令包装。
$ErrorActionPreference = "Stop"

$Version = if ($env:MFN_BRIDGE_VERSION) { $env:MFN_BRIDGE_VERSION } else { "2.1.0" }
$BaseUrl = if ($env:MFN_BRIDGE_BASE_URL) { $env:MFN_BRIDGE_BASE_URL.TrimEnd("/") } else { "https://releases.meifannao.cn/mfn-bridge/v$Version" }
$InstallDir = if ($env:MFN_BRIDGE_INSTALL_DIR) { $env:MFN_BRIDGE_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "mfn-bridge\bin" }

$Arch = if ([Environment]::Is64BitOperatingSystem) { "amd64" } else { throw "仅支持 64 位 Windows" }
$BinaryName = "mfn-bridge_${Version}_windows_${Arch}.exe"
$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("mfn-bridge-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $TmpDir | Out-Null

try {
    $BinTmp = Join-Path $TmpDir $BinaryName
    $SumTmp = Join-Path $TmpDir "SHA256SUMS"
    Write-Host "正在下载 $BinaryName ..."
    Invoke-WebRequest -UseBasicParsing -Uri "$BaseUrl/$BinaryName" -OutFile $BinTmp
    Invoke-WebRequest -UseBasicParsing -Uri "$BaseUrl/SHA256SUMS" -OutFile $SumTmp

    $Expected = ""
    foreach ($Line in Get-Content $SumTmp) {
        $Parts = ($Line.Trim() -split "\s+")
        if ($Parts.Length -ge 2 -and $Parts[1].TrimStart("*") -eq $BinaryName) {
            $Expected = $Parts[0].ToLowerInvariant()
            break
        }
    }
    if (-not $Expected) {
        throw "SHA256SUMS 中未找到 $BinaryName"
    }

    $Actual = (Get-FileHash -Algorithm SHA256 -Path $BinTmp).Hash.ToLowerInvariant()
    if ($Actual -ne $Expected) {
        throw "SHA256 校验失败: actual=$Actual expected=$Expected"
    }

    New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    $TargetExe = Join-Path $InstallDir "mfn-bridge.exe"
    Copy-Item -Force -Path $BinTmp -Destination $TargetExe

    $ShimCmd = Join-Path $InstallDir "mfn.cmd"
    Set-Content -Path $ShimCmd -Encoding ASCII -Value "@echo off`r`n`"%~dp0mfn-bridge.exe`" %*`r`n"

    $UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
    if (-not $UserPath) { $UserPath = "" }
    $PathParts = $UserPath -split ";" | Where-Object { $_ -ne "" }
    if ($PathParts -notcontains $InstallDir) {
        $NewPath = if ($UserPath) { "$UserPath;$InstallDir" } else { $InstallDir }
        [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
        Write-Host "已将 $InstallDir 添加到用户 PATH，请重开终端生效。"
    }

    Write-Host "安装完成: $TargetExe（短命令别名: mfn）"
    Write-Host "下一步请运行: mfn login --server https://你的没烦恼站点域名"
} finally {
    Remove-Item -Recurse -Force -ErrorAction SilentlyContinue $TmpDir
}
