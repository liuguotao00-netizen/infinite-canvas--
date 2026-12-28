import type { CSSProperties } from "react";
import { Button, Progress, Tag, Typography } from "antd";
import {
    AlertTriangle,
    Bug,
    CheckCircle2,
    CloudUpload,
    Copy,
    Download,
    RefreshCw,
    RotateCcw,
    Send,
    Trash2,
    Wifi,
    WifiOff,
} from "lucide-react";

import type { CanvasProjectSaveStatus } from "@/features/canvas";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import type { CanvasSyncOutboxSnapshot } from "@/shared/runtime-bridge";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasNodeData } from "@/shared/types/canvas";

export type SubmittedReportReceipt = {
    id: string;
    fingerprint: string;
    createdAt: string;
};

function formatOutboxTime(iso?: string): string {
    if (!iso) return "刚刚";
    const parsed = new Date(iso);
    if (Number.isNaN(parsed.getTime())) return iso;
    return parsed.toLocaleTimeString("zh-CN", {
        hour: "2-digit",
        minute: "2-digit",
        second: "2-digit",
    });
}

function saveStatusMeta(
    status: CanvasProjectSaveStatus,
    isDraft: boolean,
): { label: string; color: string } {
    if (isDraft) return { label: "空白草稿（产生编辑后自动保存）", color: "default" };
    if (status === "saved") return { label: "已同步", color: "success" };
    if (status === "saving") return { label: "正在同步", color: "processing" };
    if (status === "pending") return { label: "待同步", color: "warning" };
    if (status === "conflict") return { label: "云端冲突", color: "error" };
    if (status === "error") return { label: "保存失败", color: "error" };
    return { label: "尚未同步", color: "default" };
}

function phaseLabel(phase: CanvasSyncOutboxSnapshot["phase"]): string {
    if (phase === "ready") return "同步会话已连接";
    if (phase === "hydrating") return "正在初始化云端会话";
    if (phase === "failed") return "云端会话连接失败";
    return "本地模式";
}

function uploadNodeDisplayName(node: CanvasNodeData): string {
    return node.metadata?.originalFileName || node.title || node.id;
}

function useOutboxTheme() {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    return {
        colorTheme,
        theme,
        sectionStyle: {
            borderColor: theme.node.stroke,
            background: theme.node.fill,
            color: theme.node.text,
        },
        cardStyle: {
            borderColor: theme.node.stroke,
            background: theme.node.panel,
            color: theme.node.text,
        },
    };
}

