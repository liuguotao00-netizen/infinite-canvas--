import { useCallback, useRef, useSyncExternalStore } from "react";

import { selectCanvasProject, useCanvasStore } from "@/features/canvas";
import type { CanvasNodeData } from "@/shared/types/canvas";

type CanvasSelectableNodeSummary = {
    id: string;
    type: string;
    title: string;
    /** 标记节点是否已关联素材且处于完成态，避免生成进度或中间状态更新触发审批/表单重渲染。 */
    assetSelectable: boolean;
};

const EMPTY_SELECTABLE_NODES: readonly CanvasSelectableNodeSummary[] = [];

function isAssetSelectable(node: CanvasNodeData): boolean {
    return Boolean(node.metadata?.assetId && node.metadata.status === "success");
}

function sameSelectableNodes(
    prev: readonly CanvasSelectableNodeSummary[],
    nodes: readonly CanvasNodeData[] | undefined,
): boolean {
    const list = nodes || [];
    if (prev.length !== list.length) return false;
    for (let i = 0; i < list.length; i += 1) {
        const cached = prev[i]!;
        const node = list[i]!;
        if (
            cached.id !== node.id ||
            cached.type !== String(node.type || "") ||
            cached.title !== (node.title || "") ||
            cached.assetSelectable !== isAssetSelectable(node)
        ) {
            return false;
        }
    }
    return true;
}

/**
 * 审批卡片与结构化表单共用的稳定画布节点摘要订阅：
 * 仅追踪 UI 实际消费的 `id` / `type` / `title` / `assetSelectable`；
 * 拖动节点坐标、缩放尺寸、更新生成进度或修改正文内容时保持完全相同的数组引用，实现 0 次重渲染。
 */
export function useStableCanvasSelectableNodes(projectId: string): readonly CanvasSelectableNodeSummary[] {
    const cacheRef = useRef<{ projectId: string; list: readonly CanvasSelectableNodeSummary[] }>({
        projectId: "",
        list: EMPTY_SELECTABLE_NODES,
    });

    const subscribe = useCallback((listener: () => void) => useCanvasStore.subscribe(listener), []);

    const getSnapshot = useCallback(() => {
        if (!projectId) return EMPTY_SELECTABLE_NODES;
        const nodes = selectCanvasProject(useCanvasStore.getState(), projectId)?.nodes;
        if (cacheRef.current.projectId === projectId && sameSelectableNodes(cacheRef.current.list, nodes)) {
            return cacheRef.current.list;
        }
        if (!nodes?.length) {
            cacheRef.current = { projectId, list: EMPTY_SELECTABLE_NODES };
            return EMPTY_SELECTABLE_NODES;
        }
        const next: CanvasSelectableNodeSummary[] = nodes.map((node) => ({
            id: node.id,
            type: String(node.type || ""),
            title: node.title || "",
            assetSelectable: isAssetSelectable(node),
        }));
        cacheRef.current = { projectId, list: next };
        return next;
    }, [projectId]);

    return useSyncExternalStore(subscribe, getSnapshot, () => EMPTY_SELECTABLE_NODES);
}
