import { App, Modal } from "antd";
import {
    Bot,
    CheckCircle2,
    ChevronDown,
    ChevronRight,
    Clapperboard,
    Code2,
    Copy,
    Cpu,
    Database,
    Film,
    FolderOpen,
    GitBranch,
    HardDrive,
    KeyRound,
    Monitor,
    Package,
    ShieldCheck,
    Sparkles,
    Terminal,
    Wrench,
} from "lucide-react";
import { useState, type ReactNode } from "react";

import {
    bridgeChipClass,
    bridgeIconTileClass,
    getBridgeAdapterLabel,
    getBridgeKeystoreLabel,
    getBridgeMcpStatusLabel,
    getBridgeOsLabel,
    type BridgeIconTone,
} from "../lib/labels";
import type { BridgeDevice } from "../lib/types";

type ToolMeta = {
    label: string;
    desc: string;
    tone: BridgeIconTone;
    icon: ReactNode;
};

const TOOL_CATALOG: Record<string, ToolMeta> = {
    ffmpeg: { label: "FFmpeg", desc: "视频剪辑、压制转码、合成与抽帧", tone: "orange", icon: <Film className="size-4" /> },
    ffprobe: { label: "FFprobe", desc: "读取视频分辨率、帧率、时长与音轨", tone: "amber", icon: <Clapperboard className="size-4" /> },
    node: { label: "Node.js", desc: "运行 JavaScript 脚本与本地 MCP 服务", tone: "green", icon: <Code2 className="size-4" /> },
    npx: { label: "npx", desc: "按需运行社区 CLI 与临时工具包", tone: "green", icon: <Package className="size-4" /> },
    python: { label: "Python", desc: "运行自动化脚本、数据处理与 AI 工具", tone: "blue", icon: <Terminal className="size-4" /> },
    python3: { label: "Python 3", desc: "运行自动化脚本、数据处理与 AI 工具", tone: "blue", icon: <Terminal className="size-4" /> },
    git: { label: "Git", desc: "管理代码仓库与协作版本历史", tone: "rose", icon: <GitBranch className="size-4" /> },
    claude: { label: "Claude Code", desc: "本机 Claude 命令行编程与协作 Agent", tone: "violet", icon: <Bot className="size-4" /> },
    codex: { label: "Codex CLI", desc: "本机 Codex 命令行编程与协作 Agent", tone: "cyan", icon: <Sparkles className="size-4" /> },
    cursor: { label: "Cursor", desc: "本机 Cursor AI 编辑器环境", tone: "blue", icon: <Code2 className="size-4" /> },
    jianying: { label: "剪映草稿箱", desc: "支持直接写入标准剪映草稿工程", tone: "orange", icon: <Clapperboard className="size-4" /> },
    comfyui: { label: "ComfyUI", desc: "本机 GPU 工作流渲染（8188 在线）", tone: "violet", icon: <Sparkles className="size-4" /> },
    ollama: { label: "Ollama", desc: "本地大模型推理服务（11434 在线）", tone: "green", icon: <Bot className="size-4" /> },
    vllm: { label: "vLLM", desc: "高性能本地推理服务（8000 在线）", tone: "blue", icon: <Cpu className="size-4" /> },
    sglang: { label: "SGLang", desc: "本地推理引擎（30000 在线）", tone: "cyan", icon: <Cpu className="size-4" /> },
    qdrant: { label: "Qdrant", desc: "本地向量数据库（6333 在线）", tone: "rose", icon: <Database className="size-4" /> },
    ragflow: { label: "RAGFlow", desc: "本地 RAG 知识库服务（9380 在线）", tone: "amber", icon: <Database className="size-4" /> },
    eagle: { label: "Eagle", desc: "本地素材库客户端（41595 在线）", tone: "blue", icon: <FolderOpen className="size-4" /> },
    blender: { label: "Blender", desc: "3D 场景与分镜白模渲染工具", tone: "orange", icon: <Package className="size-4" /> },
};

function toolMeta(name: string): ToolMeta {
    const key = name.trim().toLowerCase();
    return TOOL_CATALOG[key] ?? { label: name, desc: "已探测到可执行环境", tone: "neutral", icon: <Wrench className="size-4" /> };
}

function cleanVersion(raw: string): string {
    const text = raw.trim();
    if (!text) return "已安装";
    if (text.toLowerCase() === "installed") return "已安装";
    if (text.toLowerCase() === "loopback-online") return "在线";
    if (text.toLowerCase() === "drafts-ready") return "已识别";
    const match = text.match(/v?(\d+\.\d+(?:\.\d+)?)/i);
    if (match) return `v${match[1]}`;
    return text.length > 24 ? `${text.slice(0, 24)}…` : text;
}

