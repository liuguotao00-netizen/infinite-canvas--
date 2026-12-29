import { useState } from "react";
import { AlertCircle, ChevronDown, Layers, ScanEye, X } from "lucide-react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type {
    CanvasAgentMediaBatchItem,
    CanvasAgentMediaBatchItemStatus,
    CanvasAgentMediaBatchProgress,
} from "@/shared/types/canvas-agent";
import {
    agentMediaBatchPhaseLabel,
    mediaBatchModeLabel,
    summarizeMediaBatchProgress,
} from "../core/server-events/media-batch-progress";

const ITEM_STATUS_COLORS: Record<CanvasAgentMediaBatchItemStatus, string> = {
    succeeded: "bg-emerald-500",
    submitted: "bg-blue-500 animate-pulse",
    failed: "bg-red-500",
    cancelled: "bg-zinc-400 dark:bg-zinc-600",
    pending: "bg-black/15 dark:bg-white/20",
};

const ITEM_STATUS_LABELS: Record<CanvasAgentMediaBatchItemStatus, string> = {
    succeeded: "已完成",
    submitted: "生成中",
    failed: "失败",
    cancelled: "已取消",
    pending: "待提交",
};

function itemTooltip(item: CanvasAgentMediaBatchItem): string {
    const label = item.title?.trim() || `#${item.index + 1}`;
    const status = ITEM_STATUS_LABELS[item.status] || item.status;
    const attempts = item.attempts && item.attempts > 1 ? `（第 ${item.attempts} 次）` : "";
    return item.error ? `${label} · ${status}${attempts}：${item.error}` : `${label} · ${status}${attempts}`;
}

/**
 * 批量媒体生成进度条（对齐后端 MediaBatchProgressPayload 权威协议）：
 * - 渲染于助手输入区上方，展示模式/阶段、并发数、进度条与按条目状态着色的方块网格（不足 total 时补齐 pending 占位格）；
 * - `canary_done` 阶段提供快捷操作按钮，直接发送继续/取消批次指令；
 * - 点击带 nodeId 的方块直接定位画布节点；存在失败条目时支持展开失败明细；终态（phase === "done"）后支持用户手动关闭。
 */
