import { useCallback, useMemo, useState, useSyncExternalStore } from "react";
import { App, Button, Progress } from "antd";
import { AlertTriangle, CloudOff, Copy, Download, RefreshCw, RotateCcw, Send } from "lucide-react";

import {
    isCanvasDraftProject,
    retryCanvasStorePersistence,
    selectCanvasProject,
    useCanvasStore,
} from "@/features/canvas";
import {
    getProjectUploadingProgressSnapshot,
    subscribeCanvasTransientProgress,
} from "@/features/canvas/workspace/[id]/hooks/use-canvas-generation-store";
import { exportCanvasProjects } from "@/features/canvas/workspace/utils/canvas-export";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import {
    downloadClientDiagnosticsReport,
    submitClientDiagnosticsReport,
} from "@/shared/lib/client-diagnostics";
import {
    getCanvasSyncOutboxSnapshot,
    resolveCanvasConflictWithRemote,
    retryPendingCanvasDeletes,
    saveRemoteUserDataNow,
    subscribeCanvasSyncOutbox,
} from "@/shared/runtime-bridge";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasNodeData } from "@/shared/types/canvas";

type SubmittedReportReceipt = {
    id: string;
    fingerprint: string;
};

type CanvasSyncIssuePopoverProps = {
    projectId: string;
    online: boolean;
    onClose: () => void;
};

function uploadNodeLabel(node: CanvasNodeData): string {
    return node.metadata?.originalFileName || node.title || node.id;
}

/**
 * 画布同步异常/离线态按需浮层内容：
 * 仅在离线、保存失败、媒体上传失败或云端冲突且用户点击状态图标时才挂载，
 * 保证正常创作状态下对 Outbox、瞬态上传进度与诊断模块保持严格 0 订阅开销。
 */
