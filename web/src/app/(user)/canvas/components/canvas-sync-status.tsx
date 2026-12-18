"use client";

import { Popover } from "antd";
import { CloudCheck, LoaderCircle } from "lucide-react";

import { useCanvasStore, type CanvasProjectSaveStatus } from "@/stores/use-canvas-store";

function statusLabel(status: CanvasProjectSaveStatus, detail?: string) {
    if (detail) return detail;
    if (status === "pending" || status === "saving") return "正在保存";
    if (status === "saved") return "已保存";
    if (status === "error") return "保存失败";
    return "尚未同步";
}

export function CanvasSyncStatus({ projectId }: { projectId: string }) {
    const status = useCanvasStore((state) => state.saveStatusById[projectId] || "idle");
    const detail = useCanvasStore((state) => state.saveDetailById[projectId]);
    const saving = status === "pending" || status === "saving";
    const tone = saving ? "pending" : status === "saved" ? "done" : status === "error" ? "error" : "idle";
    const label = statusLabel(status, detail);
    const showDetail = Boolean(detail && (status === "error" || status === "pending" || saving));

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
            content={<p className="m-0 max-w-xs text-sm leading-relaxed">{label}</p>}
        >
            {trigger}
        </Popover>
    );
}