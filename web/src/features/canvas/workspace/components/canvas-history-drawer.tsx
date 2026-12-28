import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Drawer, Empty, Popconfirm, Spin, Tag } from "antd";
import { Clock, History, RotateCcw } from "lucide-react";

import {
    formatCanvasHistoryError,
    listCanvasHistory,
    resolveCanvasHistoryConflict,
    restoreCanvasHistory,
    type CanvasRestoreHistoryResult,
    type CanvasSnapshotSummary,
} from "@/shared/api/canvas-history";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";

type CanvasHistoryDrawerProps = {
    canvasId: string;
    open: boolean;
    isDraft?: boolean;
    currentRevision: number;
    onClose: () => void;
    onRestored?: (result: CanvasRestoreHistoryResult) => void | Promise<void>;
};

const SNAPSHOT_REASON_META: Record<string, { label: string; color: string }> = {
    auto: { label: "自动快照", color: "default" },
    before_restore: { label: "回滚前备份", color: "blue" },
    before_resource_repair: { label: "修复前备份", color: "orange" },
};

function resolveReasonMeta(reason: string): { label: string; color: string } {
    return SNAPSHOT_REASON_META[reason] ?? { label: reason || "历史快照", color: "default" };
}

function formatSnapshotTime(iso: string): string {
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) return iso;
    return date.toLocaleString("zh-CN", {
        year: "numeric",
        month: "2-digit",
        day: "2-digit",
        hour: "2-digit",
        minute: "2-digit",
        second: "2-digit",
    });
}

