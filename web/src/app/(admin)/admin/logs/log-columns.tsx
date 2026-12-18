import { App, Button, Tag, Tooltip } from "antd";
import type { ColumnsType } from "antd/es/table";
import { Clock3, Download, ImageOff, Music2, Play, ZoomIn } from "lucide-react";

import type { ApiCallLog } from "@/services/api/admin";
import { ADMIN_CREDIT_SCALE } from "@/services/api/admin";
import { adminApiLogMediaURL } from "@/services/api/admin";
import { apiDownloadBlob } from "@/services/api/request";
import { capabilityText, logBillingLabel, logStatus, requestKindText, videoRecoveryAvailable, type LogView } from "./log-view";
import { useAuthedMediaUrl } from "@/hooks/use-authed-media-url";

export type LogColumn = ColumnsType<ApiCallLog>[number] & { width?: number };

const missing = <span className="text-zinc-400 dark:text-zinc-500">—</span>;

function formatCredits(micro?: number | null) {
    if (micro == null) return "-";
    return (micro / ADMIN_CREDIT_SCALE).toFixed(2);
}

function formatDuration(value: number) {
    if (!Number.isFinite(value) || value <= 0) return "0 ms";
    if (value >= 60_000) return `${(value / 60_000).toFixed(1)} min`;
    return value >= 1000 ? `${(value / 1000).toFixed(1)} s` : `${value} ms`;
}

function logCostMicrocredits(log: ApiCallLog): number | null {
    if (log.creditCostConfigured && log.creditCostMicrocredits != null) return log.creditCostMicrocredits;
    if (log.costAvailable && log.estimatedCostMicros != null) return log.estimatedCostMicros;
    return null;
}

function formatTime(value?: string) {
    if (!value) return "-";
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? value : date.toLocaleString("zh-CN", { hour12: false });
}

function durationClass(ms: number) {
    return ms >= 60_000 ? "text-amber-600 dark:text-amber-400" : "text-emerald-600 dark:text-emerald-400";
}

function RequestCell({ log }: { log: ApiCallLog }) {
    const endpoint = [log.method, log.path].filter(Boolean).join(" ");
    return (
        <div className="flex min-w-0 flex-col gap-0.5">
            <div className="flex min-w-0 items-center gap-2">
                <span className="shrink-0 rounded bg-zinc-100 px-1.5 py-0.5 text-xs text-zinc-600 dark:bg-zinc-800 dark:text-zinc-300">{capabilityText(log.capability)}</span>
                <span className="truncate font-medium text-zinc-900 dark:text-zinc-100" title={log.model}>{log.model || "未识别模型"}</span>
            </div>
            {endpoint ? <span className="truncate font-mono text-xs text-zinc-500 dark:text-zinc-400" title={endpoint}>{endpoint}</span> : null}
        </div>
    );
}

function RequestKindCell({ log }: { log: ApiCallLog }) {
    return (
        <div className="flex min-w-0 flex-col gap-0.5">
            <span className="truncate text-zinc-800 dark:text-zinc-200">{requestKindText(log.requestKind)}</span>
            {log.pollCount > 0 ? <span className="truncate text-xs text-zinc-500 dark:text-zinc-400">轮询 {log.pollCount} 次</span> : null}
        </div>
    );
}

function ExecutionCell({ log }: { log: ApiCallLog }) {
    const actor = log.userDisplayName || log.userAccount || "未知用户";
    const channel = log.channelName || "未记录渠道";
    const account = log.userAccount && log.userAccount !== actor ? ` (@${log.userAccount})` : "";
    return (
        <div className="flex min-w-0 flex-col gap-0.5">
            <span className="truncate text-zinc-800 dark:text-zinc-200" title={`${actor}${account}`}>
                {actor}
                {account ? <span className="text-zinc-500 dark:text-zinc-400">{account}</span> : null}
            </span>
            <span className="truncate text-xs text-zinc-500 dark:text-zinc-400" title={channel}>
                {channel}
            </span>
        </div>
    );
}

function DurationCell({ milliseconds }: { milliseconds: number }) {
    return (
        <span className={`inline-flex items-center gap-1 whitespace-nowrap font-mono text-xs ${durationClass(milliseconds)}`} title={`${milliseconds.toLocaleString()} 毫秒`}>
            <Clock3 size={12} aria-hidden="true" />
            {formatDuration(milliseconds)}
        </span>
    );
}

