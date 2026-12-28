import { useCallback, useEffect, useMemo, useState, useSyncExternalStore } from "react";
import { App, Drawer } from "antd";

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
import {
    downloadClientDiagnosticsReport,
    listClientDiagnostics,
    submitClientDiagnosticsReport,
    subscribeClientDiagnostics,
} from "@/shared/lib/client-diagnostics";
import {
    getCanvasSyncOutboxSnapshot,
    resolveCanvasConflictWithRemote,
    retryPendingCanvasDeletes,
    saveRemoteUserDataNow,
    subscribeCanvasSyncOutbox,
} from "@/shared/runtime-bridge";
import {
    ConflictEscapeSection,
    DiagnosticsFooterSection,
    MediaUploadQueueSection,
    PendingOutboxQueuesSection,
    SyncOverviewSection,
    type SubmittedReportReceipt,
} from "./canvas-sync-outbox-sections";

type CanvasSyncOutboxDrawerProps = {
    projectId: string;
    open: boolean;
    onClose: () => void;
};

function readNavigatorOnline(): boolean {
    if (typeof navigator === "undefined" || typeof navigator.onLine !== "boolean") return true;
    return navigator.onLine;
}

function useOnlineStatus(): boolean {
    const [online, setOnline] = useState<boolean>(readNavigatorOnline);

    useEffect(() => {
        if (typeof window === "undefined") return;
        const handleOnline = () => setOnline(true);
        const handleOffline = () => setOnline(false);
        setOnline(readNavigatorOnline());
        window.addEventListener("online", handleOnline);
        window.addEventListener("offline", handleOffline);
        return () => {
            window.removeEventListener("online", handleOnline);
            window.removeEventListener("offline", handleOffline);
        };
    }, []);

    return online;
}

/**
 * 抽屉主体：仅在 open === true 时挂载，确保关闭状态下对 Outbox / 瞬态上传进度 /
 * 客户端诊断环缓 / window.online|offline 保持严格 0 订阅开销。
 */