/** 1. 同步与网络总览区块。 */
export function SyncOverviewSection({
    online,
    status,
    detail,
    isDraft,
    revision,
    outbox,
    syncingNow,
    retryingLocal,
    onSyncCurrent,
    onRetryLocalPersistence,
}: {
    online: boolean;
    status: CanvasProjectSaveStatus;
    detail?: string;
    isDraft: boolean;
    revision: number;
    outbox: CanvasSyncOutboxSnapshot;
    syncingNow: boolean;
    retryingLocal: boolean;
    onSyncCurrent: () => void;
    onRetryLocalPersistence: () => void;
}) {
    const { theme, sectionStyle } = useOutboxTheme();
    const statusMeta = saveStatusMeta(status, isDraft);
    return (
        <section className="rounded-xl border p-3.5" style={sectionStyle}>
            <div className="flex items-center justify-between gap-2">
                <span className="text-xs font-semibold" style={{ color: theme.node.text }}>
                    同步与网络总览
                </span>
                <Tag
                    color={online ? "success" : "warning"}
                    className="!m-0 inline-flex items-center gap-1"
                >
                    {online ? <Wifi className="size-3" /> : <WifiOff className="size-3" />}
                    {online ? "网络在线" : "离线模式"}
                </Tag>
            </div>

            <div className="mt-3 space-y-2 text-xs">
                <div className="flex items-center justify-between gap-2">
                    <span style={{ color: theme.node.muted }}>当前画布状态</span>
                    <Tag color={statusMeta.color} className="!m-0">
                        {statusMeta.label}
                    </Tag>
                </div>
                <div className="flex items-center justify-between gap-2">
                    <span style={{ color: theme.node.muted }}>云端版本</span>
                    <span className="font-mono" style={{ color: theme.node.text }}>
                        {isDraft
                            ? "未物化草稿"
                            : revision > 0
                              ? `v${revision}`
                              : "尚未发布"}
                    </span>
                </div>
                <div className="flex items-center justify-between gap-2">
                    <span style={{ color: theme.node.muted }}>同步会话</span>
                    <span style={{ color: theme.node.label }}>
                        {phaseLabel(outbox.phase)}
                        {outbox.syncing ? " · 正在同步" : outbox.syncQueued ? " · 已排队" : ""}
                        {outbox.retryAttempt > 0 ? ` · 重试 #${outbox.retryAttempt}` : ""}
                    </span>
                </div>
                {detail ? (
                    <p
                        className="m-0 rounded-lg border px-2.5 py-2 leading-relaxed"
                        style={{
                            background: theme.node.panel,
                            borderColor: theme.node.stroke,
                            color: theme.node.label,
                        }}
                    >
                        {detail}
                    </p>
                ) : null}
            </div>

            <div className="mt-3 flex flex-wrap items-center gap-2">
                <Button
                    size="small"
                    type="primary"
                    icon={<RefreshCw className="size-3.5" />}
                    loading={syncingNow || outbox.syncing}
                    disabled={isDraft || !online || outbox.phase !== "ready"}
                    onClick={onSyncCurrent}
                >
                    立即同步
                </Button>
                {status === "error" ? (
                    <Button
                        size="small"
                        danger
                        icon={<RotateCcw className="size-3.5" />}
                        loading={retryingLocal}
                        onClick={onRetryLocalPersistence}
                    >
                        重试本地保存
                    </Button>
                ) : null}
            </div>
        </section>
    );
}

/** 2. 冲突安全逃生区（仅当 status === "conflict" 时显示）。 */
export function ConflictEscapeSection({
    online,
    outboxReady,
    exportingBackup,
    resolvingConflict,
    onExportBackup,
    onResolveWithRemote,
}: {
    online: boolean;
    outboxReady: boolean;
    exportingBackup: boolean;
    resolvingConflict: boolean;
    onExportBackup: () => void;
    onResolveWithRemote: () => void;
}) {
    const { theme } = useOutboxTheme();
    return (
        <section
            data-conflict-escape-section
            className="rounded-xl border p-3.5"
            style={{
                borderColor: `color-mix(in srgb, var(--destructive) 38%, ${theme.node.stroke})`,
                background: `color-mix(in srgb, var(--destructive) 8%, ${theme.node.panel})`,
                color: theme.node.text,
            }}
        >
            <div className="flex items-start gap-2">
                <AlertTriangle
                    className="mt-0.5 size-4 shrink-0"
                    style={{ color: "var(--destructive)" }}
                />
                <div className="min-w-0 flex-1 space-y-1">
                    <div className="text-xs font-semibold" style={{ color: "var(--destructive)" }}>
                        云端版本冲突 · 安全逃生通道
                    </div>
                    <p className="m-0 text-xs leading-relaxed" style={{ color: theme.node.label }}>
                        本地编辑与云端最新版本无法自动合并，当前本地副本已安全保留。您可以先导出 ZIP 备份，或自动备份到「画布恢复副本」后采用云端最新继续协作。
                    </p>
                </div>
            </div>
            <div className="mt-3 flex flex-wrap gap-2">
                <Button
                    size="small"
                    icon={<Download className="size-3.5" />}
                    loading={exportingBackup}
                    onClick={onExportBackup}
                >
                    导出当前画布备份（ZIP）
                </Button>
                <Button
                    size="small"
                    danger
                    type="primary"
                    loading={resolvingConflict}
                    disabled={!online || !outboxReady}
                    onClick={onResolveWithRemote}
                >
                    备份并采用云端最新
                </Button>
            </div>
        </section>
    );
}