function MediaResult({ log, onPreview, showDownload }: { log: ApiCallLog; onPreview: (log: ApiCallLog) => void; showDownload: boolean }) {
    const { message } = App.useApp();
    const kind = log.mediaPreviewKind;
    const source = log.mediaPreviewUrl ? (log.mediaPreviewUrl.startsWith("/api/admin/") ? adminApiLogMediaURL(log.id) : log.mediaPreviewUrl) : "";
    const preview = useAuthedMediaUrl(kind === "image" && source ? source : undefined);
    if (!source || !kind) return missing;

    const download = async () => {
        try {
            if (!source.startsWith("/api/")) {
                window.open(source, "_blank", "noreferrer");
                return;
            }
            const blob = await apiDownloadBlob(`${source}?download=1`);
            const href = URL.createObjectURL(blob);
            const anchor = document.createElement("a");
            anchor.href = href;
            anchor.download = `${log.model || "media"}-${log.id}`;
            anchor.click();
            URL.revokeObjectURL(href);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "下载失败");
        }
    };

    return (
        <div className="flex items-center gap-1.5">
            <button
                type="button"
                className="relative h-10 w-10 overflow-hidden rounded-md border border-zinc-200 bg-zinc-100 dark:border-zinc-700 dark:bg-zinc-800"
                title={`预览${kind === "video" ? "视频" : kind === "audio" ? "音频" : "图片"}`}
                onClick={() => onPreview(log)}
            >
                {kind === "image" ? (
                    preview.error ? (
                        <span className="flex h-full w-full items-center justify-center text-zinc-400 dark:text-zinc-500">
                            <ImageOff size={16} aria-hidden="true" />
                        </span>
                    ) : preview.url ? (
                        <img src={preview.url} alt="生成结果" className="h-full w-full object-cover" />
                    ) : (
                        <span className="block h-full w-full animate-pulse bg-zinc-200 dark:bg-zinc-700" />
                    )
                ) : (
                    <span className="flex h-full w-full items-center justify-center bg-zinc-900 text-white">
                        {kind === "audio" ? <Music2 size={14} /> : <Play size={14} fill="currentColor" />}
                    </span>
                )}
                <span className="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/0 text-white opacity-0 transition hover:bg-black/35 hover:opacity-100">
                    {kind === "video" ? <Play size={14} fill="currentColor" /> : kind === "audio" ? <Music2 size={14} /> : <ZoomIn size={16} />}
                </span>
            </button>
            {showDownload ? (
                <button type="button" onClick={() => void download()} className="text-zinc-500 hover:text-zinc-800 dark:text-zinc-400 dark:hover:text-zinc-100" title="下载原文件" aria-label="下载原文件">
                    <Download size={14} />
                </button>
            ) : null}
        </div>
    );
}

function ResultCell({ log, showDelivery }: { log: ApiCallLog; showDelivery: boolean }) {
    const status = logStatus(log);
    const error = [log.error, log.errorCode].filter(Boolean).join(" · ");
    const httpStatus = log.statusCode > 0 ? `HTTP ${log.statusCode}` : "";
    let summary = httpStatus;
    if (error) summary = error;
    else if (status.tone === "error") summary = log.status === "failed" ? httpStatus || "未返回错误详情" : log.providerStatus || "未返回错误详情";
    else if (status.tone === "success" && log.requestKind === "create") {
        if (log.capability === "image" && log.mediaCount > 0) summary = `生成 ${log.mediaCount} 张图片`;
        if (log.capability === "text" && log.usageAvailable) summary = `输出 ${log.outputTokens.toLocaleString()} tokens`;
    }
    return (
        <div className="flex min-w-0 flex-col gap-0.5">
            <div className="flex min-w-0 items-center gap-1.5">
                <Tag color={status.tone === "success" ? "success" : status.tone === "warning" ? "warning" : "error"} className="!m-0">
                    {status.label}
                </Tag>
                {summary ? (
                    <Tooltip title={summary}>
                        <span className={`truncate text-xs ${error ? "text-red-600 dark:text-red-400" : "text-zinc-600 dark:text-zinc-300"}`}>{summary}</span>
                    </Tooltip>
                ) : null}
            </div>
            {showDelivery && log.mediaStage && log.mediaStage !== "completed" ? (
                <span className="truncate text-xs text-zinc-500 dark:text-zinc-400">媒体阶段：{log.mediaStage}</span>
            ) : null}
        </div>
    );
}

