import { useRef, useState } from "react";
import { App, message as staticMessage } from "antd";
import {
    Brain,
    CircleHelp,
    Film,
    GitBranch,
    Image as ImageIcon,
    Laptop,
    Pencil,
    RotateCcw,
    Search,
    Trash2,
    Volume2,
    Wrench,
} from "lucide-react";
import { ToolCall, type ToolCallDetailRow } from "@/features/canvas/workspace/assistant-ui/elements/tool-call";
import { undoAgentCanvasStep, type UndoAgentCanvasStepResult } from "@/features/canvas/services/api/agent-run";
import { canvasAgentToolPresentation, hasCanvasAgentToolPresentation } from "@/shared/lib/agent-tool-meta";
import { canvasAgentToolCardView } from "@/features/canvas/lib/canvas-agent-tool-presentation";
import { canvasAgentToolResultLines, projectCanvasAgentToolRequest } from "@/features/canvas/lib/canvas-agent-tool-detail";
import { applyRemoteAgentCanvasChange, hasRemoteUserDataSyncSession } from "@/shared/runtime-bridge";
import type { CanvasAgentToolEvent } from "@/shared/types/canvas";
import {
    agentCanvasUndoTarget,
    canvasUndoErrorMessage,
    isLatestUndoableStepInRun,
} from "../core/agent-canvas-undo";
import { CanvasInteractionHistory, type InteractionHistory } from "./canvas-interaction-history";
import { CanvasKnowledgeCitationRail } from "./canvas-knowledge-citation-rail";

type Props = {
    event: CanvasAgentToolEvent;
    attempts: readonly CanvasAgentToolEvent[];
    messageId: string;
    /** 同一 Run 下的全部工具事件，用于判定当前步是否为同 Run 最新有效未撤销画布突变。 */
    runToolEvents?: readonly CanvasAgentToolEvent[];
    history?: InteractionHistory;
    onFocusNode: (nodeId: string) => void;
    /** 单步撤销成功后将本地消息内对应 toolEvent.undoStatus 置为 "undone"。 */
    onMarkToolEventUndone?: (messageId: string, stepId: string) => void;
    /** 撤销成功后触发画布远端同步刷新（未传时默认经 runtime-bridge 回读）。 */
    onCanvasUndone?: (result: UndoAgentCanvasStepResult) => Promise<unknown> | unknown;
};

/** 折叠后的活动摘要也只能引用注册过的中文工具名。 */
export function canvasToolLabel(name: string) {
    if (name === "knowledge_search") return "知识库检索";
    return hasCanvasAgentToolPresentation(name) ? canvasAgentToolPresentation(name).title : "画布操作";
}

function canvasToolIcon(name: string) {
    const iconClass = "size-3.5 shrink-0";
    if (name.startsWith("bridge_")) return <Laptop className={iconClass} />;
    if (name === "generate_image" || name === "edit_image") return <ImageIcon className={iconClass} />;
    if (name === "generate_video") return <Film className={iconClass} />;
    if (name === "generate_audio") return <Volume2 className={iconClass} />;
    if (name === "present_choices" || name.includes("question") || name.includes("choice")) return <CircleHelp className={iconClass} />;
    if (name.includes("memory")) return <Brain className={iconClass} />;
    if (name.includes("connection")) return <GitBranch className={iconClass} />;
    if (name.startsWith("delete_")) return <Trash2 className={iconClass} />;
    if (name === "skill_search" || name === "anchor_card_search" || name.startsWith("get_") || name.startsWith("list_") || name.startsWith("search_") || name.startsWith("preflight_") || name.startsWith("read_")) {
        return <Search className={iconClass} />;
    }
    if (name.startsWith("create_") || name.startsWith("update_") || name.startsWith("upsert_") || name === "place_anchor_card" || name.startsWith("batch_") || name.includes("layout")) {
        return <Pencil className={iconClass} />;
    }
    return <Wrench className={iconClass} />;
}

