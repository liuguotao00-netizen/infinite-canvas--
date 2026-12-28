import { useEffect, useState } from "react";
import { Tooltip } from "antd";
import { AlertTriangle, CloudCheck, CloudOff, LoaderCircle } from "lucide-react";

import {
    isCanvasDraftProject,
    selectCanvasProject,
    useCanvasStore,
    type CanvasProjectSaveStatus,
} from "@/features/canvas";
import { CanvasSyncOutboxDrawer } from "@/features/canvas/workspace/components/canvas-sync-outbox-drawer";

type UploadIndicatorState = "none" | "uploading" | "error";

function readNavigatorOnline(): boolean {
    if (typeof navigator === "undefined" || typeof navigator.onLine !== "boolean") return true;
    return navigator.onLine;
}

function statusTooltipLabel(
    status: CanvasProjectSaveStatus,
    options: { isDraft: boolean; online: boolean; uploadState: UploadIndicatorState; detail?: string },
): string {
    if (options.isDraft) return "空白草稿（产生编辑后自动保存），点击查看同步详情";
    if (!options.online) return "当前处于离线模式，更改已保存在本地 · 点击查看同步队列";
    if (status === "conflict") return options.detail || "云端冲突，本地副本已保留 · 点击处理冲突";
    if (status === "error") return options.detail || "本地保存失败 · 点击重试或查看诊断";
    if (options.uploadState === "error") return "存在媒体上传失败 · 点击查看上传队列";
    if (options.uploadState === "uploading") return "正在上传画布媒体 · 点击查看上传进度";
    if (status === "pending" || status === "saving") return options.detail || "正在同步到云端 · 点击查看同步队列";
    if (status === "saved") return "已保存 · 点击查看同步队列与排障诊断";
    return "尚未同步 · 点击查看同步队列与排障诊断";
}

/** 顶栏画布同步状态入口：Hover 显示清晰 Tooltip，点击打开唯一 Outbox 同步队列抽屉。 */
export function CanvasSyncStatus({ projectId }: { projectId: string }) {
    const status = useCanvasStore((state) => state.saveStatusById[projectId] || "idle");
    const detail = useCanvasStore((state) => state.saveDetailById[projectId]);
    const isDraft = useCanvasStore((state) => isCanvasDraftProject(state, projectId));
    const uploadState = useCanvasStore<UploadIndicatorState>((state) => {
        const project = selectCanvasProject(state, projectId);
        if (!project?.nodes.length) return "none";
        let uploading = false;
        for (const node of project.nodes) {
            if (node.metadata?.fileUpload === "error") return "error";
            if (node.metadata?.fileUpload === "uploading") uploading = true;
        }
        return uploading ? "uploading" : "none";
    });

    const [online, setOnline] = useState<boolean>(readNavigatorOnline);
    const [drawerOpen, setDrawerOpen] = useState(false);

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

    const hasError = status === "error" || status === "conflict" || uploadState === "error";
    const saving = !isDraft && (status === "pending" || status === "saving" || uploadState === "uploading");
    const hasPending = !online || saving;
    const tone = hasError ? "error" : hasPending ? "pending" : !isDraft && status === "saved" ? "done" : "idle";
    const label = statusTooltipLabel(status, { isDraft, online, uploadState, detail });
    const showDot = hasError || hasPending;

    return (
        <>
            <Tooltip title={label} placement="bottomRight">
                <button
                    type="button"
                    className={`canvas-sync-status-trigger canvas-sync-status-trigger--${tone} relative inline-flex size-8 shrink-0 cursor-pointer items-center justify-center rounded-full transition hover:bg-black/5 dark:hover:bg-white/10`}
                    aria-label={label}
                    aria-expanded={drawerOpen}
                    onClick={() => setDrawerOpen(true)}
                >
                    {!online ? (
                        <CloudOff className="size-4" />
                    ) : hasError ? (
                        <AlertTriangle className="size-4" />
                    ) : saving ? (
                        <LoaderCircle className="size-4 animate-spin motion-reduce:animate-none" />
                    ) : (
                        <CloudCheck className="size-4" />
                    )}
                    {showDot ? (
                        <span
                            aria-hidden="true"
                            data-sync-indicator-dot={hasError ? "error" : "pending"}
                            className={`absolute right-1.5 top-1.5 size-1.5 rounded-full ring-2 ring-white dark:ring-zinc-900 ${
                                hasError ? "bg-red-500" : "bg-amber-500"
                            }`}
                        />
                    ) : null}
                </button>
            </Tooltip>
            <CanvasSyncOutboxDrawer
                projectId={projectId}
                open={drawerOpen}
                onClose={() => setDrawerOpen(false)}
            />
        </>
    );
}