const LOCAL_CREATIVE_CAPABILITIES: ReadonlyArray<{ title: string; desc: string }> = [
    { title: "本机 ComfyUI 渲染", desc: "对接本机 8188 工作流渲染引擎" },
    { title: "剪映草稿工程导出", desc: "直接写入本机剪映标准草稿箱" },
    { title: "FFmpeg 音视频质检", desc: "本地提取时长、分辨率、编码与帧率" },
    { title: "本地参考资料库 RAG", desc: "本地语义检索与素材入库（入库需本机确认）" },
    { title: "本地第三方 MCP 宿主", desc: "仅放行经白名单授权的本地 MCP 工具" },
];

export function BridgeProbeCards({
    probe,
}: {
    probe: {
        os?: string;
        arch?: string;
        numCpu?: number;
        memoryMb?: number;
        freeDiskMb?: number;
        gpuName?: string;
        gpuVramMb?: number;
        jianyingDraftsDetected?: boolean;
        jianyingDraftsCount?: number;
        adapters?: string[];
        keystoreStatus?: string;
        detectedTools?: Record<string, string>;
    };
}) {
    const sys = getBridgeOsLabel(probe.os, probe.arch);
    const tools = Object.entries(probe.detectedTools ?? {}).sort(([a], [b]) => a.localeCompare(b));

    return (
        <div className="space-y-4">
            <div className="grid gap-3 sm:grid-cols-3">
                <div className="flex items-start gap-3 rounded-xl border border-zinc-200/80 bg-zinc-50/60 p-3 dark:border-zinc-800 dark:bg-zinc-900/50">
                    <span className={bridgeIconTileClass("blue")} aria-hidden="true">
                        <Monitor className="size-4" />
                    </span>
                    <div className="min-w-0">
                        <div className="text-[11px] text-zinc-500">操作系统</div>
                        <div className="truncate text-sm font-semibold text-zinc-950 dark:text-zinc-100">{sys.title}</div>
                        <div className="truncate text-xs text-zinc-500 dark:text-zinc-400">{sys.subtitle}</div>
                    </div>
                </div>
                <div className="flex items-start gap-3 rounded-xl border border-zinc-200/80 bg-zinc-50/60 p-3 dark:border-zinc-800 dark:bg-zinc-900/50">
                    <span className={bridgeIconTileClass("violet")} aria-hidden="true">
                        <Cpu className="size-4" />
                    </span>
                    <div className="min-w-0">
                        <div className="text-[11px] text-zinc-500">{probe.gpuName ? "GPU 与算力" : "处理器核心"}</div>
                        <div className="truncate text-sm font-semibold text-zinc-950 dark:text-zinc-100">
                            {probe.gpuName ? probe.gpuName : probe.numCpu ? `${probe.numCpu} 核` : "—"}
                        </div>
                        <div className="truncate text-xs text-zinc-500 dark:text-zinc-400">
                            {probe.gpuVramMb
                                ? `显存 ${Math.round(probe.gpuVramMb / 1024)} GB · ${probe.numCpu ?? 0} 核`
                                : `${probe.numCpu ?? 0} 核 · 本地并行算力`}
                        </div>
                    </div>
                </div>
                <div className="flex items-start gap-3 rounded-xl border border-zinc-200/80 bg-zinc-50/60 p-3 dark:border-zinc-800 dark:bg-zinc-900/50">
                    <span className={bridgeIconTileClass("green")} aria-hidden="true">
                        {probe.memoryMb || probe.freeDiskMb ? <HardDrive className="size-4" /> : <KeyRound className="size-4" />}
                    </span>
                    <div className="min-w-0">
                        <div className="text-[11px] text-zinc-500">{probe.memoryMb ? "内存 / 可用磁盘" : "凭证存储"}</div>
                        <div className="truncate text-sm font-semibold text-zinc-950 dark:text-zinc-100">
                            {probe.memoryMb
                                ? `${Math.round(probe.memoryMb / 1024)} GB / ${probe.freeDiskMb ? `${Math.round(probe.freeDiskMb / 1024)} GB` : "—"}`
                                : getBridgeKeystoreLabel(probe.keystoreStatus)}
                        </div>
                        <div className="truncate text-xs text-zinc-500 dark:text-zinc-400">
                            {getBridgeKeystoreLabel(probe.keystoreStatus)}
                        </div>
                    </div>
                </div>
            </div>

            {probe.jianyingDraftsDetected || (probe.adapters && probe.adapters.length > 0) ? (
                <div className="flex flex-wrap items-center gap-1.5">
                    {probe.jianyingDraftsDetected ? (
                        <span className={bridgeChipClass("warn")}>剪映草稿箱已识别（{probe.jianyingDraftsCount ?? 0} 个草稿）</span>
                    ) : null}
                    {(probe.adapters ?? []).map((ad) => (
                        <span key={ad} className={bridgeChipClass("ok")}>
                            已启用：{getBridgeAdapterLabel(ad)}
                        </span>
                    ))}
                </div>
            ) : null}

            <div className="space-y-2.5">
                <div className="flex items-center justify-between gap-2">
                    <span className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">已检测到的本机工具</span>
                    <span className={bridgeChipClass("neutral")}>{tools.length} 项</span>
                </div>
                {tools.length === 0 ? (
                    <div className="rounded-xl border border-dashed border-zinc-200 p-3.5 text-xs text-zinc-500 dark:border-zinc-800 dark:text-zinc-400">
                        尚未检测到常用视频、脚本或 Agent 工具。
                    </div>
                ) : (
                    <div className="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-3">
                        {tools.map(([name, rawVer]) => {
                            const meta = toolMeta(name);
                            const ver = cleanVersion(rawVer);
                            return (
                                <div
                                    key={name}
                                    className="flex items-center gap-2.5 rounded-xl border border-zinc-200/80 bg-zinc-50/50 p-2.5 dark:border-zinc-800 dark:bg-zinc-900/40"
                                    title={rawVer}
                                >
                                    <span className={bridgeIconTileClass(meta.tone)} aria-hidden="true">
                                        {meta.icon}
                                    </span>
                                    <div className="min-w-0 flex-1">
                                        <div className="flex items-center justify-between gap-1.5">
                                            <span className="truncate text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                                                {meta.label}
                                            </span>
                                            <span className={bridgeChipClass("mono")}>{ver}</span>
                                        </div>
                                        <div className="truncate text-[11px] text-zinc-500 dark:text-zinc-400">{meta.desc}</div>
                                    </div>
                                    <CheckCircle2 className="size-4 shrink-0 text-emerald-500" aria-label="可用" />
                                </div>
                            );
                        })}
                    </div>
                )}
            </div>
        </div>
    );
}

