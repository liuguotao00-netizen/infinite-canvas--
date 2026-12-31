import { cn } from "@/shared/lib/utils";
import type { BridgeJob } from "./types";

export type BridgeIconTone = "blue" | "green" | "orange" | "violet" | "cyan" | "rose" | "amber" | "neutral";
type BridgeBadgeTone = "neutral" | "ok" | "warn" | "danger" | "info" | "mono";

type BridgeCommandMeta = {
    title: string;
    shortTitle: string;
    tone: BridgeIconTone;
    kind: "monitor" | "mcp" | "terminal" | "preset" | "jianying" | "rag" | "comfyui" | "media";
};

/** 浅深色自适应徽章样式（零硬编码黑白底色）。 */
export function bridgeChipClass(tone: BridgeBadgeTone = "neutral", extra?: string): string {
    const base = "inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-[11.5px] font-medium leading-4";
    const map: Record<BridgeBadgeTone, string> = {
        neutral: "border-zinc-200/90 bg-zinc-100/80 text-zinc-700 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-300",
        ok: "border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300",
        warn: "border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300",
        danger: "border-red-500/30 bg-red-500/10 text-red-700 dark:text-red-300",
        info: "border-blue-500/30 bg-blue-500/10 text-blue-700 dark:text-blue-300",
        mono: "border-zinc-200/90 bg-zinc-100/80 font-mono text-zinc-700 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-300",
    };
    return cn(base, map[tone], extra);
}

/** 浅深色自适应图标方块配色。 */
export function bridgeIconTileClass(tone: BridgeIconTone = "neutral", size: "md" | "lg" = "md"): string {
    const dim = size === "lg" ? "size-10 rounded-xl" : "size-8 rounded-lg";
    const map: Record<BridgeIconTone, string> = {
        blue: "bg-blue-500/12 text-blue-600 dark:text-blue-400",
        green: "bg-emerald-500/12 text-emerald-600 dark:text-emerald-400",
        orange: "bg-orange-500/12 text-orange-600 dark:text-orange-400",
        violet: "bg-violet-500/12 text-violet-600 dark:text-violet-400",
        cyan: "bg-cyan-500/12 text-cyan-600 dark:text-cyan-400",
        rose: "bg-rose-500/12 text-rose-600 dark:text-rose-400",
        amber: "bg-amber-500/12 text-amber-600 dark:text-amber-400",
        neutral: "bg-zinc-500/12 text-zinc-600 dark:text-zinc-300",
    };
    return cn("inline-flex shrink-0 items-center justify-center", dim, map[tone]);
}

export function getBridgeCommandMeta(cmd: string): BridgeCommandMeta {
    switch (cmd) {
        case "probe.system":
            return { title: "环境探测与软件检测", shortTitle: "环境探测", tone: "blue", kind: "monitor" };
        case "mcp.list_tools":
            return { title: "读取本地 MCP 工具清单", shortTitle: "工具清单", tone: "violet", kind: "mcp" };
        case "mcp.call_tool":
            return { title: "调用本地 MCP 工具", shortTitle: "本地 MCP", tone: "violet", kind: "mcp" };
        case "jianying.create_draft":
            return { title: "生成剪映工程草稿", shortTitle: "剪映草稿", tone: "orange", kind: "jianying" };
        case "rag.search":
            return { title: "本地知识库检索", shortTitle: "RAG 检索", tone: "amber", kind: "rag" };
        case "rag.ingest":
            return { title: "写入本地知识库", shortTitle: "RAG 入库", tone: "amber", kind: "rag" };
        case "comfyui.run_workflow":
            return { title: "运行本地 ComfyUI 工作流", shortTitle: "ComfyUI 渲染", tone: "violet", kind: "comfyui" };
        case "media.inspect":
            return { title: "媒体文件质检分析", shortTitle: "媒体质检", tone: "cyan", kind: "media" };
        default:
            return { title: cmd || "本地任务", shortTitle: cmd || "本地任务", tone: "neutral", kind: "mcp" };
    }
}

export function getBridgePhaseMeta(phase: string): { label: string; tone: BridgeBadgeTone } {
    switch (phase) {
        case "succeeded":
            return { label: "执行成功", tone: "ok" };
        case "failed":
            return { label: "执行失败", tone: "danger" };
        case "rejected":
            return { label: "已拒绝", tone: "danger" };
        case "cancelled":
            return { label: "已取消", tone: "neutral" };
        case "awaiting_local_elevation":
            return { label: "等待本机确认", tone: "warn" };
        case "running":
        case "starting":
        case "start_authorized":
        case "submitted":
            return { label: "执行中", tone: "info" };
        case "queued":
            return { label: "排队中", tone: "info" };
        case "offered":
            return { label: "已送达设备", tone: "info" };
        case "prepared":
            return { label: "准备就绪", tone: "neutral" };
        default:
            return { label: "处理中", tone: "neutral" };
    }
}

