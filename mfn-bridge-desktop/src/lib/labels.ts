import type { BindingInfo, CliPathStatus } from "./types";

export type IconTone = "blue" | "green" | "orange" | "violet" | "cyan" | "rose" | "amber" | "neutral";
export type CommandKind = "monitor" | "mcp" | "jianying" | "rag" | "comfyui" | "media";

export const RUNNING_PHASES = new Set(["starting", "submitted", "running", "start_authorized"]);
export const PENDING_PHASES = new Set(["queued", "offered", "prepared", "awaiting_local_elevation"]);
export const FAILED_PHASES = new Set(["failed", "rejected", "cancelled"]);

/** 8 类受控本地命令的中文化标题、描述与图标元数据（聚焦 5 大创作能力与探测/MCP，已移除远程 Shell） */
export function commandMeta(cmd: string): { title: string; subtitle: string; tone: IconTone; kind: CommandKind } {
    switch (cmd) {
        case "probe.system":
            return { title: "环境探测与软件检测", subtitle: "读取系统配置与可用工具版本", tone: "blue", kind: "monitor" };
        case "mcp.list_tools":
            return { title: "读取本地工具清单", subtitle: "同步已启用的本地 MCP 工具", tone: "violet", kind: "mcp" };
        case "mcp.call_tool":
            return { title: "调用本地 MCP 工具", subtitle: "按白名单调用本机接入的工具", tone: "violet", kind: "mcp" };
        case "jianying.create_draft":
            return { title: "生成剪映创作草稿", subtitle: "组装分镜、配音与字幕到草稿箱", tone: "orange", kind: "jianying" };
        case "rag.search":
            return { title: "本地知识库检索", subtitle: "从设定库或本地 RAG 召回片段", tone: "amber", kind: "rag" };
        case "rag.ingest":
            return { title: "写入本地知识库", subtitle: "将内容保存至本地知识库目录", tone: "amber", kind: "rag" };
        case "comfyui.run_workflow":
            return { title: "运行 ComfyUI 工作流", subtitle: "调度本机 GPU 执行生成并回传结果", tone: "violet", kind: "comfyui" };
        case "media.inspect":
            return { title: "媒体文件质检分析", subtitle: "检查分辨率、帧率、时长与音轨", tone: "cyan", kind: "media" };
        default:
            return { title: cmd || "本地任务", subtitle: "来自没烦恼创作的任务", tone: "neutral", kind: "mcp" };
    }
}

/** 本地任务 Attempt 四维执行阶段文案 */
export function phaseMeta(phase: string): { label: string; tone: "ok" | "info" | "warn" | "danger" | "" } {
    switch (phase) {
        case "succeeded":
            return { label: "执行成功", tone: "ok" };
        case "failed":
            return { label: "执行失败", tone: "danger" };
        case "rejected":
            return { label: "已拒绝", tone: "danger" };
        case "cancelled":
            return { label: "已取消", tone: "" };
        case "outcome_unknown":
            return { label: "待人工核对", tone: "warn" };
        case "awaiting_local_elevation":
            return { label: "等待你确认", tone: "warn" };
        case "running":
        case "starting":
        case "start_authorized":
        case "submitted":
            return { label: "正在执行", tone: "info" };
        case "queued":
            return { label: "排队中", tone: "info" };
        case "offered":
            return { label: "已送达本机", tone: "info" };
        case "prepared":
            return { label: "准备就绪", tone: "" };
        default:
            return { label: "处理中", tone: "" };
    }
}

/** 越界二次确认与安全门拦截原因 */
export function reasonLabel(reason: string): string {
    switch (reason) {
        case "tool_not_whitelisted":
            return "工具未在白名单";
        case "mcp_revision_changed":
            return "工具配置已更新";
        case "timeout_exceeded":
            return "超过超时上限";
        case "grant_expired":
            return "信任授权已过期";
        case "grant_revision_mismatch":
            return "信任版本已变化";
        case "denied_by_local_policy":
            return "需要本机确认";
        case "elevation_timeout":
            return "确认已超时";
        case "adapter_disabled":
            return "垂类能力未开启";
        case "artifact_error":
            return "文件传输异常";
        case "elevation_required":
            return "超出默认信任边界";
        default:
            return reason || "越界操作";
    }
}