function CanvasSyncOutboxDrawerBody({
    projectId,
    onClose,
}: {
    projectId: string;
    onClose: () => void;
}) {
    const { message, modal } = App.useApp();
    const online = useOnlineStatus();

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

    const diagnostics = useSyncExternalStore(
        subscribeClientDiagnostics,
        listClientDiagnostics,
        listClientDiagnostics,
    );

    const [syncingNow, setSyncingNow] = useState(false);
    const [retryingLocal, setRetryingLocal] = useState(false);
    const [retryingDeletes, setRetryingDeletes] = useState(false);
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

    const diagnosticErrorCount = useMemo(
        () => diagnostics.filter((event) => event.level === "error").length,
        [diagnostics],
    );

    const buildDiagnosticExtra = useCallback(() => {
        const route = typeof window !== "undefined" ? window.location.pathname : undefined;
        const summary =
            status === "conflict"
                ? detail || "画布同步冲突诊断上报"
                : status === "error"
                  ? detail || "画布保存异常诊断上报"
                  : !online
                    ? "画布离线状态诊断上报"
                    : "画布同步队列诊断上报";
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
        isDraft,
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

    const handleSyncNow = async (targetProjectId?: string) => {
        if (syncingNow) return;
        setSyncingNow(true);
        try {
            await saveRemoteUserDataNow(targetProjectId);
            message.success("同步已完成");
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
        } catch (error) {
            message.error(error instanceof Error ? `本地保存失败：${error.message}` : "本地保存失败");
        } finally {
            setRetryingLocal(false);
        }
    };

    const handleRetryPendingDeletes = async () => {
        if (retryingDeletes) return;
        setRetryingDeletes(true);
        try {
            await retryPendingCanvasDeletes();
            message.success("已重试待确认远端删除");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "重试删除失败");
        } finally {
            setRetryingDeletes(false);
        }
    };

    const handleExportCurrentBackup = async () => {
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
                "系统会先将当前本地冲突修改自动保存到「画布恢复副本」中，确认备份落盘后再清除阻塞的同步队列并拉取云端最新版本。此操作不会丢失您当前的本地内容。",
            okText: "确认备份并采用云端最新",
            cancelText: "取消",
            onOk: async () => {
                setResolvingConflict(true);
                try {
                    await resolveCanvasConflictWithRemote(projectId);
                    message.success("原本地副本已保存在「画布恢复副本」中，并已同步云端最新");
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
            setReportReceipt(receipt);
            message.success(`诊断报告已上报（编号：${receipt.id}）`);
        } catch (error) {
            message.error(error instanceof Error ? `上报失败：${error.message}` : "上报诊断报告失败");
        } finally {
            setSubmittingReport(false);
        }
    };

    const handleDownloadDiagnostics = () => {
        try {
            downloadClientDiagnosticsReport(buildDiagnosticExtra());
            message.success("已开始下载诊断 JSON 文件");
        } catch (error) {
            message.error(error instanceof Error ? `导出诊断失败：${error.message}` : "导出诊断失败");
        }
    };

    const handleCopyText = async (label: string, value: string) => {
        try {
            await navigator.clipboard.writeText(value);
            message.success(`已复制${label}`);
        } catch {
            message.warning("复制失败，请手动选中复制");
        }
    };

    return (
        <div
            data-canvas-no-zoom
            onWheelCapture={(event) => event.stopPropagation()}
            className="flex min-h-full flex-col gap-4"
        >
            <SyncOverviewSection
                online={online}
                status={status}
                detail={detail}
                isDraft={isDraft}
                revision={project?.revision ?? 0}
                outbox={outbox}
                syncingNow={syncingNow}
                retryingLocal={retryingLocal}
                onSyncCurrent={() => void handleSyncNow(projectId)}
                onRetryLocalPersistence={() => void handleRetryLocalPersistence()}
            />

            {status === "conflict" ? (
                <ConflictEscapeSection
                    online={online}
                    outboxReady={outbox.phase === "ready"}
                    exportingBackup={exportingBackup}
                    resolvingConflict={resolvingConflict}
                    onExportBackup={() => void handleExportCurrentBackup()}
                    onResolveWithRemote={handleResolveConflictWithRemote}
                />
            ) : null}

            <MediaUploadQueueSection
                uploadNodes={uploadNodes}
                uploadingProgressMap={uploadingProgressMap}
            />

            <PendingOutboxQueuesSection
                projectId={projectId}
                online={online}
                outbox={outbox}
                syncingNow={syncingNow}
                retryingDeletes={retryingDeletes}
                onRetryAllSync={() => void handleSyncNow()}
                onRetryPendingDeletes={() => void handleRetryPendingDeletes()}
            />

            <DiagnosticsFooterSection
                online={online}
                eventCount={diagnostics.length}
                errorCount={diagnosticErrorCount}
                submittingReport={submittingReport}
                reportReceipt={reportReceipt}
                onSubmitDiagnostics={() => void handleSubmitDiagnostics()}
                onDownloadDiagnostics={handleDownloadDiagnostics}
                onCopyText={(label, value) => void handleCopyText(label, value)}
            />
        </div>
    );
}

/**
 * 离线/弱网 Outbox 同步队列可视化抽屉：
 * 整合同步网络总览、冲突安全逃生通道、纯内存媒体上传队列、待同步/待删除队列与全栈诊断上报/导出。
 */
export function CanvasSyncOutboxDrawer({ projectId, open, onClose }: CanvasSyncOutboxDrawerProps) {
    return (
        <Drawer
            title="同步状态与离线队列"
            open={open}
            onClose={onClose}
            size="default"
            styles={{ wrapper: { width: 400 } }}
            destroyOnHidden
            drawerRender={(node) => (
                <div data-canvas-no-zoom className="h-full">
                    {node}
                </div>
            )}
        >
            {open ? <CanvasSyncOutboxDrawerBody projectId={projectId} onClose={onClose} /> : null}
        </Drawer>
    );
}