const baseColumns = (onDetail: (log: ApiCallLog) => void): LogColumn[] => [
    {
        key: "time",
        title: "时间",
        width: 160,
        render: (_, log) => <span className="whitespace-nowrap font-mono text-xs text-zinc-600 dark:text-zinc-300">{formatTime(log.startedAt || log.createdAt)}</span>,
    },
    { key: "request", title: "请求", width: 230, render: (_, log) => <RequestCell log={log} /> },
    {
        key: "task",
        title: "任务 ID",
        width: 150,
        render: (_, log) =>
            log.taskId ? (
                <Tooltip title={log.taskId}>
                    <span className="block truncate font-mono text-xs text-zinc-600 dark:text-zinc-300">{log.taskId}</span>
                </Tooltip>
            ) : (
                missing
            ),
    },
    { key: "requestKind", title: "请求类型", width: 110, render: (_, log) => <RequestKindCell log={log} /> },
    { key: "execution", title: "执行", width: 150, render: (_, log) => <ExecutionCell log={log} /> },
    {
        key: "protocol",
        title: "协议插件",
        width: 130,
        render: (_, log) =>
            log.protocolPluginId || log.protocolProviderId ? (
                <div className="flex min-w-0 flex-col">
                    <span className="truncate text-xs text-zinc-700 dark:text-zinc-200">{log.protocolPluginName || log.protocolPluginId || log.protocolProviderId}</span>
                    <span className="truncate text-[11px] text-zinc-400 dark:text-zinc-400">{[log.protocolPluginVersion, log.protocolProviderId].filter(Boolean).join(" · ")}</span>
                </div>
            ) : (
                <span className="text-xs text-zinc-400 dark:text-zinc-500">未记录</span>
            ),
    },
];

const billingColumns: LogColumn[] = [
    { key: "reserved", title: "预授权", align: "right", width: 96, render: (_, log) => (log.billingAvailable ? formatCredits(log.billingReservedMicrocredits) : missing) },
    { key: "settled", title: "实收", align: "right", width: 96, render: (_, log) => (log.billingAvailable && log.billingSettledMicrocredits != null ? formatCredits(log.billingSettledMicrocredits) : missing) },
    {
        key: "cost",
        title: "成本/扣点",
        align: "right",
        width: 100,
        render: (_, log) => {
            const cost = logCostMicrocredits(log);
            return cost == null ? missing : formatCredits(cost);
        },
    },
    {
        key: "billingOrder",
        title: "账单单号",
        width: 160,
        render: (_, log) =>
            log.billingOrderId ? (
                <Tooltip title={log.billingOrderId}>
                    <span className="block truncate font-mono text-xs text-zinc-600 dark:text-zinc-300">{log.billingOrderId}</span>
                </Tooltip>
            ) : (
                missing
            ),
    },
    {
        key: "billingStatus",
        title: "账务状态",
        width: 100,
        render: (_, log) => {
            const label = logBillingLabel(log);
            const tone = log.billingStatus === "settled" ? "success" : log.billingStatus === "uncertain" ? "warning" : "default";
            return <Tag color={tone} className="!m-0">{label}</Tag>;
        },
    },
    {
        key: "usage",
        title: "Tokens 入 / 出",
        align: "right",
        width: 150,
        render: (_, log) =>
            log.usageAvailable ? (
                <div className="flex flex-col text-xs">
                    <span>{log.inputTokens.toLocaleString()} / {log.outputTokens.toLocaleString()}</span>
                    {log.cachedTokens > 0 ? <span className="text-zinc-400 dark:text-zinc-500">缓存命中 {log.cachedTokens.toLocaleString()}</span> : null}
                    {Number(log.cacheWriteTokens) > 0 ? <span className="text-zinc-400 dark:text-zinc-500">缓存写入 {Number(log.cacheWriteTokens).toLocaleString()}</span> : null}
                </div>
            ) : (
                <span className="text-xs text-zinc-400 dark:text-zinc-500">未返回</span>
            ),
    },
];

export function getLogColumns(view: LogView, onDetail: (log: ApiCallLog) => void, onPreview: (log: ApiCallLog) => void): LogColumn[] {
    const all = view === "all";
    const diagnostics: LogColumn[] = [
        {
            key: "resolution",
            title: "分辨率",
            width: 110,
            render: (_, log) => (log.mediaWidth && log.mediaHeight ? <span className="font-mono text-xs text-zinc-600 dark:text-zinc-300">{log.mediaWidth}×{log.mediaHeight}</span> : missing),
        },
        { key: "duration", title: "耗时", width: 96, render: (_, log) => <DurationCell milliseconds={log.durationMs} /> },
        { key: "preview", title: "预览", width: all ? 112 : 76, render: (_, log) => <MediaResult log={log} onPreview={onPreview} showDownload={all} /> },
    ];
    return [
        ...baseColumns(onDetail),
        ...(view === "billing" ? [] : diagnostics),
        { key: "result", title: "结果", width: 190, render: (_, log) => <ResultCell log={log} showDelivery={all} /> },
        ...(view === "troubleshoot" ? [] : billingColumns),
        {
            key: "actions",
            title: "操作",
            width: 96,
            fixed: "right" as const,
            align: "right",
            render: (_, log) => (
                <Button size="small" onClick={() => onDetail(log)}>
                    {videoRecoveryAvailable(log) ? "恢复任务" : "查看"}
                </Button>
            ),
        },
    ];
}
