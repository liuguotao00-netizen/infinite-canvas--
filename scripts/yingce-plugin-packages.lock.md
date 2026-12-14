# Yingce plugin-packages lock

Last sync: **129** `.yingce-plugin` archives matched Yingce `plugin-packages` (SHA256).

- Source expectation: sibling `../open-ai-canvas-main/plugin-packages` (override with `-YingceRoot`).
- Lock JSON: [`yingce-plugin-packages.lock.json`](./yingce-plugin-packages.lock.json) (`count: 129`)
- CI / pinned check (no Yingce tree): `pwsh scripts/verify-plugin-packages-lock.ps1` — exit 2 on archive drift
- Hash diff against the Yingce tree: `pwsh scripts/sync-plugin-packages.ps1` — exit 2 when archives differ; `-Copy` rewrites local archives
