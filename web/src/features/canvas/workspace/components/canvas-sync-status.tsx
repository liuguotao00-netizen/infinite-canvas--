import { useEffect, useState } from "react";
import { Popover, Tooltip } from "antd";
import { AlertTriangle, CloudCheck, CloudOff, LoaderCircle } from "lucide-react";

import {
    isCanvasDraftProject,
    selectCanvasProject,
    useCanvasStore,
    type CanvasProjectSaveStatus,
} from "@/features/canvas";
import { CanvasSyncIssuePopoverContent } from "@/features/canvas/workspace/components/canvas-sync-issue-popover";

type UploadIndicatorState = "none" | "uploading" | "error";

function readNavigatorOnline(): boolean {
    if (typeof navigator === "undefined" || typeof navigator.onLine !== "boolean") return true;
    return navigator.onLine;
}

function statusTooltipLabel(
    status: CanvasProjectSaveStatus,
    options: { isDraft: boolean; online: boolean; uploadState: UploadIndicatorState; detail?: string },
): string {
    if (!options.online) return "当前处于离线模式，更改已保存在本地 · 点击查看";
    if (status === "conflict") return options.detail || "云端版本冲突，本地副本已保留 · 点击处理";
    if (status === "error") return options.detail || "画布保存失败 · 点击重试";
    if (options.uploadState === "error") return "存在媒体上传失败 · 点击查看";
    if (options.isDraft) return "空白草稿（编辑后自动保存）";
    if (options.uploadState === "uploading") return "正在上传画布媒体...";
    if (status === "pending" || status === "saving") return options.detail || "正在同步到云端...";
    if (status === "saved") return "已自动保存到云端";
    return "编辑后自动保存";
}

/**
 * 顶栏画布同步状态指示器（常态隐形、异常显形）：
 * - 已保存 / 同步中 / 空白草稿：仅渲染不可点击的极简状态图标与 Hover Tooltip，不弹出大抽屉；
 * - 离线 / 保存失败 / 媒体上传失败 / 云端冲突：允许点击展开紧凑故障处理 Popover。
 */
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
    const [popoverOpen, setPopoverOpen] = useState(false);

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
    const hasIssue = !online || hasError;
    const tone = hasError ? "error" : !online || saving ? "pending" : !isDraft && status === "saved" ? "done" : "idle";
    const label = statusTooltipLabel(status, { isDraft, online, uploadState, detail });

    // 异常或离线恢复后自动关闭故障浮层，回到安静态。
    useEffect(() => {
        if (!hasIssue && popoverOpen) {
            setPopoverOpen(false);
        }
    }, [hasIssue, popoverOpen]);

    if (!hasIssue) {
        return (
            <Tooltip title={label} placement="bottomRight">
                <span
                    role="status"
                    aria-label={label}
                    className={`canvas-sync-status-trigger canvas-sync-status-trigger--${tone} inline-flex size-8 shrink-0 items-center justify-center rounded-full`}
                >
                    {saving ? <LoaderCircle className="size-4 animate-spin motion-reduce:animate-none" /> : <CloudCheck className="size-4" />}
                </span>
            </Tooltip>
        );
    }

    return (
        <Tooltip title={popoverOpen ? undefined : label} placement="bottomRight">
            <span className="inline-flex">
                <Popover
                    trigger="click"
                    placement="bottomRight"
                    open={popoverOpen}
                    onOpenChange={setPopoverOpen}
                    destroyOnHidden
                    content={
                        popoverOpen ? (
                            <CanvasSyncIssuePopoverContent
                                projectId={projectId}
                                online={online}
                                onClose={() => setPopoverOpen(false)}
                            />
                        ) : (
                            <span />
                        )
                    }
                >
                    <button
                        type="button"
                        className={`canvas-sync-status-trigger canvas-sync-status-trigger--${tone} relative inline-flex size-8 shrink-0 cursor-pointer items-center justify-center rounded-full transition hover:bg-black/5 dark:hover:bg-white/10`}
                        aria-label={label}
                        aria-expanded={popoverOpen}
                    >
                        {!online ? <CloudOff className="size-4" /> : <AlertTriangle className="size-4" />}
                        <span
                            aria-hidden="true"
                            data-sync-indicator-dot={hasError ? "error" : "pending"}
                            className={`absolute right-1.5 top-1.5 size-1.5 rounded-full ring-2 ring-white dark:ring-zinc-900 ${
                                hasError ? "bg-red-500" : "bg-amber-500"
                            }`}
                        />
                    </button>
                </Popover>
            </span>
        </Tooltip>
    );
}
