import { useEffect, useMemo, useRef, useState } from "react";
import { App, message as staticMessage } from "antd";
import { ArrowUpRight, ChevronDown, RotateCcw } from "lucide-react";

import { undoAgentCanvasStep } from "@/features/canvas/services/api/agent-run";
import { dismissReferenceChipHoverPreview, scheduleReferenceChipHoverPreview } from "@/features/canvas/workspace/primitives/canvas-mention-hover-preview";
import { setCanvasAgentHoverHighlight } from "@/features/canvas/workspace/shared/canvas-agent-hover-highlight";
import { isCanvasImageNodeType } from "@/features/canvas/workspace/utils/canvas-panorama";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { applyRemoteAgentCanvasChange, hasRemoteUserDataSyncSession } from "@/shared/runtime-bridge";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasAgentToolEvent } from "@/shared/types/canvas";
import {
    agentCanvasUndoTarget,
    canvasUndoErrorMessage,
    isLatestUndoableStepInRun,
} from "../core/agent-canvas-undo";
import { useCanvasAssistantApiContext } from "./assistant-ui-context";
import {
    CanvasNodeSummaryThumb,
    resolveSafeHoverPreviewUrl,
    useCanvasThreadNodeIndex,
    type CanvasNodeChipSummary,
} from "./assistant-ui-thread-markdown";

const COLLAPSED_ROW_LIMIT = 4;

function isReadOnlyToolName(name: string) {
    return (
        name.startsWith("get_")
        || name.startsWith("list_")
        || name.startsWith("search_")
        || name.startsWith("preflight_")
        || name.startsWith("read_")
        || name.startsWith("delete_")
        || name === "present_choices"
    );
}

function collectMutatedNodeIds(events: readonly CanvasAgentToolEvent[]): string[] {
    const ids: string[] = [];
    const seen = new Set<string>();
    const push = (id: string | undefined) => {
        const trimmed = id?.trim();
        if (!trimmed || seen.has(trimmed)) return;
        seen.add(trimmed);
        ids.push(trimmed);
    };
    for (const event of events) {
        if (event.status !== "completed" || event.undoStatus === "undone") continue;
        if (isReadOnlyToolName(event.name)) continue;
        push(event.nodeId);
        push(event.delivery?.draft?.nodeId);
        if (event.nodeIds?.length) {
            for (const id of event.nodeIds) push(id);
        }
    }
    return ids;
}

function nodeStatusLabel(node: CanvasNodeChipSummary) {
    if (node.status === "generating" || node.status === "pending" || node.status === "running") return "生成中";
    if (node.status === "error" || node.status === "failed") return "失败";
    if (isCanvasImageNodeType(node.type as CanvasNodeType) || node.type === CanvasNodeType.Video || node.type === CanvasNodeType.Audio) {
        return node.spec ? `${node.spec} · 已交付` : "已交付";
    }
    if (node.type === CanvasNodeType.Text) return "文本";
    if (node.type === CanvasNodeType.Group) return "分组";
    return node.spec || "";
}

