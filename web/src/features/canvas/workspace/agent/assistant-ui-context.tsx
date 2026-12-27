import { createContext, useContext } from "react";

type CanvasAssistantApiContextValue = {
    projectId: string;
    conversationId: string;
    account?: string;
    onFocusNode: (nodeId: string) => void;
    /** 运行中或存在阻塞等待时由组合根统一禁用重新生成。 */
    reloadDisabled: boolean;
    /** 有待回答表单/待审批/等待恢复时隐藏快捷建议，避免与唯一交互区竞争。 */
    hasPendingInteraction: boolean;
    history: import("./canvas-interaction-history").InteractionHistory;
};

export const CanvasAssistantApiContext = createContext<CanvasAssistantApiContextValue | null>(null);

export function useCanvasAssistantApiContext() {
    const value = useContext(CanvasAssistantApiContext);
    if (!value) throw new Error("CanvasAssistantApiContext 未挂载");
    return value;
}