export function BridgeRawJsonDisclosure({ label = "查看原始 JSON（开发者排查）", data }: { label?: string; data: unknown }) {
    const { message } = App.useApp();
    const [open, setOpen] = useState(false);
    const jsonText = JSON.stringify(data, null, 2);

    const handleCopy = () => {
        void navigator.clipboard
            ?.writeText(jsonText)
            .then(() => message.success("已复制原始 JSON"))
            .catch(() => message.warning("复制失败，请手动选中复制"));
    };

    return (
        <div className="overflow-hidden rounded-xl border border-zinc-200/80 dark:border-zinc-800">
            <div className="flex items-center justify-between gap-2 bg-zinc-50/70 px-3.5 py-2 dark:bg-zinc-900/50">
                <button
                    type="button"
                    className="inline-flex cursor-pointer items-center gap-1.5 text-xs font-medium text-zinc-700 dark:text-zinc-300"
                    onClick={() => setOpen((v) => !v)}
                    aria-expanded={open}
                >
                    {open ? <ChevronDown className="size-3.5" aria-hidden="true" /> : <ChevronRight className="size-3.5" aria-hidden="true" />}
                    <span>{label}</span>
                </button>
                {open ? (
                    <button
                        type="button"
                        className="inline-flex cursor-pointer items-center gap-1 rounded px-2 py-0.5 text-xs text-zinc-600 hover:bg-zinc-200/70 dark:text-zinc-400 dark:hover:bg-zinc-800"
                        onClick={handleCopy}
                    >
                        <Copy className="size-3.5" aria-hidden="true" />
                        <span>复制</span>
                    </button>
                ) : null}
            </div>
            {open ? (
                <pre className="m-0 max-h-72 overflow-auto border-t border-zinc-200/80 bg-white p-3 font-mono text-xs text-zinc-800 dark:border-zinc-800 dark:bg-zinc-950 dark:text-zinc-200">
                    {jsonText}
                </pre>
            ) : null}
        </div>
    );
}

