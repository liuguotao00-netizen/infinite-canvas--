/**
 * mfn-bridge 6 大本地 AI 工具免令牌接入配置与安全边界数据源。
 * 所有接入方式统一复用本机 `mfn-bridge`（短命令 `mfn`）已绑定的 Ed25519 账号凭据，
 * 零云端个人访问令牌、零明文密钥粘贴。
 */

type AgentGuideId = "claude" | "cursor" | "codex" | "antigravity" | "windsurf" | "openclaw";

export type AgentIntegrationGuide = {
    id: AgentGuideId;
    name: string;
    shortBadge: string;
    tagline: string;
    drawerSubtitle: string;
    skillPath: string;
    mcpConfigPath: string;
    quickInstallTitle: string;
    quickInstallCode: (origin: string) => string;
    manualConfigTitle: string;
    manualConfigCode: (origin: string) => string;
    verifyPrompt: string;
    tips: string[];
};

/** 6 大本地 AI 工具接入清单（按主列表展示顺序排列）。 */
export const AGENT_INTEGRATION_GUIDES: AgentIntegrationGuide[] = [
    {
        id: "claude",
        name: "Claude Code",
        shortBadge: "CC",
        tagline: "终端一键装入 Skill 与 stdio MCP，直接读写画布与素材",
        drawerSubtitle: "免令牌复用本机已绑定账号，2 步完成 Skill Pack 与 stdio MCP 接入",
        skillPath: "~/.claude/skills/mfn-bridge/",
        mcpConfigPath: "~/.claude.json",
        quickInstallTitle: "一键安装 Skill Pack 与本地 MCP",
        quickInstallCode: (origin) => `# 1. 安装多文件 Skill Pack
mfn skill install --target claude --server ${origin}

# 2. 安全合并写入 ~/.claude.json（保留已有其他 MCP）
mfn mcp-config --install claude`,
        manualConfigTitle: "手动配置参考 (~/.claude.json)",
        manualConfigCode: () => `{
  "mcpServers": {
    "mfncanvas": {
      "command": "mfn-bridge",
      "args": ["mcp"]
    }
  }
}`,
        verifyPrompt: "帮我检查当前没烦恼创作账号信息和算力余额，并列出最近 5 个画布。",
        tips: [
            "新开一个 Claude Code 会话即可自动识别 ~/.claude/skills/mfn-bridge/ 与 mfncanvas 工具。",
            "如需排查接入状态，可在终端运行 mfn skill status。",
        ],
    },
    {
        id: "cursor",
        name: "Cursor",
        shortBadge: "Cu",
        tagline: "写入 ~/.cursor/mcp.json，在编辑器里直接操控无限画布",
        drawerSubtitle: "免令牌复用本机已绑定账号，写入全局 Skill 与 Cursor MCP 配置",
        skillPath: "~/.cursor/skills/mfn-bridge/",
        mcpConfigPath: "~/.cursor/mcp.json",
        quickInstallTitle: "一键安装 Cursor Skill 与 MCP",
        quickInstallCode: (origin) => `# 1. 安装多文件 Skill Pack
mfn skill install --target cursor --server ${origin}

# 2. 安全合并写入 ~/.cursor/mcp.json
mfn mcp-config --install cursor`,
        manualConfigTitle: "手动配置参考 (~/.cursor/mcp.json)",
        manualConfigCode: () => `{
  "mcpServers": {
    "mfncanvas": {
      "command": "/Users/你的用户名/.local/bin/mfn-bridge",
      "args": ["mcp"]
    }
  }
}`,
        verifyPrompt: "在没烦恼创作新建一个「春季新品分镜」画布，并添加 3 个相连的策划节点。",
        tips: [
            "macOS 桌面启动的 Cursor 可能不继承 shell PATH，推荐用 mfn mcp-config --install cursor 自动写入绝对路径。",
            "保存后在 Cursor Settings → Tools & MCP 点击刷新即可生效。",
        ],
    },
    {
        id: "codex",
        name: "Codex CLI",
        shortBadge: "Cx",
        tagline: "写入 ~/.codex/config.toml，免浏览器自动化编排分镜",
        drawerSubtitle: "免令牌复用本机已绑定账号，自动配置 Codex Skill 与 TOML MCP",
        skillPath: "~/.agents/skills/mfn-bridge/",
        mcpConfigPath: "~/.codex/config.toml",
        quickInstallTitle: "一键安装 Codex Skill 与 MCP",
        quickInstallCode: (origin) => `# 1. 安装多文件 Skill Pack
mfn skill install --target codex --server ${origin}

# 2. 幂等写入 ~/.codex/config.toml
mfn mcp-config --install codex`,
        manualConfigTitle: "手动配置参考 (~/.codex/config.toml)",
        manualConfigCode: () => `[mcp_servers.mfncanvas]
command = "mfn-bridge"
args = ["mcp"]`,
        verifyPrompt: "用 mfncanvas 查看我的角色卡与商品卡资产，并读取最近一个画布的摘要。",
        tips: [
            "批量创建节点与连线时，优先让 Agent 调用原子批量写入，减少中间版本冲突。",
            "若命令不在默认 PATH，运行 mfn mcp-config 可查看二进制绝对路径。",
        ],
    },
    {
        id: "antigravity",
        name: "Antigravity",
        shortBadge: "Ag",
        tagline: "写入 mcp_config.json，原生接入画布、知识库与锚点卡",
        drawerSubtitle: "免令牌复用本机已绑定账号，一键装入 Antigravity 技能包与 MCP",
        skillPath: "~/.gemini/antigravity/skills/mfn-bridge/",
        mcpConfigPath: "~/.gemini/antigravity/mcp_config.json",
        quickInstallTitle: "一键安装 Antigravity Skill 与 MCP",
        quickInstallCode: (origin) => `# 1. 安装多文件 Skill Pack
mfn skill install --target antigravity --server ${origin}

# 2. 合并写入 ~/.gemini/antigravity/mcp_config.json
mfn mcp-config --install antigravity`,
        manualConfigTitle: "手动配置参考 (~/.gemini/antigravity/mcp_config.json)",
        manualConfigCode: () => `{
  "mcpServers": {
    "mfncanvas": {
      "command": "mfn-bridge",
      "args": ["mcp"]
    }
  }
}`,
        verifyPrompt: "检查没烦恼创作账号算力余额，查询可用的视频模型参数，并读取默认画布摘要。",
        tips: ["Antigravity 会按需加载 references/*.md 渐进式手册，保持上下文轻量。"],
    },
    {
        id: "windsurf",
        name: "Windsurf",
        shortBadge: "Ws",
        tagline: "写入 Cascade MCP 配置，支持本机直连画布与素材上传",
        drawerSubtitle: "免令牌复用本机已绑定账号，一键配置 Windsurf Skill 与 Cascade MCP",
        skillPath: "~/.codeium/windsurf/skills/mfn-bridge/",
        mcpConfigPath: "~/.codeium/windsurf/mcp_config.json",
        quickInstallTitle: "一键安装 Windsurf Skill 与 MCP",
        quickInstallCode: (origin) => `# 1. 安装多文件 Skill Pack
mfn skill install --target windsurf --server ${origin}

# 2. 安全合并写入 ~/.codeium/windsurf/mcp_config.json
mfn mcp-config --install windsurf`,
        manualConfigTitle: "手动配置参考 (~/.codeium/windsurf/mcp_config.json)",
        manualConfigCode: () => `{
  "mcpServers": {
    "mfncanvas": {
      "command": "/Users/你的用户名/.local/bin/mfn-bridge",
      "args": ["mcp"]
    }
  }
}`,
        verifyPrompt: "先调用 mfn_whoami 确认账号，再把本地 ./shots/01.png 上传并挂到当前画布。",
        tips: ["在 Windsurf Settings → Cascade → MCP Servers 点击 Refresh 即可看到 mfncanvas 工具集。"],
    },
    {
        id: "openclaw",
        name: "OpenClaw",
        shortBadge: "OC",
        tagline: "安装多文件 Skill Pack，以 CLI-First 方式接入任意终端 Agent",
        drawerSubtitle: "免令牌复用本机已绑定账号，适合 OpenClaw 与脚本编排引擎",
        skillPath: "~/.openclaw/skills/mfn-bridge/",
        mcpConfigPath: "无需额外配置（直接调用 mfn CLI 或 stdio MCP）",
        quickInstallTitle: "一键安装 OpenClaw Skill Pack",
        quickInstallCode: (origin) => `# 1. 安装到 OpenClaw 技能目录
mfn skill install --target openclaw --server ${origin}

# 2. 如需为本机所有受支持工具写入 MCP，可执行
mfn mcp-config --install all`,
        manualConfigTitle: "CLI-First 标准调用参考",
        manualConfigCode: () => `# 检查绑定态与余额（--json 输出结构化结果）
mfn account whoami --json

# 创建画布并设为默认上下文
CID=$(mfn canvas create --title "自动化分镜板" --use -q)

# 原子提交批量节点操作
cat ops.json | mfn canvas batch "$CID" --file - --json`,
        verifyPrompt: "使用 mfn --json 检查没烦恼创作算力余额，列出我的画布并输出最近画布摘要。",
        tips: [
            "任意支持执行命令行或 stdio MCP 的自研 Agent 均可直接复用 ~/.openclaw/skills/mfn-bridge/。",
            '若需以 MCP 接入，将 stdio command 设为 mfn-bridge、args 设为 ["mcp"] 即可。',
        ],
    },
];

