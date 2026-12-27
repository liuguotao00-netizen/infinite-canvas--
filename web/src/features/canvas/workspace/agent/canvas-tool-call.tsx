import { useState } from "react";
import {
    Brain,
    CircleHelp,
    Film,
    GitBranch,
    Image as ImageIcon,
    Pencil,
    Search,
    Trash2,
    Volume2,
    Wrench,
} from "lucide-react";
import { ToolCall } from "@/features/canvas/workspace/assistant-ui/elements/tool-call";
import { canvasAgentToolPresentation, hasCanvasAgentToolPresentation } from "@/shared/lib/agent-tool-meta";
import { canvasAgentToolCardView } from "@/features/canvas/lib/canvas-agent-tool-presentation";
import { canvasAgentToolResultLines, projectCanvasAgentToolRequest } from "@/features/canvas/lib/canvas-agent-tool-detail";
import type { CanvasAgentToolEvent } from "@/shared/types/canvas";
import { CanvasInteractionHistory, type InteractionHistory } from "./canvas-interaction-history";

type Props = {
    event: CanvasAgentToolEvent;
    attempts: readonly CanvasAgentToolEvent[];
    messageId: string;
    history?: InteractionHistory;
    onFocusNode: (nodeId: string) => void;
};

/** 折叠后的活动摘要也只能引用注册过的中文工具名。 */
export function canvasToolLabel(name: string) {
    return hasCanvasAgentToolPresentation(name) ? canvasAgentToolPresentation(name).title : "画布操作";
}

function canvasToolIcon(name: string) {
    const iconClass = "size-3.5 shrink-0";
    if (name === "generate_image" || name === "edit_image") return <ImageIcon className={iconClass} />;
    if (name === "generate_video") return <Film className={iconClass} />;
    if (name === "generate_audio") return <Volume2 className={iconClass} />;
    if (name === "present_choices" || name.includes("question") || name.includes("choice")) return <CircleHelp className={iconClass} />;
    if (name.includes("memory")) return <Brain className={iconClass} />;
    if (name.includes("connection")) return <GitBranch className={iconClass} />;
    if (name.startsWith("delete_")) return <Trash2 className={iconClass} />;
    if (name.startsWith("get_") || name.startsWith("list_") || name.startsWith("search_") || name.startsWith("preflight_") || name.startsWith("read_")) {
        return <Search className={iconClass} />;
    }
    if (name.startsWith("create_") || name.startsWith("update_") || name.startsWith("batch_") || name.includes("layout")) {
        return <Pencil className={iconClass} />;
    }
    return <Wrench className={iconClass} />;
}

/** API 和 Codex 共用业务投影；尝试顺序由 projectActivity 决定，这里不再分组或执行审批。 */
export function CanvasToolCall({ event, attempts, messageId, history, onFocusNode }: Props) {
    const [open, setOpen] = useState(false);
    const view = canvasAgentToolCardView(event);
    const label = canvasToolLabel(event.name);
    const presentation = canvasAgentToolPresentation(event.name);
    const request = projectCanvasAgentToolRequest(event);
    const nodeId = event.nodeId || event.delivery?.draft?.nodeId || event.nodeIds?.[0] || attempts.find((item) => item.nodeId)?.nodeId;
    const generation = event.delivery?.generation?.status.toLowerCase();
    const completed = view.tone === "success" && event.outcome !== "draft_created" && event.outcome !== "submitted" && event.outcome !== "answered"
        && (!generation || ["succeeded", "success", "completed"].includes(generation));
    const requestLines = [presentation.description, ...request.details.map((detail) => `${detail.label}：${detail.value}`)];
    if (request.hidden > 0) requestLines.push(`其余 ${request.hidden} 项参数已隐藏`);
    return (
        <ToolCall
            icon={canvasToolIcon(event.name)}
            label={label}
            activeLabel={presentation.runningLabel}
            query={request.query}
            request={requestLines.join("\n")}
            result={canvasAgentToolResultLines(event, view).join("\n")}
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
            {history && <CanvasInteractionHistory history={history} messageId={messageId} event={event} />}
        </ToolCall>
    );
}