export function connMeta(state: string): { label: string; tone: "ok" | "warn" | "danger" | "" } {
    if (state === "connected") return { label: "已连接没烦恼创作", tone: "ok" };
    if (state === "connecting") return { label: "正在连接…", tone: "warn" };
    if (state === "revoked") return { label: "设备已被撤销", tone: "danger" };
    if (state === "unpaired") return { label: "尚未绑定账号", tone: "" };
    return { label: "连接已断开", tone: "warn" };
}

export function osDisplayLabel(os?: string, arch?: string): string {
    const o = (os || "").toLowerCase();
    const a = (arch || "").toLowerCase();
    if (o === "darwin") return `macOS（${a === "arm64" ? "Apple 芯片" : a === "amd64" ? "Intel 芯片" : a || "桌面"}）`;
    if (o === "windows") return `Windows（${a === "amd64" ? "64 位" : a || "桌面"}）`;
    if (o === "linux") return `Linux（${a === "amd64" ? "64 位" : a || "桌面/服务器"}）`;
    return [os, arch].filter(Boolean).join(" / ") || "未知系统";
}

export function keystoreDisplayLabel(status?: string): string {
    switch ((status || "").toLowerCase()) {
        case "macos-keychain":
            return "macOS 系统钥匙串";
        case "windows-dpapi":
            return "Windows 安全密钥库";
        case "secret-service":
            return "Linux 系统密钥服务";
        case "file-0600":
            return "本地受保护文件";
        default:
            return status || "系统默认密钥库";
    }
}

export function transportLabel(transport: string): string {
    switch (transport) {
        case "stdio":
            return "本地进程";
        case "streamable_http":
            return "HTTP 服务";
        case "sse":
            return "SSE 流式";
        default:
            return transport;
    }
}

/** 19 类核心创作、开发与本地模型工具展示名映射 */
const TOOL_NAME_MAP: Record<string, string> = {
    ffmpeg: "FFmpeg",
    ffprobe: "FFprobe",
    pwsh: "PowerShell",
    node: "Node.js",
    npx: "npx",
    python: "Python",
    python3: "Python 3",
    git: "Git",
    claude: "Claude Code",
    codex: "Codex CLI",
    jianying: "剪映草稿箱",
    comfyui: "ComfyUI",
    ollama: "Ollama",
    vllm: "vLLM",
    sglang: "SGLang",
    qdrant: "Qdrant",
    ragflow: "RAGFlow",
    eagle: "Eagle",
    blender: "Blender",
};

export function formatToolName(name: string): string {
    return TOOL_NAME_MAP[name.trim().toLowerCase()] ?? name;
}

export function formatToolVersion(raw: string): string {
    const text = raw.trim();
    if (!text || text.toLowerCase() === "installed") return "已安装";
    if (text.toLowerCase() === "loopback-online") return "在线";
    if (text.toLowerCase() === "drafts-ready") return "已识别";
    const match = text.match(/v?(\d+\.\d+(?:\.\d+)?)/i);
    if (match) return `v${match[1]}`;
    return text.length > 22 ? `${text.slice(0, 22)}…` : text;
}

export function formatShortId(id: string): string {
    if (!id) return "—";
    if (id.length <= 14) return id;
    return `${id.slice(0, 8)}…${id.slice(-4)}`;
}

export function formatFriendlyTime(iso?: string): string {
    if (!iso) return "";
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return "";
    const now = new Date();
    const hm = d.toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit", hour12: false });
    if (d.toDateString() === now.toDateString()) return `今天 ${hm}`;
    const yesterday = new Date(now);
    yesterday.setDate(now.getDate() - 1);
    if (d.toDateString() === yesterday.toDateString()) return `昨天 ${hm}`;
    return `${d.getMonth() + 1}月${d.getDate()}日 ${hm}`;
}

export function formatShortFingerprint(raw?: string): string {
    if (!raw) return "尚未生成绑定";
    const hex = raw.replace(/^sha256:/i, "").replace(/[^a-f0-9]/gi, "").toUpperCase();
    if (hex.length <= 16) return hex || raw;
    return `${hex.slice(0, 4)} · ${hex.slice(4, 8)} · … · ${hex.slice(-4)}`;
}

export function formatClockTime(iso?: string): string {
    if (!iso) return "";
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return "";
    return d.toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false });
}

