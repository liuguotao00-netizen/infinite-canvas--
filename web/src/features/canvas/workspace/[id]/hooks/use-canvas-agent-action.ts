import { useCallback } from "react";

import { buildCanvasAgentContext } from "../../agent/core/canvas-agent-context";
import type { CanvasAgentState } from "@/shared/types/canvas";
import type { CanvasPageState } from "./use-canvas-page-state";

type CanvasAgentContextDeps = Pick<CanvasPageState,
    | "currentProject"
    | "nodesRef"
    | "connectionsRef"
    | "selectedNodeIdsRef"
    | "agentEffectiveConfig"
    | "projectId"
>;

/** 画布 Agent 上下文构建：本地只提供上下文，所有工具执行统一经服务端授权与审计。 */
export function useCanvasAgentAction(page: CanvasAgentContextDeps) {
    const { currentProject, nodesRef, connectionsRef, selectedNodeIdsRef, agentEffectiveConfig, projectId } = page;

    const getCanvasAgentContext = useCallback(
        (agentState: CanvasAgentState) =>
            buildCanvasAgentContext({
                projectId,
                projectTitle: currentProject?.title || "未命名画布",
                nodes: nodesRef.current,
                connections: connectionsRef.current,
                selectedNodeIds: selectedNodeIdsRef.current,
                config: agentEffectiveConfig,
                agentState,
            }),
        [agentEffectiveConfig, currentProject?.title, projectId],
    );

    return { getCanvasAgentContext };
}

export type CanvasAgentActionModel = ReturnType<typeof useCanvasAgentAction>;