export function BridgeDeviceDetailModal({ device, onClose }: { device: BridgeDevice | null; onClose: () => void }) {
    const cap = device?.capabilities;
    const trust = cap?.trustProfile;
    const mcpGrants = trust?.mcpServers ?? [];
    const servers = cap?.mcpServers ?? [];

    return (
        <Modal
            open={Boolean(device)}
            onCancel={onClose}
            footer={null}
            width={980}
            centered
            destroyOnHidden
            title={device ? `${device.name} · 能力与本地 MCP` : "能力详情"}
        >
            {device ? (
                <div className="max-h-[75vh] space-y-5 overflow-y-auto pr-1">
                    {cap?.probe ? (
                        <BridgeProbeCards probe={cap.probe} />
                    ) : (
                        <div className="rounded-xl border border-dashed border-zinc-200 p-4 text-xs text-zinc-500 dark:border-zinc-800 dark:text-zinc-400">
                            该设备尚未上报环境探测结果，请在设备卡片点击「环境探测」。
                        </div>
                    )}

                    <div className="space-y-2.5">
                        <div className="flex items-center justify-between gap-2">
                            <span className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">本机安全策略与 5 大确定性创作能力</span>
                            <span className={bridgeChipClass("mono")}>授权 v{trust?.grantRevision ?? device.grantRevision}</span>
                        </div>
                        <div className="flex items-start gap-2.5 rounded-xl border border-zinc-200/80 bg-zinc-50/50 p-3 dark:border-zinc-800 dark:bg-zinc-900/40">
                            <span className={bridgeIconTileClass("green")} aria-hidden="true">
                                <ShieldCheck className="size-4" />
                            </span>
                            <div className="min-w-0 flex-1 space-y-2">
                                <div>
                                    <div className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                                        零远程 Shell · 仅开放 5 项确定性创作能力
                                    </div>
                                    <div className="mt-0.5 text-[11px] text-zinc-500 dark:text-zinc-400">
                                        所有本地任务均经两阶段 30 秒 StartPermit 安全门校验，且已物理移除远程 Shell 执行。
                                    </div>
                                </div>
                                <div className="flex flex-wrap gap-1.5">
                                    {LOCAL_CREATIVE_CAPABILITIES.map((item) => (
                                        <span key={item.title} className={bridgeChipClass("neutral")} title={item.desc}>
                                            {item.title}
                                        </span>
                                    ))}
                                </div>
                                {mcpGrants.length > 0 ? (
                                    <div className="flex flex-wrap gap-1.5 pt-1">
                                        {mcpGrants.map((grant) => (
                                            <span key={grant.serverId} className={bridgeChipClass("info")}>
                                                MCP 授权：{grant.serverId}（{grant.mode} · {grant.allowedTools?.length ?? 0} 工具）
                                            </span>
                                        ))}
                                    </div>
                                ) : null}
                            </div>
                        </div>
                    </div>

                    <div className="space-y-2.5">
                        <div className="flex items-center justify-between gap-2">
                            <span className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">已同步本地 MCP 服务</span>
                            <span className={bridgeChipClass("neutral")}>{servers.length} 个服务</span>
                        </div>
                        {servers.length === 0 ? (
                            <div className="rounded-xl border border-dashed border-zinc-200 p-3.5 text-xs text-zinc-500 dark:border-zinc-800 dark:text-zinc-400">
                                尚未接入本地 MCP 服务。在桌面客户端「本地 MCP」中添加 Blender / Playwright 等服务后会自动同步工具列表。
                            </div>
                        ) : (
                            <div className="space-y-2.5">
                                {servers.map((srv) => (
                                    <div key={srv.serverId} className="overflow-hidden rounded-xl border border-zinc-200/80 dark:border-zinc-800">
                                        <div className="flex items-center justify-between gap-2 bg-zinc-50/70 px-3.5 py-2.5 dark:bg-zinc-900/50">
                                            <div className="flex min-w-0 items-center gap-2.5">
                                                <span className={bridgeIconTileClass("violet")} aria-hidden="true">
                                                    <Wrench className="size-4" />
                                                </span>
                                                <div className="min-w-0">
                                                    <div className="truncate text-xs font-semibold text-zinc-900 dark:text-zinc-100">{srv.alias}</div>
                                                    <div className="text-[11px] text-zinc-500">版本 rev {srv.revision}</div>
                                                </div>
                                            </div>
                                            <span className={bridgeChipClass(srv.status === "online" ? "ok" : "neutral")}>
                                                {getBridgeMcpStatusLabel(srv.status)}
                                            </span>
                                        </div>
                                        {(srv.tools ?? []).length > 0 ? (
                                            <div className="divide-y divide-zinc-200/70 px-3.5 dark:divide-zinc-800">
                                                {(srv.tools ?? []).map((t) => (
                                                    <div key={t.name} className="flex items-center justify-between gap-3 py-2 text-xs">
                                                        <div className="min-w-0">
                                                            <div className="font-mono font-medium text-zinc-900 dark:text-zinc-100">{t.name}</div>
                                                            {t.description ? (
                                                                <div className="text-[11px] text-zinc-500 dark:text-zinc-400">{t.description}</div>
                                                            ) : null}
                                                        </div>
                                                        <span className={bridgeChipClass(t.whitelisted ? "ok" : "neutral")}>
                                                            {t.whitelisted ? "已加白名单" : "未授权"}
                                                        </span>
                                                    </div>
                                                ))}
                                            </div>
                                        ) : null}
                                    </div>
                                ))}
                            </div>
                        )}
                    </div>

                    <BridgeRawJsonDisclosure data={cap ?? { message: "尚未上报能力快照" }} />
                </div>
            ) : null}
        </Modal>
    );
}