export function formatDuration(startIso?: string, endIso?: string): string {
    if (!startIso || !endIso) return "";
    const ms = Date.parse(endIso) - Date.parse(startIso);
    if (!Number.isFinite(ms) || ms < 0) return "";
    if (ms < 1000) return `${ms} ms`;
    const sec = ms / 1000;
    if (sec < 60) return `${sec.toFixed(sec < 10 ? 1 : 0)} 秒`;
    return `${Math.floor(sec / 60)} 分 ${Math.round(sec % 60)} 秒`;
}

export function logSourceLabel(source: string): string {
    switch (source) {
        case "wss":
            return "连接";
        case "job":
            return "任务";
        case "elevation":
            return "确认";
        default:
            return "系统";
    }
}

export function logLevelLabel(level: string): string {
    switch (level) {
        case "error":
            return "错误";
        case "warn":
            return "警告";
        default:
            return "信息";
    }
}

export function extractHost(origin?: string): string {
    if (!origin) return "";
    try {
        return new URL(origin).host;
    } catch {
        return origin;
    }
}

export function accountDisplay(binding?: BindingInfo | null): { title: string; subtitle: string; initial: string; synced: boolean } {
    if (!binding) {
        return { title: "未登录绑定", subtitle: "点击绑定连接你的没烦恼创作账号", initial: "", synced: false };
    }
    const name = binding.userDisplayName?.trim() || binding.username?.trim();
    const host = extractHost(binding.serverOrigin);
    if (name) {
        const handle = binding.username && binding.username !== name ? `@${binding.username}` : binding.userEmail || host;
        return { title: name, subtitle: handle, initial: name.slice(0, 1).toUpperCase(), synced: true };
    }
    return {
        title: "已绑定没烦恼账号",
        subtitle: host || "设备凭证有效",
        initial: "",
        synced: false,
    };
}

export function resolveMfnAliasPath(cli?: CliPathStatus): string {
    return cli?.aliasMfnInPath || cli?.mfnInPath || cli?.aliasInPath || "";
}

export function tryParseObject(raw?: string): Record<string, unknown> | null {
    if (!raw || raw.trim() === "" || raw.trim() === "{}") return null;
    try {
        const parsed = JSON.parse(raw) as unknown;
        if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
            return parsed as Record<string, unknown>;
        }
    } catch {
        return null;
    }
    return null;
}

export function formatResultEntry(key: string, value: unknown, all: Record<string, unknown>): { label: string; text: string } | null {
    if (key === "arch" || key === "freeDiskBytes") return null;
    if (key === "os") return { label: "操作系统", text: osDisplayLabel(String(value), String(all.arch || "")) };
    if (key === "numCpu") return { label: "处理器核心", text: `${String(value)} 核` };
    if (key === "gpuName") return { label: "图形处理器", text: String(value) };
    if (key === "gpuVramMb") return { label: "显存容量", text: `${Math.round(Number(value) / 1024)} GB` };
    if (key === "memoryMb") return { label: "运行内存", text: `${Math.round(Number(value) / 1024)} GB` };
    if (key === "freeDiskMb") return { label: "可用磁盘", text: `${(Number(value) / 1024).toFixed(1)} GB` };
    if (key === "keystoreStatus") return { label: "密钥存储", text: keystoreDisplayLabel(String(value)) };
    if (key === "jianyingDraftsDetected") return { label: "剪映草稿箱", text: value ? "已识别" : "未识别" };
    if (key === "jianyingDraftsCount") return { label: "草稿数量", text: `${String(value)} 个` };
    if (key === "adapters" && Array.isArray(value)) {
        const names = value.map((a) => (a === "jianying" ? "剪映草稿" : a === "rag" ? "本地知识库" : a === "comfyui" ? "ComfyUI" : String(a)));
        return { label: "已启用能力", text: names.length > 0 ? names.join("、") : "无" };
    }
    if (key === "detectedTools" && value && typeof value === "object") {
        const keys = Object.keys(value as Record<string, unknown>);
        return { label: "已检测工具", text: `${keys.length} 项（${keys.map(formatToolName).join("、")}）` };
    }
    return {
        label: key,
        text: typeof value === "string" || typeof value === "number" || typeof value === "boolean" ? String(value) : JSON.stringify(value),
    };
}