/** 安全边界与权限说明（用于右侧安全说明抽屉）。 */
export const BRIDGE_SECURITY_ITEMS: Array<{ id: string; title: string; description: string }> = [
    {
        id: "no-remote-shell",
        title: "云端无法执行远程命令行",
        description:
            "客户端已彻底移除远程 Shell 执行，仅开放本机 ComfyUI、剪映草稿导出、FFmpeg 音视频质检、本地参考资料库 RAG 与白名单第三方 MCP 这 5 项确定性创作能力，所有写操作受两阶段 30 秒 StartPermit 安全门约束。",
    },
    {
        id: "local-keystore",
        title: "Ed25519 私钥仅存于系统钥匙串",
        description:
            "设备私钥与刷新令牌保存在 macOS Keychain / Windows DPAPI / Linux Secret Service（无头服务器回落至 0600 权限文件），绝不上传云端。随时可在本页一键暂停或解除绑定。",
    },
    {
        id: "mcp-allowlist",
        title: "第三方本地 MCP 严格白名单",
        description:
            "第三方 stdio MCP 以当前系统用户权限运行，必须在 ~/.mfn-bridge/mcp.json 或桌面端「本地引擎」中显式配置并勾选工具白名单，未加白名单的工具一律拒绝调用。",
    },
    {
        id: "disconnect-safe",
        title: "断网与关闭浏览器不盲目重跑",
        description:
            "关闭浏览器不影响已在运行的本地任务；断网后已获准命令会在本机超时上限内跑完并落盘回执，重连后仅同步结果，绝不重复触发有副作用的操作。",
    },
];