/** 工具调用卡片：尝试顺序由 projectActivity 决定，画布单步撤销归口至本组件行内操作区。 */
export function CanvasToolCall({
    event,
    attempts,
    messageId,
    runToolEvents,
    history,
    onFocusNode,
    onMarkToolEventUndone,
    onCanvasUndone,
}: Props) {
    const [open, setOpen] = useState(false);
    const [undoPending, setUndoPending] = useState(false);
    const [localUndoneStepId, setLocalUndoneStepId] = useState<string | null>(null);
    const undoInFlightRef = useRef(false);
    const app = App.useApp();
    const notify = app.message && typeof app.message.warning === "function" ? app.message : staticMessage;

    const stepIdentity = event.undo?.stepId || event.id;
    const isLocallyUndone = localUndoneStepId !== null && localUndoneStepId === stepIdentity;
    const effectiveEvent: CanvasAgentToolEvent = isLocallyUndone
        ? { ...event, undoStatus: "undone" }
        : event;

    if (effectiveEvent.name === "knowledge_search") {
        return <CanvasKnowledgeCitationRail event={effectiveEvent} />;
    }

    const view = canvasAgentToolCardView(effectiveEvent);
    const label = canvasToolLabel(effectiveEvent.name);
    const presentation = canvasAgentToolPresentation(effectiveEvent.name);
    const request = projectCanvasAgentToolRequest(effectiveEvent);
    const nodeId = effectiveEvent.nodeId || effectiveEvent.delivery?.draft?.nodeId || effectiveEvent.nodeIds?.[0] || attempts.find((item) => item.nodeId)?.nodeId;
    const generation = effectiveEvent.delivery?.generation?.status.toLowerCase();
    const completed = view.tone === "success" && effectiveEvent.outcome !== "draft_created" && effectiveEvent.outcome !== "submitted" && effectiveEvent.outcome !== "answered"
        && (!generation || ["succeeded", "success", "completed"].includes(generation));
    const rawResultLines = canvasAgentToolResultLines(effectiveEvent, view).filter(
        (line) => !line.includes("审批等待不是失败"),
    );
    const detailRows: ToolCallDetailRow[] = [
        ...request.details.map((detail) => ({ label: detail.label, value: detail.value, muted: true })),
        ...(request.hidden > 0 ? [{ label: "其余参数", value: `${request.hidden} 项已隐藏`, muted: true }] : []),
        ...rawResultLines.map((line, index) => {
            const sepIdx = line.indexOf("：");
            if (sepIdx > 0 && sepIdx <= 6) {
                return { label: line.slice(0, sepIdx), value: line.slice(sepIdx + 1).trim() };
            }
            return { label: index === 0 ? "结果" : "说明", value: line };
        }),
    ];
    if (!detailRows.length && presentation.description) {
        detailRows.push({ label: "说明", value: presentation.description, muted: true });
    }

    const isUndone = effectiveEvent.undoStatus === "undone";
    const undoTarget = isUndone ? null : agentCanvasUndoTarget(effectiveEvent);
    const isLatestUndoable = undoTarget ? isLatestUndoableStepInRun(undoTarget, runToolEvents) : false;

    const handleUndo = async () => {
        if (!undoTarget || !isLatestUndoable || undoInFlightRef.current) return;
        undoInFlightRef.current = true;
        setUndoPending(true);
        try {
            const result = await undoAgentCanvasStep(undoTarget.runId, {
                stepId: undoTarget.stepId,
                expectedSnapshotHash: undoTarget.expectedSnapshotHash,
            });
            if (!result.accepted) {
                notify.warning("当前步骤暂不可撤销");
                return;
            }
            setLocalUndoneStepId(undoTarget.stepId);
            onMarkToolEventUndone?.(messageId, undoTarget.stepId);
            if (onCanvasUndone) {
                await Promise.resolve(onCanvasUndone(result)).catch(() => undefined);
            } else if (hasRemoteUserDataSyncSession()) {
                const targetCanvasId = result.canvasId || undoTarget.canvasId;
                await applyRemoteAgentCanvasChange(targetCanvasId, {
                    canvasId: targetCanvasId,
                    projectId: targetCanvasId,
                    revision: result.revision,
                    source: "agent_undo",
                }).catch(() => undefined);
            }
            notify.success("已撤销此步画布修改");
        } catch (error) {
            const feedback = canvasUndoErrorMessage(error);
            if (feedback.level === "warning") notify.warning(feedback.text);
            else notify.error(feedback.text);
        } finally {
            undoInFlightRef.current = false;
            setUndoPending(false);
        }
    };

    const toolCallNode = (
        <ToolCall
            className={isUndone || undoTarget ? "min-w-0 flex-1" : undefined}
            icon={canvasToolIcon(effectiveEvent.name)}
            label={label}
            activeLabel={presentation.runningLabel}
            details={detailRows}
            running={view.tone === "running"}
            failed={view.tone === "error"}
            neutral={!completed}
            statusLabel={view.statusLabel}
            open={open}
            onOpenChange={setOpen}
        >
            {attempts.length > 1 && (
                <ol className="text-muted-foreground mt-2 space-y-1 border-s ps-2" aria-label="纠错尝试">
                    {attempts.map((attempt, index) => (
                        <li key={attempt.id}>第 {index + 1} 次 · {canvasToolLabel(attempt.name)} · {canvasAgentToolCardView(attempt).statusLabel}</li>
                    ))}
                </ol>
            )}
            {nodeId && <button type="button" className="mt-1 cursor-pointer underline-offset-2 hover:underline" onClick={() => onFocusNode(nodeId)}>定位节点</button>}
            {history && <CanvasInteractionHistory history={history} messageId={messageId} event={effectiveEvent} />}
        </ToolCall>
    );

    if (!isUndone && !undoTarget) {
        return toolCallNode;
    }

    return (
        <div className="flex w-full min-w-0 items-start gap-1.5" data-tool-undo-row={effectiveEvent.id}>
            {toolCallNode}
            {isUndone ? (
                <span
                    data-undo-status="undone"
                    className="text-muted-foreground bg-foreground/[0.05] mt-0.5 inline-flex h-5 shrink-0 select-none items-center gap-1 rounded-md px-1.5 text-[11px]"
                >
                    <RotateCcw className="size-3 opacity-60" aria-hidden="true" />
                    <span>已撤销</span>
                </span>
            ) : isLatestUndoable ? (
                <button
                    type="button"
                    disabled={undoPending}
                    aria-busy={undoPending || undefined}
                    onClick={() => void handleUndo()}
                    className="border-foreground/12 bg-foreground/[0.03] text-foreground/75 hover:border-foreground/25 hover:bg-foreground/[0.07] hover:text-foreground mt-0.5 inline-flex h-5 shrink-0 cursor-pointer items-center gap-1 rounded-md border px-1.5 text-[11px] font-medium transition disabled:cursor-not-allowed disabled:opacity-50"
                >
                    <RotateCcw className={undoPending ? "size-3 animate-spin" : "size-3"} aria-hidden="true" />
                    <span>{undoPending ? "撤销中..." : "撤销此步"}</span>
                </button>
            ) : (
                <span
                    data-undo-status="superseded"
                    title="同轮后续步骤已产生新画布修改，仅最新一步支持直接撤销"
                    className="text-muted-foreground/70 mt-0.5 inline-flex h-5 shrink-0 select-none items-center rounded-md px-1 text-[11px]"
                >
                    已有后续步骤
                </span>
            )}
        </div>
    );
}