/** 3. 当前画布媒体上传队列区块。 */
export function MediaUploadQueueSection({
    uploadNodes,
    uploadingProgressMap,
}: {
    uploadNodes: CanvasNodeData[];
    uploadingProgressMap: ReadonlyMap<string, number>;
}) {
    const { theme, sectionStyle, cardStyle } = useOutboxTheme();
    return (
        <section className="rounded-xl border p-3.5" style={sectionStyle}>
            <div className="flex items-center justify-between gap-2">
                <span className="inline-flex items-center gap-1.5 text-xs font-semibold" style={{ color: theme.node.text }}>
                    <CloudUpload className="size-3.5" />
                    当前画布媒体上传队列
                </span>
                <Tag className="!m-0">{uploadNodes.length}</Tag>
            </div>

            {uploadNodes.length === 0 ? (
                <p className="m-0 mt-2 text-xs" style={{ color: theme.node.muted }}>
                    当前画布无进行中或失败的媒体上传
                </p>
            ) : (
                <ul className="m-0 mt-2.5 list-none space-y-2 p-0">
                    {uploadNodes.map((node) => {
                        const isError = node.metadata?.fileUpload === "error";
                        const percent = uploadingProgressMap.get(node.id);
                        const progressLabel = isError
                            ? "上传失败"
                            : percent === 100
                              ? "处理中"
                              : percent !== undefined
                                ? `${percent}%`
                                : "准备中";
                        return (
                            <li
                                key={node.id}
                                data-upload-queue-item={node.id}
                                className="rounded-lg border p-2.5"
                                style={cardStyle}
                            >
                                <div className="flex items-center justify-between gap-2 text-xs">
                                    <span className="min-w-0 flex-1 truncate font-medium" style={{ color: theme.node.text }}>
                                        {uploadNodeDisplayName(node)}
                                    </span>
                                    <Tag color={isError ? "error" : "processing"} className="!m-0 shrink-0">
                                        {progressLabel}
                                    </Tag>
                                </div>
                                {isError ? (
                                    <p className="m-0 mt-1.5 text-[11px] leading-relaxed" style={{ color: "var(--destructive)" }}>
                                        {node.metadata?.errorDetails || "上传失败，请在画布中重新选择文件上传"}
                                    </p>
                                ) : (
                                    <Progress
                                        className="mt-1.5"
                                        percent={percent ?? 0}
                                        size="small"
                                        showInfo={false}
                                        status="active"
                                    />
                                )}
                            </li>
                        );
                    })}
                </ul>
            )}
        </section>
    );
}

