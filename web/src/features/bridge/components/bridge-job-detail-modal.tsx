import { Alert, Modal } from "antd";
import {
    AlertTriangle,
    Clapperboard,
    Database,
    Download,
    Film,
    Monitor,
    Sparkles,
    Terminal,
    Wrench,
} from "lucide-react";
import type { ReactNode } from "react";

import {
    bridgeChipClass,
    bridgeIconTileClass,
    formatBridgeArgKey,
    getBridgeCommandMeta,
    getBridgePhaseMeta,
    getBridgeReasonLabel,
    getBridgeReconcileMeta,
} from "../lib/labels";
import type { BridgeJob } from "../lib/types";
import { BridgeProbeCards, BridgeRawJsonDisclosure } from "./bridge-device-detail-modal";

function commandIconByKind(kind: string): ReactNode {
    switch (kind) {
        case "monitor":
            return <Monitor className="size-4" />;
        case "terminal":
        case "preset":
            return <Terminal className="size-4" />;
        case "jianying":
            return <Clapperboard className="size-4" />;
        case "rag":
            return <Database className="size-4" />;
        case "comfyui":
            return <Sparkles className="size-4" />;
        case "media":
            return <Film className="size-4" />;
        default:
            return <Wrench className="size-4" />;
    }
}

function formatBytes(bytes?: number): string {
    if (!bytes || bytes <= 0) return "64 KB";
    if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(bytes % (1024 * 1024) === 0 ? 0 : 1)} MB`;
    return `${Math.round(bytes / 1024)} KB`;
}

function formatTime(iso?: string): string {
    if (!iso) return "—";
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    return d.toLocaleString("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

function isProbePayload(
    obj: Record<string, unknown> | undefined,
): obj is { os?: string; arch?: string; numCpu?: number; keystoreStatus?: string; detectedTools?: Record<string, string> } {
    return Boolean(obj && (typeof obj.os === "string" || (obj.detectedTools && typeof obj.detectedTools === "object")));
}

export function BridgeJobDetailModal({ job, onClose }: { job: BridgeJob | null; onClose: () => void }) {
    const cmdMeta = job ? getBridgeCommandMeta(job.command) : null;
    const phaseMeta = job ? getBridgePhaseMeta(job.executionPhase) : null;
    const reconcileMeta = job ? getBridgeReconcileMeta(job.reconcileState) : null;
    const argEntries = job?.arguments ? Object.entries(job.arguments) : [];
    const showCancelChip = Boolean(job && job.cancelIntent !== "not_requested");
    const cancelText: Record<string, string> = {
        requested: "已请求取消",
        confirmed: "已确认取消",
        not_supported: "不支持取消",
        too_late: "已来不及取消",
    };

    return (
        <Modal
            open={Boolean(job)}
            onCancel={onClose}
            footer={null}
            width={980}
            centered
            destroyOnHidden
            title={job ? job.summary : "任务详情"}
        >
            {job && cmdMeta && phaseMeta && reconcileMeta ? (
                <div className="max-h-[75vh] space-y-4 overflow-y-auto pr-1">
                    <div className="flex items-start gap-3 rounded-xl border border-zinc-200/80 bg-zinc-50/60 p-3.5 dark:border-zinc-800 dark:bg-zinc-900/50">
                        <span className={bridgeIconTileClass(cmdMeta.tone, "lg")} aria-hidden="true">
                            {commandIconByKind(cmdMeta.kind)}
                        </span>
                        <div className="min-w-0 flex-1">
                            <div className="flex flex-wrap items-center gap-1.5">
                                <span className="text-sm font-semibold text-zinc-950 dark:text-zinc-100">{cmdMeta.title}</span>
                                <span className={bridgeChipClass(phaseMeta.tone)}>{phaseMeta.label}</span>
                                <span className={bridgeChipClass(reconcileMeta.tone)}>{reconcileMeta.label}</span>
                            </div>
                            <div className="mt-1 text-xs text-zinc-500 dark:text-zinc-400">
                                设备：{job.deviceName || job.deviceId} · 创建于 {formatTime(job.createdAt)}
                                {job.completedAt ? ` · 完成于 ${formatTime(job.completedAt)}` : ""}
                            </div>
                            {showCancelChip || job.exitCode !== undefined ? (
                                <div className="mt-2 flex flex-wrap gap-1.5">
                                    {showCancelChip ? (
                                        <span className={bridgeChipClass("warn")}>
                                            {cancelText[job.cancelIntent] || job.cancelIntent}
                                        </span>
                                    ) : null}
                                    {job.exitCode !== undefined ? (
                                        <span className={bridgeChipClass(job.exitCode === 0 ? "ok" : "danger", "font-mono")}>
                                            退出码 {job.exitCode}
                                        </span>
                                    ) : null}
                                </div>
                            ) : null}
                        </div>
                    </div>

                    {job.executionPhase === "awaiting_local_elevation" && job.elevationDetail ? (
                        <div
                            className="flex items-start gap-2.5 rounded-xl border border-amber-500/30 bg-amber-500/10 p-3 text-xs text-amber-800 dark:text-amber-200"
                            role="alert"
                        >
                            <AlertTriangle className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
                            <div>
                                <strong className="mr-1.5">等待电脑端二次确认：</strong>
                                <span>{getBridgeReasonLabel(job.elevationDetail)}</span>
                            </div>
                        </div>
                    ) : null}

                    {job.progressPct && job.progressPct > 0 && job.progressPct < 100 ? (
                        <div className="space-y-1.5">
                            <div className="flex items-center justify-between text-xs">
                                <span className="font-medium text-zinc-800 dark:text-zinc-200">{job.progressMessage || "执行进度"}</span>
                                <span className={bridgeChipClass("mono")}>{job.progressPct}%</span>
                            </div>
                            <div className="h-1.5 w-full overflow-hidden rounded-full bg-zinc-200 dark:bg-zinc-800">
                                <div className="h-full rounded-full bg-blue-600 transition-all" style={{ width: `${job.progressPct}%` }} />
                            </div>
                        </div>
                    ) : null}

                    {job.outputArtifacts && job.outputArtifacts.length > 0 ? (
                        <div className="space-y-2">
                            <div className="flex items-center justify-between">
                                <span className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">产出跨设备文件</span>
                                <span className={bridgeChipClass("neutral")}>{job.outputArtifacts.length} 个</span>
                            </div>
                            <div className="grid gap-2.5 sm:grid-cols-2">
                                {job.outputArtifacts.map((art) => (
                                    <a
                                        key={art.artifactId}
                                        href={`/api/bridge/artifacts/${encodeURIComponent(art.artifactId)}/download`}
                                        className="flex items-center gap-2.5 rounded-xl border border-zinc-200/80 bg-zinc-50/60 p-2.5 no-underline transition hover:border-zinc-400 dark:border-zinc-800 dark:bg-zinc-900/40"
                                    >
                                        <span className={bridgeIconTileClass("green")} aria-hidden="true">
                                            <Download className="size-4" />
                                        </span>
                                        <div className="min-w-0 flex-1">
                                            <div className="truncate text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                                                {art.filename}
                                            </div>
                                            <div className="text-[11px] text-zinc-500">
                                                {art.sizeBytes ? formatBytes(art.sizeBytes) : "点击下载"}
                                            </div>
                                        </div>
                                    </a>
                                ))}
                            </div>
                        </div>
                    ) : null}

                    {job.errorMessage ? <Alert type="error" showIcon title={job.errorMessage} /> : null}

                    {job.result ? (
                        isProbePayload(job.result) ? (
                            <BridgeProbeCards probe={job.result} />
                        ) : (
                            <div className="space-y-2">
                                <div className="flex items-center justify-between">
                                    <span className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">执行结果摘要</span>
                                    <span className={bridgeChipClass("neutral")}>不可信外部数据</span>
                                </div>
                                <div className="grid gap-2 sm:grid-cols-2">
                                    {Object.entries(job.result).map(([k, v]) => (
                                        <div
                                            key={k}
                                            className="rounded-lg border border-zinc-200/80 bg-zinc-50/50 p-2.5 text-xs dark:border-zinc-800 dark:bg-zinc-900/40"
                                        >
                                            <div className="text-[11px] text-zinc-500">{k}</div>
                                            <div className="mt-0.5 break-all font-mono text-zinc-900 dark:text-zinc-100">
                                                {typeof v === "string" || typeof v === "number" || typeof v === "boolean"
                                                    ? String(v)
                                                    : JSON.stringify(v)}
                                            </div>
                                        </div>
                                    ))}
                                </div>
                            </div>
                        )
                    ) : null}

                    <div className="space-y-2">
                        <span className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">请求参数</span>
                        {argEntries.length === 0 ? (
                            <div className="rounded-xl border border-dashed border-zinc-200 p-3 text-xs text-zinc-500 dark:border-zinc-800 dark:text-zinc-400">
                                无需额外参数（只读环境探测或无参调用）。
                            </div>
                        ) : (
                            <div className="grid gap-2 sm:grid-cols-2">
                                {argEntries.map(([k, v]) => (
                                    <div
                                        key={k}
                                        className="rounded-lg border border-zinc-200/80 bg-zinc-50/50 p-2.5 text-xs dark:border-zinc-800 dark:bg-zinc-900/40"
                                    >
                                        <div className="text-[11px] text-zinc-500">{formatBridgeArgKey(k)}</div>
                                        <div className="mt-0.5 break-all font-mono text-zinc-900 dark:text-zinc-100">
                                            {typeof v === "string" || typeof v === "number" || typeof v === "boolean"
                                                ? String(v)
                                                : JSON.stringify(v)}
                                        </div>
                                    </div>
                                ))}
                            </div>
                        )}
                    </div>

                    {job.outputTail ? (
                        <div className="space-y-2">
                            <div className="flex items-center justify-between">
                                <span className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">命令输出尾部</span>
                                {job.outputTruncated ? <span className={bridgeChipClass("warn")}>已截断，完整日志保留在本机</span> : null}
                            </div>
                            <pre className="m-0 max-h-60 overflow-auto rounded-xl border border-zinc-200 bg-zinc-50 p-3 font-mono text-xs text-zinc-800 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-200">
                                {job.outputTail}
                            </pre>
                        </div>
                    ) : null}

                    <BridgeRawJsonDisclosure data={{ arguments: job.arguments ?? {}, result: job.result ?? null }} />
                </div>
            ) : null}
        </Modal>
    );
}
