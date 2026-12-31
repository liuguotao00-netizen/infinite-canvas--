import { useCallback, useState, type Dispatch, type MutableRefObject, type SetStateAction } from "react";

import { runWithCanvasChangeOrigin } from "@/features/canvas/services/canvas-change-context";
import { getCanvasHiddenNodeIds } from "@/features/canvas/lib/canvas-selection";
import {
    createStackFromSelectionNodes,
    findOwnerStack,
    isStackGroupNode,
    setStackCoverMember,
    takeNodeFromStack,
    unstackNodes,
} from "@/features/canvas/lib/canvas-stack";
import type { CanvasConnection, CanvasNodeData, Position } from "@/shared/types/canvas";

type CanvasStackActionsParams = {
    nodesRef: MutableRefObject<CanvasNodeData[]>;
    connectionsRef: MutableRefObject<CanvasConnection[]>;
    selectedNodeIdsRef: MutableRefObject<Set<string>>;
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    setSelectedNodeIds: Dispatch<SetStateAction<Set<string>>>;
    setSelectedConnectionId: Dispatch<SetStateAction<string | null>>;
    setHoveredNodeId: Dispatch<SetStateAction<string | null>>;
    setToolbarNodeId: Dispatch<SetStateAction<string | null>>;
    setDialogNodeId: Dispatch<SetStateAction<string | null>>;
    onNotify?: (kind: "success" | "warning" | "info", text: string) => void;
};

function createStackNodeId(): string {
    return typeof crypto !== "undefined" && typeof crypto.randomUUID === "function"
        ? `stack-${crypto.randomUUID()}`
        : `stack-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
}

/**
 * 堆叠（Stack）独立 L2 用例编排 Hook：
 * 统一封装建叠、取消堆叠、拖入追加、移出单卡、设封面与全屏聚焦展开态，
 * 避免撑爆通用 use-canvas-node-actions.ts，所有状态变更均经 L1 纯函数 + local-structure 历史标记提交。
 */
export function useCanvasStackActions({
    nodesRef,
    connectionsRef,
    selectedNodeIdsRef,
    setNodes,
    setSelectedNodeIds,
    setSelectedConnectionId,
    setHoveredNodeId,
    setToolbarNodeId,
    setDialogNodeId,
    onNotify,
}: CanvasStackActionsParams) {
    const [activeStackFocusId, setActiveStackFocusId] = useState<string | null>(null);

    const pruneHiddenUiState = useCallback(
        (nextNodes: CanvasNodeData[]) => {
            const hiddenIds = getCanvasHiddenNodeIds(nextNodes);
            setHoveredNodeId((cur) => (cur && hiddenIds.has(cur) ? null : cur));
            setToolbarNodeId((cur) => (cur && hiddenIds.has(cur) ? null : cur));
            setDialogNodeId((cur) => (cur && hiddenIds.has(cur) ? null : cur));
            setSelectedConnectionId((cur) => {
                if (!cur) return cur;
                const conn = connectionsRef.current.find((c) => c.id === cur);
                if (!conn) return cur;
                return hiddenIds.has(conn.fromNodeId) || hiddenIds.has(conn.toNodeId) ? null : cur;
            });
        },
        [connectionsRef, setDialogNodeId, setHoveredNodeId, setSelectedConnectionId, setToolbarNodeId],
    );

    const createStackFromSelection = useCallback(
        (nodeIds?: string[]) => {
            const ids = new Set(nodeIds ?? Array.from(selectedNodeIdsRef.current));
            const res = createStackFromSelectionNodes(nodesRef.current, ids, createStackNodeId);
            if (!res.ok) {
                onNotify?.("warning", res.reason);
                return null;
            }
            runWithCanvasChangeOrigin({ kind: "local-structure", entry: "other" }, () => {
                nodesRef.current = res.nodes;
                setNodes(res.nodes);
            });
            const nextSel = new Set([res.stackId]);
            selectedNodeIdsRef.current = nextSel;
            setSelectedNodeIds(nextSel);
            pruneHiddenUiState(res.nodes);
            onNotify?.("success", `已将 ${res.memberCount} 个节点堆叠，双击可展开查看`);
            return res.stackId;
        },
        [nodesRef, onNotify, pruneHiddenUiState, selectedNodeIdsRef, setNodes, setSelectedNodeIds],
    );

    const unstackGroup = useCallback(
        (stackId: string) => {
            const { nodes: nextNodes, releasedIds } = unstackNodes(nodesRef.current, stackId);
            if (!releasedIds.length) return;
            runWithCanvasChangeOrigin({ kind: "local-structure", entry: "other" }, () => {
                nodesRef.current = nextNodes;
                setNodes(nextNodes);
            });
            const nextSel = new Set(releasedIds);
            selectedNodeIdsRef.current = nextSel;
            setSelectedNodeIds(nextSel);
            setActiveStackFocusId((cur) => (cur === stackId ? null : cur));
            onNotify?.("info", `已取消堆叠：${releasedIds.length} 个节点回到画布`);
        },
        [nodesRef, onNotify, selectedNodeIdsRef, setNodes, setSelectedNodeIds],
    );

    const takeMemberFromStack = useCallback(
        (stackId: string, memberId: string, dropWorldPos?: Position) => {
            const { nodes: nextNodes, dissolved, releasedIds } = takeNodeFromStack(
                nodesRef.current,
                stackId,
                memberId,
                dropWorldPos,
            );
            if (!releasedIds.length) return;
            runWithCanvasChangeOrigin({ kind: "local-structure", entry: "other" }, () => {
                nodesRef.current = nextNodes;
                setNodes(nextNodes);
            });
            if (dissolved) {
                setActiveStackFocusId((cur) => (cur === stackId ? null : cur));
                onNotify?.("info", "已移出；叠内仅剩 1 个节点，堆叠已自动解散");
            } else {
                onNotify?.("info", "已移出堆叠");
            }
        },
        [nodesRef, onNotify, setNodes],
    );

    const promoteStackCover = useCallback(
        (stackId: string, memberId: string) => {
            const nextNodes = setStackCoverMember(nodesRef.current, stackId, memberId);
            runWithCanvasChangeOrigin({ kind: "local-structure", entry: "other" }, () => {
                nodesRef.current = nextNodes;
                setNodes(nextNodes);
            });
            onNotify?.("success", "已设为堆叠封面");
        },
        [nodesRef, onNotify, setNodes],
    );

    const openStackFocus = useCallback(
        (stackId: string) => {
            const target = nodesRef.current.find((n) => n.id === stackId && isStackGroupNode(n));
            if (!target) return;
            setActiveStackFocusId(target.id);
        },
        [nodesRef],
    );

    const closeStackFocus = useCallback(() => {
        setActiveStackFocusId(null);
    }, []);

    /** 定位目标节点：若节点藏在某个堆叠内，返回所属堆叠 ID 并自动展开聚焦视图。 */
    const resolveFocusTargetForNode = useCallback(
        (nodeId: string): { focusNodeId: string; ownerStackId: string | null } => {
            const owner = findOwnerStack(nodesRef.current, nodeId);
            if (!owner) return { focusNodeId: nodeId, ownerStackId: null };
            setActiveStackFocusId(owner.id);
            return { focusNodeId: owner.id, ownerStackId: owner.id };
        },
        [nodesRef],
    );

    return {
        activeStackFocusId,
        createStackFromSelection,
        unstackGroup,
        takeMemberFromStack,
        promoteStackCover,
        openStackFocus,
        closeStackFocus,
        resolveFocusTargetForNode,
    };
}

export type CanvasStackActionsModel = ReturnType<typeof useCanvasStackActions>;