/** 4. 待同步编辑队列与待确认远端删除队列区块。 */
export function PendingOutboxQueuesSection({
    projectId,
    online,
    outbox,
    syncingNow,
    retryingDeletes,
    onRetryAllSync,
    onRetryPendingDeletes,
}: {
    projectId: string;
    online: boolean;
    outbox: CanvasSyncOutboxSnapshot;
    syncingNow: boolean;
    retryingDeletes: boolean;
    onRetryAllSync: () => void;
    onRetryPendingDeletes: () => void;
}) {
    const { theme, sectionStyle, cardStyle } = useOutboxTheme();
    return (
        <section className="rounded-xl border p-3.5" style={sectionStyle}>
            <div className="flex items-center justify-between gap-2">
                <span className="text-xs font-semibold" style={{ color: theme.node.text }}>
                    待同步编辑队列（{outbox.pendingMutations.length}）
                </span>
                {outbox.pendingMutations.length > 0 ? (
                    <Button
                        size="small"
                        type="link"
                        className="!h-auto !p-0 text-xs"
                        disabled={!online || syncingNow || outbox.syncing || outbox.phase !== "ready"}
                        onClick={onRetryAllSync}
                    >
                        重试同步
                    </Button>
                ) : null}
            </div>

            {outbox.pendingMutations.length === 0 ? (
                <p className="m-0 mt-2 text-xs" style={{ color: theme.node.muted }}>
                    所有画布编辑均已同步到云端
                </p>
            ) : (
                <ul className="m-0 mt-2.5 list-none space-y-2 p-0">
                    {outbox.pendingMutations.map((item) => {
                        const isCurrent = item.projectId === projectId;
                        return (
                            <li
                                key={item.projectId}
                                data-outbox-mutation-item={item.projectId}
                                className="rounded-lg border p-2.5 text-xs"
                                style={cardStyle}
                            >
                                <div className="flex items-center justify-between gap-2">
                                    <span className="min-w-0 flex-1 truncate font-medium" style={{ color: theme.node.text }}>
                                        {item.projectTitle}
                                    </span>
                                    {isCurrent ? (
                                        <Tag color="blue" className="!m-0 shrink-0">
                                            当前画布
                                        </Tag>
                                    ) : null}
                                </div>
                                <div className="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px]" style={{ color: theme.node.muted }}>
                                    <span>{item.operationCount} 条操作</span>
                                    <span>·</span>
                                    <span className="font-mono">
                                        {item.baseRevision !== undefined ? `基线 v${item.baseRevision}` : "新建发布"}
                                    </span>
                                    <span>·</span>
                                    <span>{formatOutboxTime(item.updatedAt)}</span>
                                </div>
                                {item.reconcileCount > 0 || item.repairCount > 0 ? (
                                    <div className="mt-1.5 flex flex-wrap gap-1.5">
                                        {item.reconcileCount > 0 ? (
                                            <Tag color="warning" className="!m-0 text-[11px]">
                                                合并重试 {item.reconcileCount} 次
                                            </Tag>
                                        ) : null}
                                        {item.repairCount > 0 ? (
                                            <Tag color="orange" className="!m-0 text-[11px]">
                                                媒体修复 {item.repairCount} 次
                                            </Tag>
                                        ) : null}
                                    </div>
                                ) : null}
                            </li>
                        );
                    })}
                </ul>
            )}

            <div className="mt-3 border-t pt-3" style={{ borderColor: theme.node.stroke }}>
                <div className="flex items-center justify-between gap-2">
                    <span className="inline-flex items-center gap-1.5 text-xs font-semibold" style={{ color: theme.node.text }}>
                        <Trash2 className="size-3.5" />
                        待确认远端删除（{outbox.pendingDeletes.length}）
                    </span>
                    {outbox.pendingDeletes.length > 0 ? (
                        <Button
                            size="small"
                            type="link"
                            className="!h-auto !p-0 text-xs"
                            loading={retryingDeletes}
                            disabled={!online}
                            onClick={onRetryPendingDeletes}
                        >
                            重试删除
                        </Button>
                    ) : null}
                </div>

                {outbox.pendingDeletes.length === 0 ? (
                    <p className="m-0 mt-1.5 text-xs" style={{ color: theme.node.muted }}>
                        无待确认的远端删除任务
                    </p>
                ) : (
                    <ul className="m-0 mt-2 list-none space-y-2 p-0">
                        {outbox.pendingDeletes.map((item) => (
                            <li
                                key={item.projectId}
                                data-outbox-delete-item={item.projectId}
                                className="rounded-lg border p-2.5 text-xs"
                                style={cardStyle}
                            >
                                <div className="flex items-center justify-between gap-2">
                                    <span className="min-w-0 flex-1 truncate font-medium" style={{ color: theme.node.text }}>
                                        {item.title || item.projectId}
                                    </span>
                                    <span className="shrink-0 text-[11px]" style={{ color: theme.node.muted }}>
                                        {formatOutboxTime(item.requestedAt)}
                                    </span>
                                </div>
                                {item.error ? (
                                    <p className="m-0 mt-1 text-[11px]" style={{ color: "var(--destructive)" }}>
                                        {item.error}
                                    </p>
                                ) : null}
                            </li>
                        ))}
                    </ul>
                )}
            </div>
        </section>
    );
}