export function CanvasSyncIssuePopoverContent({
    projectId,
    online,
    onClose,
}: CanvasSyncIssuePopoverProps) {
    const { message, modal } = App.useApp();
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];

    const status = useCanvasStore((state) => state.saveStatusById[projectId] || "idle");
    const detail = useCanvasStore((state) => state.saveDetailById[projectId]);
    const isDraft = useCanvasStore((state) => isCanvasDraftProject(state, projectId));
    const project = useCanvasStore((state) => selectCanvasProject(state, projectId));

    const outbox = useSyncExternalStore(
        subscribeCanvasSyncOutbox,
        getCanvasSyncOutboxSnapshot,
        getCanvasSyncOutboxSnapshot,
    );

    const getUploadSnapshot = useCallback(
        () => getProjectUploadingProgressSnapshot(projectId),
        [projectId],
    );
    const uploadingProgressMap = useSyncExternalStore(
        subscribeCanvasTransientProgress,
        getUploadSnapshot,
        getUploadSnapshot,
    );

    const [syncingNow, setSyncingNow] = useState(false);
    const [retryingLocal, setRetryingLocal] = useState(false);
    const [exportingBackup, setExportingBackup] = useState(false);
    const [resolvingConflict, setResolvingConflict] = useState(false);
    const [submittingReport, setSubmittingReport] = useState(false);
    const [reportReceipt, setReportReceipt] = useState<SubmittedReportReceipt | null>(null);

    const uploadNodes = useMemo(() => {
        const nodes = project?.nodes ?? [];
        return nodes.filter(
            (node) => node.metadata?.fileUpload === "uploading" || node.metadata?.fileUpload === "error",
        );
    }, [project?.nodes]);

    const failedUploadNodes = useMemo(
        () => uploadNodes.filter((node) => node.metadata?.fileUpload === "error"),
        [uploadNodes],
    );

    const isConflict = status === "conflict";
    const isSaveError = status === "error";
    const hasUploadError = failedUploadNodes.length > 0;
    const isOfflineOnly = !online && !isConflict && !isSaveError && !hasUploadError;

    const buildDiagnosticExtra = useCallback(() => {
        const route = typeof window !== "undefined" ? window.location.pathname : undefined;
        const summary = isConflict
            ? detail || "画布同步冲突诊断上报"
            : isSaveError
              ? detail || "画布保存异常诊断上报"
              : hasUploadError
                ? "画布媒体上传失败诊断上报"
                : "画布离线同步状态诊断上报";
        return {
            projectId,
            route,
            summary,
            context: {
                online,
                isDraft,
                saveStatus: status,
                ...(detail ? { saveDetail: detail } : {}),
                revision: project?.revision ?? 0,
                outboxPhase: outbox.phase,
                outboxSyncing: outbox.syncing,
                outboxSyncQueued: outbox.syncQueued,
                outboxRetryAttempt: outbox.retryAttempt,
                pendingMutationCount: outbox.pendingMutations.length,
                pendingDeleteCount: outbox.pendingDeletes.length,
                uploadingNodeCount: uploadNodes.length,
            },
        };
    }, [
        detail,
        hasUploadError,
        isConflict,
        isDraft,
        isSaveError,
        online,
        outbox.pendingDeletes.length,
        outbox.pendingMutations.length,
        outbox.phase,
        outbox.retryAttempt,
        outbox.syncQueued,
        outbox.syncing,
        project?.revision,
        projectId,
        status,
        uploadNodes.length,
    ]);

    const handleRetrySync = async () => {
        if (syncingNow) return;
        setSyncingNow(true);
        try {
            await saveRemoteUserDataNow(projectId);
            if (outbox.pendingDeletes.length > 0) {
                await retryPendingCanvasDeletes();
            }
            message.success("同步已完成");
            onClose();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "同步失败，请稍后重试");
        } finally {
            setSyncingNow(false);
        }
    };

    const handleRetryLocalPersistence = async () => {
        if (retryingLocal) return;
        setRetryingLocal(true);
        try {
            await retryCanvasStorePersistence();
            message.success("本地保存已重试完成");
            onClose();
        } catch (error) {
            message.error(error instanceof Error ? `本地保存失败：${error.message}` : "本地保存失败");
        } finally {
            setRetryingLocal(false);
        }
    };

    const handleExportBackup = async () => {
        const current = selectCanvasProject(useCanvasStore.getState(), projectId);
        if (!current) {
            message.warning("当前画布不可导出");
            return;
        }
        setExportingBackup(true);
        try {
            await exportCanvasProjects([current], `${current.title || "画布"}-冲突备份`);
            message.success("已导出当前画布本地备份（ZIP）");
        } catch (error) {
            message.error(error instanceof Error ? `导出备份失败：${error.message}` : "导出备份失败");
        } finally {
            setExportingBackup(false);
        }
    };

    const handleResolveConflictWithRemote = () => {
        if (resolvingConflict) return;
        modal.confirm({
            title: "备份本地副本并采用云端最新？",
            content:
                "系统会先将当前本地修改保存到「画布恢复副本」中，确认安全落盘后再拉取云端最新版本继续协作，不会丢失您当前的本地内容。",
            okText: "确认备份并采用云端最新",
            cancelText: "取消",
            onOk: async () => {
                setResolvingConflict(true);
                try {
                    await resolveCanvasConflictWithRemote(projectId);
                    message.success("本地副本已保留在「画布恢复副本」中，并已同步云端最新");
                    onClose();
                } catch (error) {
                    message.error(error instanceof Error ? `冲突恢复失败：${error.message}` : "冲突恢复失败");
                    throw error;
                } finally {
                    setResolvingConflict(false);
                }
            },
        });
    };

    const handleSubmitDiagnostics = async () => {
        if (submittingReport) return;
        setSubmittingReport(true);
        try {
            const receipt = await submitClientDiagnosticsReport(buildDiagnosticExtra());
            setReportReceipt({ id: receipt.id, fingerprint: receipt.fingerprint });
            message.success(`诊断信息已上报（编号：${receipt.id}）`);
        } catch (error) {
            message.error(error instanceof Error ? `上报失败：${error.message}` : "上报诊断信息失败");
        } finally {
            setSubmittingReport(false);
        }
    };

    const handleDownloadDiagnostics = () => {
        try {
            downloadClientDiagnosticsReport(buildDiagnosticExtra());
            message.success("已开始下载诊断日志");
        } catch (error) {
            message.error(error instanceof Error ? `导出诊断失败：${error.message}` : "导出诊断失败");
        }
    };

    const handleCopyReceiptId = async (id: string) => {
        try {
            await navigator.clipboard.writeText(id);
            message.success("已复制诊断编号");
        } catch {
            message.warning("复制失败，请手动复制");
        }
    };

    const heading = isConflict
        ? "画布版本冲突"
        : isSaveError
          ? "画布保存失败"
          : hasUploadError
            ? `有 ${failedUploadNodes.length} 个媒体上传失败`
            : "当前处于离线状态";

    const description = isConflict
        ? "本地修改与云端最新版本无法自动合并，您的本地内容已安全保留。可先导出备份，或自动保留副本并采用云端最新。"
        : isSaveError
          ? detail || "本地或云端保存遇到异常，请尝试重新保存。"
          : hasUploadError
            ? "部分图片、视频或音频未能完成上传，可重试同步或在对应节点重新上传。"
            : "您的编辑已自动保存在本地浏览器，恢复网络连接后将自动同步到云端。";

    return (
        <div
            data-canvas-no-zoom
            onWheelCapture={(event) => event.stopPropagation()}
            className="w-[292px] space-y-3 text-xs"
            style={{ color: theme.node.text }}
        >
            <div className="flex items-start gap-2">
                {isOfflineOnly ? (
                    <CloudOff className="mt-0.5 size-4 shrink-0 text-amber-500" />
                ) : (
                    <AlertTriangle
                        className="mt-0.5 size-4 shrink-0"
                        style={{ color: "var(--destructive)" }}
                    />
                )}
                <div className="min-w-0 flex-1 space-y-1">
                    <div className="font-semibold" style={{ color: theme.node.text }}>
                        {heading}
                    </div>
                    <p className="m-0 leading-relaxed" style={{ color: theme.node.label }}>
                        {description}
                    </p>
                </div>
            </div>

            {isOfflineOnly && outbox.pendingMutations.length > 0 ? (
                <div
                    className="rounded-lg border px-2.5 py-1.5 text-[11px]"
                    style={{
                        borderColor: theme.node.stroke,
                        background: theme.node.panel,
                        color: theme.node.muted,
                    }}
                >
                    当前有 {outbox.pendingMutations.length} 个画布等待联网后同步
                </div>
            ) : null}

            {uploadNodes.length > 0 ? (
                <div className="max-h-36 space-y-1.5 overflow-y-auto pr-0.5">
                    {uploadNodes.map((node) => {
                        const isFailed = node.metadata?.fileUpload === "error";
                        const percent = uploadingProgressMap.get(node.id);
                        return (
                            <div
                                key={node.id}
                                className="rounded-lg border px-2.5 py-1.5"
                                style={{
                                    borderColor: theme.node.stroke,
                                    background: theme.node.panel,
                                }}
                            >
                                <div className="flex items-center justify-between gap-2">
                                    <span className="truncate font-medium" style={{ color: theme.node.text }}>
                                        {uploadNodeLabel(node)}
                                    </span>
                                    <span
                                        className="shrink-0 text-[11px]"
                                        style={{ color: isFailed ? "var(--destructive)" : theme.node.muted }}
                                    >
                                        {isFailed ? "上传失败" : typeof percent === "number" ? `${Math.round(percent)}%` : "上传中"}
                                    </span>
                                </div>
                                {!isFailed && typeof percent === "number" ? (
                                    <Progress percent={Math.round(percent)} size="small" showInfo={false} className="!mb-0 !mt-1" />
                                ) : null}
                            </div>
                        );
                    })}
                </div>
            ) : null}

            <div className="flex flex-wrap items-center gap-2">
                {isConflict ? (
                    <>
                        <Button
                            size="small"
                            type="primary"
                            danger
                            loading={resolvingConflict}
                            disabled={!online || outbox.phase !== "ready"}
                            onClick={handleResolveConflictWithRemote}
                        >
                            备份并采用云端最新
                        </Button>
                        <Button
                            size="small"
                            icon={<Download className="size-3.5" />}
                            loading={exportingBackup}
                            onClick={() => void handleExportBackup()}
                        >
                            导出本地备份
                        </Button>
                    </>
                ) : null}

                {isSaveError ? (
                    <>
                        <Button
                            size="small"
                            type="primary"
                            icon={<RotateCcw className="size-3.5" />}
                            loading={retryingLocal}
                            onClick={() => void handleRetryLocalPersistence()}
                        >
                            重试本地保存
                        </Button>
                        {online && outbox.phase === "ready" && !isDraft ? (
                            <Button
                                size="small"
                                icon={<RefreshCw className="size-3.5" />}
                                loading={syncingNow || outbox.syncing}
                                onClick={() => void handleRetrySync()}
                            >
                                重试云端同步
                            </Button>
                        ) : null}
                    </>
                ) : null}

                {!isConflict && !isSaveError ? (
                    <Button
                        size="small"
                        type="primary"
                        icon={<RefreshCw className="size-3.5" />}
                        loading={syncingNow || outbox.syncing}
                        disabled={isDraft || !online || outbox.phase !== "ready"}
                        onClick={() => void handleRetrySync()}
                    >
                        {isOfflineOnly ? "重新连接同步" : "重试同步"}
                    </Button>
                ) : null}
            </div>

            {!isOfflineOnly ? (
                <div
                    className="border-t pt-2.5"
                    style={{ borderColor: theme.node.stroke }}
                >
                    {reportReceipt ? (
                        <div className="flex items-center justify-between gap-2 text-[11px]" style={{ color: theme.node.muted }}>
                            <span className="truncate font-mono">已上报：{reportReceipt.id}</span>
                            <button
                                type="button"
                                className="inline-flex shrink-0 cursor-pointer items-center gap-1 hover:underline"
                                style={{ color: theme.node.text }}
                                onClick={() => void handleCopyReceiptId(reportReceipt.id)}
                            >
                                <Copy className="size-3" />
                                复制编号
                            </button>
                        </div>
                    ) : (
                        <div className="flex items-center justify-between gap-2 text-[11px]" style={{ color: theme.node.muted }}>
                            <span>持续异常？</span>
                            <div className="flex items-center gap-2.5">
                                <button
                                    type="button"
                                    disabled={!online || submittingReport}
                                    className="inline-flex cursor-pointer items-center gap-1 hover:underline disabled:cursor-not-allowed disabled:opacity-45"
                                    style={{ color: theme.node.text }}
                                    onClick={() => void handleSubmitDiagnostics()}
                                >
                                    <Send className="size-3" />
                                    {submittingReport ? "上报中..." : "上报诊断"}
                                </button>
                                <button
                                    type="button"
                                    className="inline-flex cursor-pointer items-center gap-1 hover:underline"
                                    style={{ color: theme.node.text }}
                                    onClick={handleDownloadDiagnostics}
                                >
                                    <Download className="size-3" />
                                    导出日志
                                </button>
                            </div>
                        </div>
                    )}
                </div>
            ) : null}
        </div>
    );
}
