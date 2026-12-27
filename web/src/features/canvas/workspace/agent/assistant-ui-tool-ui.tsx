import { useAuiState, type ToolCallMessagePartProps } from "@assistant-ui/react";
import { isCanvasAssistantToolArtifact } from "./assistant-ui-adapter";
import { useCanvasAssistantApiContext } from "./assistant-ui-context";
import { CanvasToolCall } from "./canvas-tool-call";

/** Runtime 仅绑定消息与工具事实，首次审批始终由 CanvasInteractionCard 处理。 */
export function CanvasToolUI({ artifact }: ToolCallMessagePartProps) {
    const { onFocusNode, history } = useCanvasAssistantApiContext();
    const messageId = useAuiState((state) => state.message.id);
    if (!isCanvasAssistantToolArtifact(artifact)) return null;
    const { event, attempts } = artifact;
    return <CanvasToolCall key={`${artifact.runId ?? ""}:${messageId}:${event.id}`} event={event} attempts={attempts} messageId={messageId} history={history} onFocusNode={onFocusNode} />;
}
