import { createContext, useContext } from "react";
import type { CanvasAgentToolEvent } from "@/shared/types/canvas";

type CanvasAssistantApiContextValue = {
    projectId: string;
    conversationId: string;
    account?: string;
    selectedNodeCount: number;
    onFocusNode: (nodeId: string) => void;
    onFocusNodes: (nodeIds: string[]) => void;
    /** 运行中或存在阻塞等待时由组合根统一禁用重新生成。 */
    reloadDisabled: boolean;
    /** 有待回答表单/待审批/等待恢复时隐藏快捷建议，避免与唯一交互区竞争。 */
    hasPendingInteraction: boolean;
    history: import("./canvas-interaction-history").InteractionHistory;
    /** 读取同一次 Run（或消息）的全部工具事件，供单步 CAS 撤销判定最新有效画布变更。 */
    getRunToolEvents: (runId: string | undefined, messageId: string) => readonly CanvasAgentToolEvent[];
    /** 单步画布撤销成功后回写本地消息中的工具事件 undoStatus="undone"。 */
    onMarkToolEventUndone?: (messageId: string, stepId: string) => void;
};

export const CanvasAssistantApiContext = createContext<CanvasAssistantApiContextValue | null>(null);

export function useCanvasAssistantApiContext() {
    const value = useContext(CanvasAssistantApiContext);
    if (!value) throw new Error("CanvasAssistantApiContext 未挂载");
    return value;
}