export function CanvasMediaBatchBar({
    batch,
    onFocusNode,
    onDismiss,
    onContinueBatch,
    onCancelBatch,
    onVisualQa,
    actionsDisabled = false,
}: {
    batch: CanvasAgentMediaBatchProgress;
    onFocusNode?: (nodeId: string) => void;
    onDismiss?: () => void;
    onContinueBatch?: (batchId: string) => void;
    onCancelBatch?: (batchId: string) => void;
    /** 批量图片完成后触发一键视觉质检，传入本次成功的成图节点 ID 列表。 */
    onVisualQa?: (nodeIds: string[]) => void;
    actionsDisabled?: boolean;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const [showFailed, setShowFailed] = useState(false);
    const summary = summarizeMediaBatchProgress(batch);
    const failedItems = batch.items.filter((item) => item.status === "failed");
    const succeededNodeIds = batch.items
        .filter((item) => item.status === "succeeded" && Boolean(item.nodeId))
        .map((item) => item.nodeId);
    const showVisualQaAction = Boolean(
        batch.mode === "image"
        && summary.isTerminal
        && succeededNodeIds.length > 0
        && onVisualQa,
    );
    const phaseLabel = agentMediaBatchPhaseLabel(batch.phase, summary);
    const modeLabel = mediaBatchModeLabel(batch.mode);

    // items 数量少于 total 时补齐缺省 pending 占位方格，确保网格总数与后端 total 严格一致。
    const displayItems: CanvasAgentMediaBatchItem[] = (() => {
        if (summary.total <= 0) return [];
        const byIndex = new Map<number, CanvasAgentMediaBatchItem>();
        for (const item of batch.items) {
            byIndex.set(item.index, item);
        }
        const slots: CanvasAgentMediaBatchItem[] = [];
        for (let idx = 0; idx < summary.total; idx += 1) {
            slots.push(byIndex.get(idx) ?? { index: idx, nodeId: "", status: "pending" });
        }
        return slots;
    })();

    return (
        <div
            data-slot="canvas-media-batch-bar"
            data-batch-id={batch.batchId}
            data-batch-phase={batch.phase}
            data-batch-mode={batch.mode}
            className="mx-3 mb-2 rounded-xl border px-3 py-2 text-xs"
            style={{
                background: theme.toolbar.panel,
                borderColor: theme.node.stroke,
                color: theme.node.text,
            }}
        >
            <div className="flex items-center justify-between gap-2">
                <div className="flex min-w-0 items-center gap-1.5">
                    <Layers className="size-3.5 shrink-0 opacity-70" aria-hidden="true" />
                    <span className="truncate font-medium">
                        批量{modeLabel} · {phaseLabel}
                    </span>
                    <span className="shrink-0 tabular-nums text-[11px]" style={{ color: theme.node.muted }}>
                        {summary.finished}/{summary.total}
                    </span>
                    {batch.concurrency > 0 && !summary.isTerminal ? (
                        <span className="shrink-0 tabular-nums text-[11px] opacity-70" style={{ color: theme.node.muted }}>
                            · 并发 {batch.concurrency}
                        </span>
                    ) : null}
                </div>
                <div className="flex shrink-0 items-center gap-1.5">
                    {summary.failed > 0 ? (
                        <button
                            type="button"
                            onClick={() => setShowFailed((prev) => !prev)}
                            className="inline-flex cursor-pointer items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] font-medium text-red-500 transition-colors hover:bg-red-500/10"
                        >
                            <AlertCircle className="size-3" aria-hidden="true" />
                            <span>失败 {summary.failed}</span>
                            <ChevronDown className={`size-3 transition-transform ${showFailed ? "rotate-180" : ""}`} aria-hidden="true" />
                        </button>
                    ) : null}
                    {summary.isTerminal && onDismiss ? (
                        <button
                            type="button"
                            aria-label="关闭批量进度条"
                            onClick={onDismiss}
                            className="inline-flex size-5 cursor-pointer items-center justify-center rounded-md opacity-60 transition-opacity hover:opacity-100"
                            style={{ color: theme.node.muted }}
                        >
                            <X className="size-3.5" aria-hidden="true" />
                        </button>
                    ) : null}
                </div>
            </div>

            <div className="mt-1.5 h-1.5 w-full overflow-hidden rounded-full bg-black/10 dark:bg-white/10">
                <div
                    className={`h-full rounded-full transition-[width] duration-300 ${summary.failed > 0 && summary.isTerminal ? "bg-amber-500" : batch.phase === "canary_done" ? "bg-amber-500" : summary.percent >= 100 ? "bg-emerald-500" : "bg-blue-500"}`}
                    style={{ width: `${summary.percent}%` }}
                />
            </div>

            {displayItems.length > 0 ? (
                <div className="mt-2 flex flex-wrap gap-1" role="list" aria-label="批量媒体条目进度">
                    {displayItems.map((item) => {
                        const clickable = Boolean(item.nodeId && onFocusNode);
                        const colorClass = ITEM_STATUS_COLORS[item.status] || ITEM_STATUS_COLORS.pending;
                        return (
                            <button
                                key={`${item.index}-${item.nodeId || "pending"}`}
                                type="button"
                                role="listitem"
                                disabled={!clickable}
                                title={itemTooltip(item)}
                                aria-label={itemTooltip(item)}
                                onClick={() => {
                                    if (item.nodeId) onFocusNode?.(item.nodeId);
                                }}
                                className={`h-2.5 w-2.5 rounded-[3px] transition-transform ${colorClass} ${clickable ? "cursor-pointer hover:scale-125" : "cursor-default"}`}
                            />
                        );
                    })}
                </div>
            ) : null}

            {batch.phase === "canary_done" && (onContinueBatch || onCancelBatch) ? (
                <div className="mt-2 flex flex-wrap items-center justify-end gap-1.5">
                    {onCancelBatch ? (
                        <button
                            type="button"
                            disabled={actionsDisabled}
                            onClick={() => onCancelBatch(batch.batchId)}
                            className="inline-flex h-6 cursor-pointer items-center justify-center rounded-md border px-2 text-[11px] font-medium transition-opacity hover:opacity-100 disabled:cursor-not-allowed disabled:opacity-45"
                            style={{ borderColor: theme.node.stroke, color: theme.node.muted }}
                        >
                            取消未提交批次
                        </button>
                    ) : null}
                    {onContinueBatch ? (
                        <button
                            type="button"
                            disabled={actionsDisabled}
                            onClick={() => onContinueBatch(batch.batchId)}
                            className="inline-flex h-6 cursor-pointer items-center justify-center rounded-md px-2.5 text-[11px] font-medium transition-opacity disabled:cursor-not-allowed disabled:opacity-45"
                            style={{ background: theme.node.text, color: theme.canvas.background }}
                        >
                            继续生成剩余批次
                        </button>
                    ) : null}
                </div>
            ) : null}

            {showVisualQaAction ? (
                <div className="mt-2 flex items-center justify-between gap-2">
                    <span className="truncate text-[11px]" style={{ color: theme.node.muted }}>
                        已完成 {succeededNodeIds.length} 张成图，可核对细节保真
                    </span>
                    <button
                        type="button"
                        disabled={actionsDisabled}
                        onClick={() => onVisualQa?.(succeededNodeIds)}
                        className="inline-flex h-6 shrink-0 cursor-pointer items-center gap-1 rounded-md border px-2 text-[11px] font-medium transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-45"
                        style={{
                            borderColor: theme.node.stroke,
                            background: theme.toolbar.itemHover,
                            color: theme.node.text,
                        }}
                    >
                        <ScanEye className="size-3" aria-hidden="true" />
                        <span>视觉质检</span>
                    </button>
                </div>
            ) : null}

            {showFailed && failedItems.length > 0 ? (
                <div
                    className="mt-2 max-h-28 space-y-1 overflow-y-auto rounded-lg border p-2 text-[11px]"
                    style={{ borderColor: theme.node.stroke, background: `color-mix(in srgb, ${theme.node.text} 3%, transparent)` }}
                >
                    {failedItems.map((item) => (
                        <div key={`fail-${item.index}`} className="flex items-start justify-between gap-2">
                            <span className="min-w-0 flex-1 break-words text-red-500">
                                {item.title?.trim() || `第 ${item.index + 1} 项`}
                                {item.attempts && item.attempts > 1 ? `（重试 ${item.attempts} 次）` : ""}：
                                {item.error || "生成失败"}
                            </span>
                            {item.nodeId && onFocusNode ? (
                                <button
                                    type="button"
                                    onClick={() => onFocusNode(item.nodeId)}
                                    className="shrink-0 cursor-pointer underline opacity-75 hover:opacity-100"
                                    style={{ color: theme.node.text }}
                                >
                                    定位
                                </button>
                            ) : null}
                        </div>
                    ))}
                </div>
            ) : null}
        </div>
    );
}
