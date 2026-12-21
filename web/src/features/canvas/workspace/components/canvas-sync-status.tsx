"use client";

import { Popover } from "antd";
import { CloudCheck, LoaderCircle } from "lucide-react";

import { retryCanvasStorePersistence, useCanvasStore, type CanvasProjectSaveStatus } from "@/features/canvas";

function statusLabel(status: CanvasProjectSaveStatus, detail?: string) {
    if (detail) return detail;
    if (status === "pending" || status === "saving") return "正在保存";
    if (status === "saved") return "已保存";
    if (status === "conflict") return "云端冲突，本地副本已保留";
    if (status === "error") return "本地保存失败";
    return "尚未同步";
}

export function CanvasSyncStatus({ projectId }: { projectId: string }) {
    const status = useCanvasStore((state) => state.saveStatusById[projectId] || "idle");
    const detail = useCanvasStore((state) => state.saveDetailById[projectId]);
    const saving = status === "pending" || status === "saving";
    const tone = saving ? "pending" : status === "saved" ? "done" : status === "error" || status === "conflict" ? "error" : "idle";
    const label = statusLabel(status, detail);
    const showDetail = Boolean(detail && (status === "error" || status === "conflict" || status === "pending" || saving));

    const trigger = (
        <span
            className={`canvas-sync-status-trigger canvas-sync-status-trigger--${tone} inline-flex size-8 shrink-0 items-center justify-center rounded-full`}
            role="status"
            aria-label={label}
            title={label}
        >
            {saving ? <LoaderCircle className="size-4 animate-spin motion-reduce:animate-none" /> : <CloudCheck className="size-4" />}
        </span>
    );

    if (!showDetail) return trigger;

    return (
        <Popover
            trigger={["hover", "click"]}
            placement="bottomRight"
            content={
                <div className="max-w-xs space-y-2 text-sm leading-relaxed">
                    <p className="m-0">{label}</p>
                    {status === "error" ? (
                        <button
                            type="button"
                            className="rounded border border-zinc-300 px-2 py-1 text-xs transition hover:bg-zinc-100 dark:border-zinc-700 dark:hover:bg-zinc-800"
                            onClick={() => void retryCanvasStorePersistence().catch(() => undefined)}
                        >
                            重试本地保存
                        </button>
                    ) : null}
                </div>
            }
        >
            {trigger}
        </Popover>
    );
}