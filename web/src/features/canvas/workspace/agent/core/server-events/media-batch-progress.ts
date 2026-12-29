import type {
    CanvasAgentMediaBatchItem,
    CanvasAgentMediaBatchMode,
    CanvasAgentMediaBatchPhase,
    CanvasAgentMediaBatchProgress,
} from "@/shared/types/canvas-agent";
import type { CanvasAssistantMessage } from "@/shared/types/canvas-assistant-session";

const MODE_LABELS: Record<CanvasAgentMediaBatchMode, string> = {
    image: "图片",
    video: "视频",
    audio: "音频",
};

const PHASE_LABELS: Record<CanvasAgentMediaBatchPhase, string> = {
    approval: "等待批量审批",
    canary: "试跑第 1 项",
    canary_done: "试跑完成，等待确认继续",
    running: "批量生成中",
    done: "批量生成完成",
};

type MediaBatchProgressSummary = {
    total: number;
    succeeded: number;
    failed: number;
    submitted: number;
    pending: number;
    cancelled: number;
    finished: number;
    percent: number;
    isTerminal: boolean;
};

function sortItemsByIndex(items: readonly CanvasAgentMediaBatchItem[]): CanvasAgentMediaBatchItem[] {
    const byIndex = new Map<number, CanvasAgentMediaBatchItem>();
    for (const item of items) {
        byIndex.set(item.index, { ...item });
    }
    return Array.from(byIndex.values()).sort((left, right) => left.index - right.index);
}

/**
 * 合并批量媒体生成进度快照：
 * - 非增量（`delta !== true`）或批次切换时全量替换并按 `index` 排序；
 * - 增量（`delta === true`）且同 `batchId` 时按 `index` 幂等合并已有条目，并在重试恢复非失败态时清除旧报错。
 */
export function mergeAgentMediaBatchProgress(
    previous: CanvasAgentMediaBatchProgress | undefined,
    incoming: CanvasAgentMediaBatchProgress,
): CanvasAgentMediaBatchProgress {
    if (!incoming.delta || !previous || previous.batchId !== incoming.batchId) {
        return {
            ...incoming,
            delta: false,
            items: sortItemsByIndex(incoming.items),
        };
    }

    const byIndex = new Map<number, CanvasAgentMediaBatchItem>();
    for (const item of previous.items) {
        byIndex.set(item.index, { ...item });
    }
    for (const item of incoming.items) {
        const existing = byIndex.get(item.index);
        if (!existing) {
            byIndex.set(item.index, { ...item });
            continue;
        }
        const merged: CanvasAgentMediaBatchItem = {
            ...existing,
            ...item,
            nodeId: item.nodeId || existing.nodeId,
            title: item.title ?? existing.title,
        };
        if (item.status !== "failed" && item.error === undefined) {
            delete merged.error;
        }
        byIndex.set(item.index, merged);
    }

    return {
        ...previous,
        ...incoming,
        delta: false,
        items: Array.from(byIndex.values()).sort((left, right) => left.index - right.index),
    };
}

/** 从会话消息列表末尾倒序查找最近一次批量媒体进度快照。 */
export function latestAgentMediaBatch(
    messages: readonly CanvasAssistantMessage[],
): CanvasAgentMediaBatchProgress | undefined {
    for (let index = messages.length - 1; index >= 0; index -= 1) {
        const message = messages[index];
        if (message?.role === "assistant" && message.mediaBatch) {
            return message.mediaBatch;
        }
    }
    return undefined;
}

/**
 * 纯统计 helper：基于 items 与 total 聚合各状态计数、完成百分比与终态标记，
 * 与后端权威协议严格一致（不依赖冗余后端计数字段）。
 */
export function summarizeMediaBatchProgress(batch: CanvasAgentMediaBatchProgress): MediaBatchProgressSummary {
    let succeeded = 0;
    let failed = 0;
    let submitted = 0;
    let pending = 0;
    let cancelled = 0;

    for (const item of batch.items) {
        switch (item.status) {
            case "succeeded":
                succeeded += 1;
                break;
            case "failed":
                failed += 1;
                break;
            case "submitted":
                submitted += 1;
                break;
            case "cancelled":
                cancelled += 1;
                break;
            case "pending":
            default:
                pending += 1;
                break;
        }
    }

    const total = Math.max(0, batch.total, batch.items.length);
    const missingItems = Math.max(0, total - batch.items.length);
    pending += missingItems;

    const finished = Math.min(total, succeeded + failed + cancelled);
    const isTerminal = batch.phase === "done";
    const percent = total > 0 ? Math.min(100, Math.round((finished / total) * 100)) : isTerminal ? 100 : 0;

    return {
        total,
        succeeded,
        failed,
        submitted,
        pending,
        cancelled,
        finished,
        percent,
        isTerminal,
    };
}

/** 将批量媒体阶段与汇总状态映射为用户可读的简体中文状态文案。 */
export function agentMediaBatchPhaseLabel(
    phase: CanvasAgentMediaBatchPhase,
    summary?: Pick<MediaBatchProgressSummary, "succeeded" | "failed" | "cancelled" | "total">,
): string {
    if (phase === "done" && summary) {
        if (summary.failed > 0 && summary.succeeded > 0) return "部分生成失败";
        if (summary.failed > 0 && summary.succeeded === 0) return "批量生成失败";
        if (summary.total > 0 && summary.cancelled === summary.total) return "批量任务已取消";
    }
    return PHASE_LABELS[phase] || "批量生成中";
}

/** 批量媒体模式中文短标签。 */
export function mediaBatchModeLabel(mode: CanvasAgentMediaBatchMode): string {
    return MODE_LABELS[mode] || "媒体";
}