/** 画布服务端历史版本抽屉：按时间线展示整画布快照并支持带乐观锁校验的时空回滚。 */
export function CanvasHistoryDrawer({ canvasId, open, isDraft = false, currentRevision, onClose, onRestored }: CanvasHistoryDrawerProps) {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const [restoringId, setRestoringId] = useState<string | null>(null);

    const historyQuery = useQuery({
        queryKey: ["canvas-history", canvasId],
        queryFn: ({ signal }) => listCanvasHistory(canvasId, signal),
        enabled: open && Boolean(canvasId) && !isDraft,
        staleTime: 10_000,
    });

    const snapshots = historyQuery.data?.snapshots ?? [];
    const effectiveRevision = currentRevision > 0 ? currentRevision : (historyQuery.data?.currentRevision ?? currentRevision);

    const handleRestore = async (snapshot: CanvasSnapshotSummary) => {
        if (!canvasId || restoringId) return;
        setRestoringId(snapshot.id);
        try {
            const result = await restoreCanvasHistory(canvasId, snapshot.id, effectiveRevision);
            message.success(`已回滚至版本 v${snapshot.revision}`);
            void queryClient.invalidateQueries({ queryKey: ["canvas-history", canvasId] });
            await onRestored?.(result);
            onClose();
        } catch (error) {
            const conflict = resolveCanvasHistoryConflict(error);
            if (conflict.isConflict) {
                void queryClient.invalidateQueries({ queryKey: ["canvas-history", canvasId] });
                if (conflict.isLeaseConflict) {
                    message.warning(conflict.message || "画布仍有节点正在编辑，请稍后再回滚");
                } else {
                    message.warning("画布版本已变更，请先刷新画布后再重试回滚");
                }
                return;
            }
            const errMsg = formatCanvasHistoryError(error, "回滚历史版本失败，请稍后重试");
            if (errMsg) message.error(errMsg);
        } finally {
            setRestoringId(null);
        }
    };

    return (
        <Drawer
            size={420}
            open={open}
            onClose={onClose}
            drawerRender={(node) => (
                <div
                    data-canvas-no-zoom
                    className="h-full"
                    onWheelCapture={(event) => event.stopPropagation()}
                >
                    {node}
                </div>
            )}
            title={
                <span className="inline-flex items-center gap-2 text-sm font-semibold" style={{ color: theme.node.text }}>
                    <History className="size-4" />
                    历史版本
                    {effectiveRevision > 0 ? (
                        <span className="text-xs font-normal" style={{ color: theme.node.muted }}>
                            当前 v{effectiveRevision}
                        </span>
                    ) : null}
                </span>
            }
        >
            <div data-canvas-no-zoom>
                {isDraft ? (
                    <div className="flex min-h-48 items-center justify-center">
                        <Empty description="空白草稿尚未保存，添加内容后将自动留存服务端历史快照" />
                    </div>
                ) : historyQuery.isLoading ? (
                    <div className="flex min-h-48 items-center justify-center">
                        <Spin />
                    </div>
                ) : historyQuery.isError ? (
                    <div className="flex min-h-48 flex-col items-center justify-center gap-3 text-center text-sm" style={{ color: theme.node.muted }}>
                        <span>{formatCanvasHistoryError(historyQuery.error, "加载历史版本失败")}</span>
                        <Button size="small" onClick={() => void historyQuery.refetch()}>
                            重试
                        </Button>
                    </div>
                ) : snapshots.length === 0 ? (
                    <div className="flex min-h-48 items-center justify-center">
                        <Empty description="暂无服务端历史快照" />
                    </div>
                ) : (
                    <ol className="relative space-y-3 border-l pl-4" style={{ borderColor: theme.node.stroke }}>
                        {snapshots.map((snapshot) => {
                            const reasonMeta = resolveReasonMeta(snapshot.reason);
                            const isRestoring = restoringId === snapshot.id;
                            return (
                                <li
                                    key={snapshot.id}
                                    className="relative rounded-lg border p-3 transition-colors"
                                    style={{
                                        borderColor: theme.node.stroke,
                                        background: theme.node.fill,
                                        color: theme.node.text,
                                    }}
                                >
                                    <span
                                        aria-hidden="true"
                                        className="absolute -left-[21px] top-4 size-2.5 rounded-full border-2"
                                        style={{
                                            borderColor: theme.node.panel,
                                            background: theme.node.muted,
                                        }}
                                    />
                                    <div className="flex items-start justify-between gap-2">
                                        <div className="min-w-0 space-y-1">
                                            <div className="flex flex-wrap items-center gap-1.5">
                                                <span className="font-mono text-xs font-semibold" style={{ color: theme.node.text }}>
                                                    v{snapshot.revision}
                                                </span>
                                                <Tag color={reasonMeta.color} className="!m-0">
                                                    {reasonMeta.label}
                                                </Tag>
                                                <span className="text-xs" style={{ color: theme.node.muted }}>
                                                    {snapshot.nodeCount} 个节点
                                                </span>
                                            </div>
                                            {snapshot.title ? (
                                                <p className="truncate text-xs" style={{ color: theme.node.label }}>
                                                    {snapshot.title}
                                                </p>
                                            ) : null}
                                            <p className="flex items-center gap-1 text-[11px]" style={{ color: theme.node.muted }}>
                                                <Clock className="size-3 shrink-0" />
                                                <span>{formatSnapshotTime(snapshot.createdAt)}</span>
                                            </p>
                                        </div>
                                        <Popconfirm
                                            title={`确认回滚到版本 v${snapshot.revision}？`}
                                            description="回滚前系统会自动备份当前画布状态，可随时再次切回。"
                                            okText="确认回滚"
                                            cancelText="取消"
                                            onConfirm={() => handleRestore(snapshot)}
                                        >
                                            <Button
                                                size="small"
                                                type="default"
                                                icon={<RotateCcw className="size-3.5" />}
                                                loading={isRestoring}
                                                disabled={Boolean(restoringId) && !isRestoring}
                                            >
                                                回滚到此版本
                                            </Button>
                                        </Popconfirm>
                                    </div>
                                </li>
                            );
                        })}
                    </ol>
                )}
            </div>
        </Drawer>
    );
}