/** 5. 底部全栈排障诊断栏。 */
export function DiagnosticsFooterSection({
    online,
    eventCount,
    errorCount,
    submittingReport,
    reportReceipt,
    onSubmitDiagnostics,
    onDownloadDiagnostics,
    onCopyText,
}: {
    online: boolean;
    eventCount: number;
    errorCount: number;
    submittingReport: boolean;
    reportReceipt: SubmittedReportReceipt | null;
    onSubmitDiagnostics: () => void;
    onDownloadDiagnostics: () => void;
    onCopyText: (label: string, value: string) => void;
}) {
    const { colorTheme, theme, sectionStyle } = useOutboxTheme();
    const copyButtonStyle = {
        color: theme.toolbar.item,
        "--canvas-tool-hover": theme.toolbar.itemHover,
    } as CSSProperties;
    const receiptAccent = colorTheme === "dark" ? "#34d399" : "#047857";
    return (
        <section className="mt-auto rounded-xl border p-3.5" style={sectionStyle}>
            <div className="flex items-center justify-between gap-2">
                <span className="inline-flex items-center gap-1.5 text-xs font-semibold" style={{ color: theme.node.text }}>
                    <Bug className="size-3.5" />
                    全栈排障诊断
                </span>
                <div className="flex items-center gap-1.5">
                    <Tag className="!m-0">事件 {eventCount}</Tag>
                    <Tag color={errorCount > 0 ? "error" : "default"} className="!m-0">
                        错误 {errorCount}
                    </Tag>
                </div>
            </div>

            <p className="m-0 mt-2 text-[11px] leading-relaxed" style={{ color: theme.node.muted }}>
                诊断信息已自动脱敏，仅包含请求耗时、同步状态与异常摘要，不包含您的创作提示词与敏感凭据。
            </p>

            <div className="mt-3 flex flex-wrap gap-2">
                <Button
                    size="small"
                    type="primary"
                    ghost
                    icon={<Send className="size-3.5" />}
                    loading={submittingReport}
                    disabled={!online}
                    onClick={onSubmitDiagnostics}
                >
                    一键上报后台
                </Button>
                <Button
                    size="small"
                    icon={<Download className="size-3.5" />}
                    onClick={onDownloadDiagnostics}
                >
                    下载诊断 JSON
                </Button>
            </div>

            {reportReceipt ? (
                <div
                    data-diagnostic-receipt
                    className="mt-3 rounded-lg border p-2.5 text-xs"
                    style={{
                        borderColor: `color-mix(in srgb, ${receiptAccent} 32%, ${theme.node.stroke})`,
                        background: `color-mix(in srgb, ${receiptAccent} 10%, ${theme.node.panel})`,
                        color: theme.node.text,
                    }}
                >
                    <div className="flex items-center gap-1.5 font-medium" style={{ color: receiptAccent }}>
                        <CheckCircle2 className="size-3.5 shrink-0" />
                        <span>已上报后台，可将以下编号发给管理员排查</span>
                    </div>
                    <div className="mt-2 space-y-1.5 text-[11px]">
                        <div className="flex items-center justify-between gap-2">
                            <span style={{ color: theme.node.muted }}>报告编号</span>
                            <span className="inline-flex min-w-0 items-center gap-1">
                                <Typography.Text className="!text-[11px] font-mono">
                                    {reportReceipt.id}
                                </Typography.Text>
                                <button
                                    type="button"
                                    aria-label="复制报告编号"
                                    className="inline-flex size-5 items-center justify-center rounded transition-colors hover:bg-(--canvas-tool-hover)"
                                    style={copyButtonStyle}
                                    onClick={() => onCopyText("报告编号", reportReceipt.id)}
                                >
                                    <Copy className="size-3" />
                                </button>
                            </span>
                        </div>
                        <div className="flex items-center justify-between gap-2">
                            <span style={{ color: theme.node.muted }}>故障指纹</span>
                            <span className="inline-flex min-w-0 items-center gap-1">
                                <Typography.Text className="!text-[11px] font-mono">
                                    {reportReceipt.fingerprint}
                                </Typography.Text>
                                <button
                                    type="button"
                                    aria-label="复制故障指纹"
                                    className="inline-flex size-5 items-center justify-center rounded transition-colors hover:bg-(--canvas-tool-hover)"
                                    style={copyButtonStyle}
                                    onClick={() => onCopyText("故障指纹", reportReceipt.fingerprint)}
                                >
                                    <Copy className="size-3" />
                                </button>
                            </span>
                        </div>
                    </div>
                </div>
            ) : null}
        </section>
    );
}
