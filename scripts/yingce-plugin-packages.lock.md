# Plugin package lock

当前仓库锁定 **129** 个 `.yingce-plugin` 归档（SHA256 固定基线，不再依赖外部目录）。

- Lock JSON: [`yingce-plugin-packages.lock.json`](./yingce-plugin-packages.lock.json)（`count: 129`）
- 跨平台校验（CI / 本地）：`python3 scripts/verify-plugin-packages-lock.py`，归档缺失、哈希漂移或多出本地包时退出码 2
- 可选 PowerShell 校验：`pwsh scripts/verify-plugin-packages-lock.ps1`（同样不依赖外部树）