export function getBridgeReconcileMeta(state: BridgeJob["reconcileState"]): { label: string; tone: BridgeBadgeTone } {
    switch (state) {
        case "outcome_unknown":
            return { label: "结果待确认", tone: "danger" };
        case "reconciling":
            return { label: "核对中", tone: "warn" };
        case "human_reconciled":
            return { label: "已人工核对", tone: "info" };
        default:
            return { label: "已确认回执", tone: "neutral" };
    }
}

export function getBridgePairStatusMeta(status?: string): { label: string; tone: BridgeBadgeTone } {
    switch (status) {
        case "pending":
            return { label: "等待确认", tone: "info" };
        case "approved":
            return { label: "已确认", tone: "ok" };
        case "consumed":
            return { label: "已完成绑定", tone: "ok" };
        case "denied":
            return { label: "已拒绝", tone: "danger" };
        case "expired":
            return { label: "已过期", tone: "warn" };
        default:
            return { label: "待核对", tone: "neutral" };
    }
}

export function getBridgeOsLabel(os?: string, arch?: string): { title: string; subtitle: string; full: string } {
    const o = (os || "").toLowerCase();
    const a = (arch || "").toLowerCase();
    if (o === "darwin") {
        const sub = a === "arm64" ? "Apple 芯片" : a === "amd64" || a === "x86_64" ? "Intel 芯片" : a || "桌面系统";
        return { title: "macOS", subtitle: sub, full: `macOS · ${sub}` };
    }
    if (o === "windows") {
        const sub = a === "amd64" || a === "x86_64" ? "64 位" : a === "arm64" ? "ARM64" : a || "桌面系统";
        return { title: "Windows", subtitle: sub, full: `Windows · ${sub}` };
    }
    if (o === "linux") {
        const sub = a === "amd64" || a === "x86_64" ? "64 位" : a === "arm64" ? "ARM64" : a || "服务器 / 桌面";
        return { title: "Linux", subtitle: sub, full: `Linux · ${sub}` };
    }
    return { title: os || "未知系统", subtitle: arch || "—", full: [os, arch].filter(Boolean).join(" · ") || "未知系统" };
}

export function getBridgeKeystoreLabel(status?: string): string {
    switch ((status || "").toLowerCase()) {
        case "macos-keychain":
            return "macOS 系统钥匙串";
        case "windows-dpapi":
            return "Windows 安全密钥库";
        case "secret-service":
            return "Linux 系统密钥服务";
        case "file-0600":
            return "本地受保护文件 (0600)";
        default:
            return status || "系统默认密钥库";
    }
}

export function getBridgeAdapterLabel(adapter: string): string {
    switch (adapter.toLowerCase()) {
        case "jianying":
            return "剪映草稿";
        case "rag":
            return "本地知识库";
        case "comfyui":
            return "ComfyUI 算力";
        default:
            return adapter;
    }
}

export function getBridgeMcpStatusLabel(status?: string): string {
    switch ((status || "").toLowerCase()) {
        case "online":
            return "在线";
        case "offline":
            return "离线";
        case "error":
            return "异常";
        case "disabled":
            return "已停用";
        default:
            return status || "未知";
    }
}

export function getBridgeReasonLabel(reason?: string): string {
    switch (reason) {
        case "tool_not_whitelisted":
            return "该工具未加入白名单";
        case "mcp_revision_changed":
            return "本地工具配置已变更";
        case "timeout_exceeded":
            return "超时时间超出本机上限";
        case "grant_expired":
            return "本机信任授权已过期";
        case "grant_revision_mismatch":
            return "本机信任策略已更新";
        case "denied_by_local_policy":
            return "被本机安全策略拒绝";
        case "elevation_timeout":
            return "本机确认已超时";
        case "device_revoked":
            return "设备已被撤销";
        case "device_paused":
            return "设备已暂停接单";
        case "device_offline":
            return "设备当前离线";
        case "capability_mismatch":
            return "设备暂不支持此能力";
        case "invalid_payload":
            return "任务参数无效";
        case "adapter_disabled":
            return "对应垂类能力尚未开启";
        case "device_at_capacity":
            return "设备并发已满";
        case "artifact_error":
            return "跨设备文件传输异常";
        default:
            return reason || "需要本机人工确认";
    }
}

export function formatShortFingerprint(raw?: string): string {
    if (!raw) return "—";
    const hex = raw
        .replace(/^sha256:/i, "")
        .replace(/[^a-f0-9]/gi, "")
        .toUpperCase();
    if (hex.length <= 16) return hex || raw;
    return `${hex.slice(0, 4)} · ${hex.slice(4, 8)} · … · ${hex.slice(-4)}`;
}

export function formatBridgeArgKey(key: string): string {
    const map: Record<string, string> = {
        serverId: "MCP 服务",
        serverAlias: "MCP 别名",
        toolName: "工具名称",
        arguments: "工具参数",
        query: "检索关键词",
        topK: "返回条数",
        title: "标题",
        content: "内容",
        workflow: "工作流",
        draftName: "草稿名称",
        clips: "分镜片段",
        subtitles: "字幕列表",
        audioTracks: "音轨列表",
        filePath: "文件路径",
        artifactId: "产物编号",
        inputArtifactIds: "输入产物列表",
        outputFilename: "输出文件名",
    };
    return map[key] ?? key;
}