function ChangedNodeRow({
    node,
    onFocus,
}: {
    node: CanvasNodeChipSummary;
    onFocus: (nodeId: string) => void;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const rowRef = useRef<HTMLButtonElement | null>(null);
    const isImage = isCanvasImageNodeType(node.type as CanvasNodeType);
    const previewUrl = useResourceAccessUrl(node.storageKey, node.previewUrl, {
        variant: "original",
        enabled: isImage && Boolean(node.storageKey || node.previewUrl),
    });
    const title = node.title?.trim() || `${node.type} 节点`;
    const meta = nodeStatusLabel(node);

    useEffect(() => {
        const anchor = rowRef.current;
        return () => {
            if (anchor) dismissReferenceChipHoverPreview(anchor);
            else dismissReferenceChipHoverPreview();
            setCanvasAgentHoverHighlight(null);
        };
    }, []);

    return (
        <button
            ref={rowRef}
            type="button"
            onClick={() => {
                if (rowRef.current) dismissReferenceChipHoverPreview(rowRef.current, { suppressAnchor: true, resetWarm: true });
                else dismissReferenceChipHoverPreview();
                setCanvasAgentHoverHighlight(null);
                onFocus(node.id);
            }}
            onMouseEnter={() => {
                setCanvasAgentHoverHighlight(node.id);
                const safePreview = resolveSafeHoverPreviewUrl(rowRef.current, isImage, previewUrl);
                if (rowRef.current && safePreview) {
                    scheduleReferenceChipHoverPreview({
                        anchor: rowRef.current,
                        getPreviewUrl: () => resolveSafeHoverPreviewUrl(rowRef.current, isImage, previewUrl),
                        kind: isImage ? "image" : node.type === CanvasNodeType.Video ? "video" : undefined,
                        label: title,
                        subtitle: meta,
                        theme,
                    });
                }
            }}
            onMouseLeave={() => {
                setCanvasAgentHoverHighlight(null);
                if (rowRef.current) dismissReferenceChipHoverPreview(rowRef.current);
            }}
            className="group/change flex w-full cursor-pointer items-center gap-2.5 px-2 py-1.5 text-left transition-colors hover:bg-foreground/[0.045]"
            title={`定位画布节点：${title}`}
        >
            <CanvasNodeSummaryThumb node={node} sizeClass="h-7 w-10 rounded-[4px]" iconClass="size-3.5" />
            <span className="min-w-0 flex-1 truncate text-xs font-medium" style={{ color: theme.node.text }}>
                {title}
            </span>
            {meta ? (
                <span className="shrink-0 text-[11px] tabular-nums" style={{ color: theme.node.muted }}>
                    {meta}
                </span>
            ) : null}
            <ArrowUpRight
                className="size-3.5 shrink-0 opacity-40 transition-opacity group-hover/change:opacity-100"
                style={{ color: theme.node.muted }}
                aria-hidden="true"
            />
        </button>
    );
}

/**
 * 回复末尾本轮画布变更结果卡：一行一个单列行展示新建/修改节点，提供「定位全部」与同源单步 CAS「撤销上一步」，
 * 免去用户反复点开折叠活动组寻找「定位节点」的路径。
 */
export function CanvasTurnChangesCard({
    messageId,
    runId,
    messageToolEvents,
}: {
    messageId: string;
    runId?: string;
    messageToolEvents: readonly CanvasAgentToolEvent[];
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const nodeById = useCanvasThreadNodeIndex();
    const { onFocusNode, onFocusNodes, getRunToolEvents, onMarkToolEventUndone } = useCanvasAssistantApiContext();
    const app = App.useApp();
    const notify = app.message && typeof app.message.warning === "function" ? app.message : staticMessage;

    const [expanded, setExpanded] = useState(false);
    const [undoPending, setUndoPending] = useState(false);
    const [localUndoneStepId, setLocalUndoneStepId] = useState<string | null>(null);
    const undoInFlightRef = useRef(false);

    const changedNodes = useMemo(() => {
        const ids = collectMutatedNodeIds(messageToolEvents);
        return ids
            .map((id) => nodeById.get(id))
            .filter((item): item is CanvasNodeChipSummary => Boolean(item));
    }, [messageToolEvents, nodeById]);

    const runToolEvents = useMemo(() => getRunToolEvents(runId, messageId), [getRunToolEvents, messageId, runId]);
    const latestUndoTarget = useMemo(() => {
        for (let index = messageToolEvents.length - 1; index >= 0; index -= 1) {
            const event = messageToolEvents[index]!;
            if (event.undoStatus === "undone") continue;
            const target = agentCanvasUndoTarget(event);
            if (!target) continue;
            if (localUndoneStepId === target.stepId) return null;
            if (isLatestUndoableStepInRun(target, runToolEvents)) return target;
        }
        return null;
    }, [localUndoneStepId, messageToolEvents, runToolEvents]);

    if (!changedNodes.length) return null;

    const hiddenCount = Math.max(0, changedNodes.length - COLLAPSED_ROW_LIMIT);
    const visibleNodes = expanded || hiddenCount === 0 ? changedNodes : changedNodes.slice(0, COLLAPSED_ROW_LIMIT);

    const handleUndo = async () => {
        if (!latestUndoTarget || undoInFlightRef.current) return;
        undoInFlightRef.current = true;
        setUndoPending(true);
        try {
            const result = await undoAgentCanvasStep(latestUndoTarget.runId, {
                stepId: latestUndoTarget.stepId,
                expectedSnapshotHash: latestUndoTarget.expectedSnapshotHash,
            });
            if (!result.accepted) {
                notify.warning("当前步骤暂不可撤销");
                return;
            }
            setLocalUndoneStepId(latestUndoTarget.stepId);
            onMarkToolEventUndone?.(messageId, latestUndoTarget.stepId);
            if (hasRemoteUserDataSyncSession()) {
                const targetCanvasId = result.canvasId || latestUndoTarget.canvasId;
                await applyRemoteAgentCanvasChange(targetCanvasId, {
                    canvasId: targetCanvasId,
                    projectId: targetCanvasId,
                    revision: result.revision,
                    source: "agent_undo",
                }).catch(() => undefined);
            }
            notify.success("已撤销上一步画布修改");
        } catch (error) {
            const feedback = canvasUndoErrorMessage(error);
            if (feedback.level === "warning") notify.warning(feedback.text);
            else notify.error(feedback.text);
        } finally {
            undoInFlightRef.current = false;
            setUndoPending(false);
        }
    };

    return (
        <div
            data-canvas-turn-changes
            className="mb-1.5 rounded-lg border p-2 text-xs"
            style={{
                borderColor: theme.node.stroke,
                background: colorTheme === "dark" ? "rgba(255, 255, 255, 0.025)" : "rgba(24, 24, 27, 0.02)",
            }}
        >
            <div className="flex items-center justify-between gap-2 px-0.5">
                <span className="text-[11.5px]" style={{ color: theme.node.muted }}>
                    本轮画布变更
                </span>
                <div className="flex shrink-0 items-center gap-2 text-[11.5px]">
                    {changedNodes.length > 1 ? (
                        <button
                            type="button"
                            onClick={() => onFocusNodes(changedNodes.map((item) => item.id))}
                            className="cursor-pointer transition-colors hover:underline"
                            style={{ color: theme.node.muted }}
                        >
                            定位全部
                        </button>
                    ) : null}
                    {changedNodes.length > 1 && latestUndoTarget ? (
                        <span style={{ color: theme.node.stroke }}>·</span>
                    ) : null}
                    {latestUndoTarget ? (
                        <button
                            type="button"
                            disabled={undoPending}
                            onClick={() => void handleUndo()}
                            className="inline-flex cursor-pointer items-center gap-1 transition-colors hover:text-foreground disabled:cursor-not-allowed disabled:opacity-50"
                            style={{ color: theme.node.muted }}
                        >
                            <RotateCcw className={undoPending ? "size-3 animate-spin" : "size-3"} aria-hidden="true" />
                            <span>{undoPending ? "撤销中..." : "撤销上一步"}</span>
                        </button>
                    ) : null}
                </div>
            </div>

            <div
                className="mt-1.5 divide-y overflow-hidden rounded-md border"
                style={{
                    borderColor: theme.node.stroke,
                    background: theme.toolbar.panel,
                }}
            >
                {visibleNodes.map((node) => (
                    <div key={node.id} style={{ borderColor: theme.node.stroke }}>
                        <ChangedNodeRow node={node} onFocus={onFocusNode} />
                    </div>
                ))}
            </div>

            {hiddenCount > 0 ? (
                <button
                    type="button"
                    onClick={() => setExpanded((current) => !current)}
                    className="mt-1.5 inline-flex w-full cursor-pointer items-center justify-center gap-1 rounded py-0.5 text-[11px] transition-colors hover:text-foreground"
                    style={{ color: theme.node.muted }}
                >
                    <span>{expanded ? "收起节点列表" : `展开其余 ${hiddenCount} 个节点`}</span>
                    <ChevronDown className={`size-3 transition-transform ${expanded ? "rotate-180" : ""}`} aria-hidden="true" />
                </button>
            ) : null}
        </div>
    );
}
