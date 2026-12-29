import { useCallback, useEffect } from "react";

import { alignCanvasNodes, layoutCanvasAuto, layoutCanvasFlow, layoutCanvasNodes, spreadCanvasNodes, type CanvasAlignmentMode, type CanvasLayoutMode } from "@/features/canvas/lib/canvas-layout";
import { imageWheelSize } from "@/features/canvas/lib/canvas-image-wheel-resize";
import { canvasWheelBelongsToViewport } from "@/features/canvas/viewport/browser";
import { runWithCanvasChangeOrigin } from "@/features/canvas/services/canvas-change-context";
import { useCanvasOverlayLayout } from "../../components/use-canvas-overlay-layout";

import { CanvasNodeType, type CanvasNodeData, type Position } from "@/shared/types/canvas";
import { canvasTaskMediaURL } from "../../canvas-generation-task-sync";
import { fitCanvasMediaNode } from "../../utils/canvas-node-helpers";
import { getCanvasHiddenNodeIds, isNodeInsideAnyGroup, toggleGroupCollapsedNodes } from "../../utils/canvas-group";
import { isCanvasImageNodeType } from "../../utils/canvas-panorama";
import { pulseCanvasAgentFocusNodes } from "../../shared/canvas-agent-hover-highlight";
import type { CanvasPageState } from "./use-canvas-page-state";
import type { ViewportController } from "@/features/canvas/viewport/controller";
import { guardZoom } from "@/features/canvas/viewport/browser";

type CanvasNodeLayoutDeps = Pick<CanvasPageState,
    | "message"
    | "containerRef"
    | "nodesRef"
    | "nodes"
    | "setNodes"
    | "setSelectedNodeIds"
    | "setSelectedConnectionId"
    | "setContextMenu"
    | "connectionsRef"
    | "selectedNodeIdsRef"
    | "nodeTaskRunsRef"
>;

type CanvasNodeLayoutExtras = {
    controller: ViewportController;
    toggleBatchExpanded: (nodeId: string) => void;
};

/** 节点尺寸调整、自动整理、自由缩放、滚轮缩放与聚焦动画。 */
export function useCanvasNodeLayoutActions(page: CanvasNodeLayoutDeps, extras: CanvasNodeLayoutExtras) {
    const { message, containerRef, nodesRef, setNodes, setSelectedNodeIds, setSelectedConnectionId, setContextMenu, connectionsRef, selectedNodeIdsRef, nodeTaskRunsRef } = page;
    const { toggleBatchExpanded } = extras;
    const overlayBounds = useCanvasOverlayLayout(containerRef);
    const transitionViewportTo = extras.controller.transition;

    const handleNodeResize = useCallback((nodeId: string, width: number, height: number, position?: Position, loadedNode?: CanvasNodeData) => {
        if (!loadedNode) {
            setNodes((prev) => prev.map((node) => (node.id === nodeId && !node.metadata?.locked ? { ...node, width, height, position: position || node.position } : node)));
            return;
        }
        const metadata = loadedNode.metadata;
        if (!width || !height || !metadata?.clientTaskId || !metadata.content || metadata.isBatchRoot || metadata.batchRootId) return;
        if (loadedNode.type !== CanvasNodeType.Image && loadedNode.type !== CanvasNodeType.Video) return;
        const mediaSize = { content: metadata.content, width, height };
        const run = nodeTaskRunsRef.current.get(`${nodeId}:${metadata.clientTaskId}`);
        if (run) {
            run.mediaSize = mediaSize;
            if (run.task && canvasTaskMediaURL(run.task) === mediaSize.content) run.task = { ...run.task, mediaSize };
        }

        if (fitCanvasMediaNode(loadedNode, mediaSize) === loadedNode) return;
        runWithCanvasChangeOrigin({ kind: "task" }, () => {
            setNodes((items) => {
                let changed = false;
                const next = items.map((item) => {
                    if (item.metadata?.locked || item.id !== nodeId || item.metadata?.clientTaskId !== metadata.clientTaskId) return item;
                    const updated = fitCanvasMediaNode(item, mediaSize);
                    changed ||= updated !== item;
                    return updated;
                });
                return changed ? next : items;
            });
        });
    }, []);

    const autoArrangeCanvasNodes = useCallback(() => {
        const currentNodes = nodesRef.current;
        const selectedIds = selectedNodeIdsRef.current;
        const hasSelection = selectedIds.size > 0;
        const hiddenIds = getCanvasHiddenNodeIds(currentNodes);
        const candidates = currentNodes.filter((node) => {
            if (node.metadata?.locked || hiddenIds.has(node.id)) return false;
            if (hasSelection) return selectedIds.has(node.id);
            return !isNodeInsideAnyGroup(node, currentNodes);
        });
        if (candidates.length < 2) {
            message.info(hasSelection ? "请至少选中两个可整理节点" : "画布上至少需要两个可整理节点");
            return;
        }
        const candidateIds = new Set(candidates.map((node) => node.id));
        const obstacles = currentNodes.filter((node) => !candidateIds.has(node.id) && !hiddenIds.has(node.id));
        const positions = layoutCanvasAuto(candidates, connectionsRef.current, obstacles);
        if (!positions.size) {
            message.info(hasSelection ? "请至少选中两个可整理节点" : "画布上至少需要两个可整理节点");
            return;
        }
        setNodes((prev) => prev.map((node) => (!node.metadata?.locked && positions.has(node.id) ? { ...node, position: positions.get(node.id)! } : node)));
        message.success(hasSelection ? "已整理选中节点" : "已自动整理画布节点");
    }, [message]);

    const selectedMovableNodes = useCallback(() => {
        const currentNodes = nodesRef.current;
        const selectedIds = selectedNodeIdsRef.current;
        const hiddenIds = getCanvasHiddenNodeIds(currentNodes);
        return currentNodes.filter((node) => selectedIds.has(node.id) && !node.metadata?.locked && node.type !== CanvasNodeType.Group && !hiddenIds.has(node.id));
    }, []);

    const applyNodePositions = useCallback((positions: Map<string, Position>) => {
        if (!positions.size) return;
        runWithCanvasChangeOrigin({ kind: "local-structure", entry: "other" }, () => {
            setNodes((prev) => prev.map((node) => (!node.metadata?.locked && positions.has(node.id) ? { ...node, position: positions.get(node.id)! } : node)));
        });
    }, []);

    const alignSelectedNodes = useCallback((mode: CanvasAlignmentMode) => {
        const selected = selectedMovableNodes();
        if (selected.length < 2 || ((mode === "distributeX" || mode === "distributeY") && selected.length < 3)) {
            message.info(mode === "distributeX" || mode === "distributeY" ? "请至少选中三个可分布节点" : "请至少选中两个可对齐节点");
            return;
        }
        const positions = alignCanvasNodes(selected, mode);
        applyNodePositions(positions);
        message.success(mode === "distributeX" || mode === "distributeY" ? "已等距分布选中节点" : "已对齐选中节点");
    }, [message, selectedMovableNodes, applyNodePositions]);

    const spreadSelectedNodes = useCallback(() => {
        const selected = selectedMovableNodes();
        if (selected.length < 2) {
            message.info("请至少选中两个可整理节点");
            return;
        }
        const positions = spreadCanvasNodes(selected);
        if (!positions.size) return;
        applyNodePositions(positions);
        message.success("已扩大选中节点间距");
    }, [message, selectedMovableNodes, applyNodePositions]);

    const arrangeSelectedNodes = useCallback((mode: CanvasLayoutMode | "flow") => {
        if (mode === "flow") {
            const currentNodes = nodesRef.current;
            const selectedIds = selectedNodeIdsRef.current;
            const hiddenIds = getCanvasHiddenNodeIds(currentNodes);
            const selected = currentNodes.filter((node) => selectedIds.has(node.id) && !node.metadata?.locked && !hiddenIds.has(node.id));
            if (selected.length < 2) {
                message.info("请至少选中两个可整理节点");
                return;
            }
            const candidateIds = new Set(selected.map((node) => node.id));
            const obstacles = currentNodes.filter((node) => !candidateIds.has(node.id) && !hiddenIds.has(node.id));
            const positions = layoutCanvasFlow(selected, connectionsRef.current, obstacles);
            if (!positions.size) {
                message.info("请至少选中两个可整理节点");
                return;
            }
            applyNodePositions(positions);
            message.success("已按连线整理选中节点");
            return;
        }
        const selected = selectedMovableNodes();
        if (selected.length < 2) {
            message.info("请至少选中两个可整理节点");
            return;
        }
        const positions = layoutCanvasNodes(selected, mode);
        applyNodePositions(positions);
        message.success("已整理选中节点");
    }, [message, selectedMovableNodes, applyNodePositions]);

    const toggleNodeFreeResize = useCallback((nodeId: string) => {
        setNodes((prev) =>
            prev.map((node) => {
                if (node.metadata?.locked || node.id !== nodeId) return node;
                const freeResize = !node.metadata?.freeResize;
                if (freeResize || !isCanvasImageNodeType(node.type)) return { ...node, metadata: { ...node.metadata, freeResize } };
                const ratio = (node.metadata?.naturalWidth || node.width) / (node.metadata?.naturalHeight || node.height || 1);
                const height = node.width / ratio;
                return { ...node, height, position: { x: node.position.x, y: node.position.y + node.height / 2 - height / 2 }, metadata: { ...node.metadata, freeResize } };
            }),
        );
    }, []);

    useEffect(() => {
        const container = containerRef.current;
        if (!container) return;
        const onWheel = (event: WheelEvent) => {
            if (guardZoom(event) || !(event.ctrlKey || event.metaKey)) return;
            const target = event.target instanceof Element ? event.target : null;
            if (!canvasWheelBelongsToViewport(target, container)) return;
            if (target?.closest("input,textarea,select,[contenteditable='true'],[data-canvas-wheel-intent]")) return;
            const selected = selectedNodeIdsRef.current;
            if (selected.size !== 1) return;
            const nodeId = selected.values().next().value as string;
            const node = nodesRef.current.find((item) => item.id === nodeId);
            if (extras.controller.interaction.current || !node || node.metadata?.locked || node.type !== CanvasNodeType.Image || node.metadata?.freeResize) return;
            event.preventDefault();
            event.stopPropagation();
            event.stopImmediatePropagation();
            const next = imageWheelSize(node, event.deltaY);
            handleNodeResize(node.id, next.width, next.height, next.position, node);
        };
        document.addEventListener("wheel", onWheel, { capture: true, passive: false });
        return () => document.removeEventListener("wheel", onWheel, true);
    }, [handleNodeResize]);

    const focusNode = useCallback(
        (nodeId: string) => {
            const currentNodes = nodesRef.current;
            const node = currentNodes.find((item) => item.id === nodeId);
            if (!node) return;
            const rootId = node.metadata?.batchRootId;
            const batchRoot = rootId ? currentNodes.find((item) => item.id === rootId) : undefined;
            const groupIdsToExpand = new Set<string>();
            if (node.type !== CanvasNodeType.Group && node.metadata?.groupId) groupIdsToExpand.add(node.metadata.groupId);
            if (batchRoot && batchRoot.type !== CanvasNodeType.Group && batchRoot.metadata?.groupId) {
                groupIdsToExpand.add(batchRoot.metadata.groupId);
            }
            const collapsedGroupIds = [...groupIdsToExpand].filter((groupId) => {
                const group = currentNodes.find((item) => item.id === groupId && item.type === CanvasNodeType.Group);
                return Boolean(group?.metadata?.collapsed && !group.metadata?.locked);
            });
            if (collapsedGroupIds.length > 0) {
                runWithCanvasChangeOrigin({ kind: "local-structure", entry: "other" }, () => {
                    setNodes((prev) => collapsedGroupIds.reduce((acc, groupId) => toggleGroupCollapsedNodes(acc, groupId), prev));
                });
            }
            if (rootId && !batchRoot?.metadata?.imageBatchExpanded) {
                toggleBatchExpanded(rootId);
            }
            const areaWidth = Math.max(160, overlayBounds.right - overlayBounds.left);
            const areaHeight = Math.max(160, overlayBounds.bottom - overlayBounds.top);
            const centerX = overlayBounds.left + areaWidth / 2;
            const centerY = overlayBounds.top + areaHeight / 2;
            const worldX = node.position.x + node.width / 2;
            const worldY = node.position.y + node.height / 2;
            const k = Math.min(Math.max(Math.min((areaWidth * 0.6) / node.width, (areaHeight * 0.6) / node.height), 0.05), 1);
            const target = { x: centerX - worldX * k, y: centerY - worldY * k, k };
            setSelectedNodeIds(new Set([node.id]));
            setSelectedConnectionId(null);
            setContextMenu(null);
            transitionViewportTo(target);
            pulseCanvasAgentFocusNodes([node.id]);
        },
        [overlayBounds.bottom, overlayBounds.left, overlayBounds.right, overlayBounds.top, toggleBatchExpanded, transitionViewportTo],
    );

    const focusNodes = useCallback(
        (nodeIds: string[]) => {
            const uniqueIds = Array.from(new Set(nodeIds.filter(Boolean)));
            if (!uniqueIds.length) return;
            if (uniqueIds.length === 1) {
                focusNode(uniqueIds[0]!);
                return;
            }
            const currentNodes = nodesRef.current;
            const targets = uniqueIds
                .map((id) => currentNodes.find((item) => item.id === id))
                .filter((item): item is CanvasNodeData => Boolean(item));
            if (!targets.length) return;
            const groupIdsToExpand = new Set<string>();
            for (const node of targets) {
                if (node.type !== CanvasNodeType.Group && node.metadata?.groupId) groupIdsToExpand.add(node.metadata.groupId);
                const rootId = node.metadata?.batchRootId;
                const batchRoot = rootId ? currentNodes.find((item) => item.id === rootId) : undefined;
                if (batchRoot && batchRoot.type !== CanvasNodeType.Group && batchRoot.metadata?.groupId) {
                    groupIdsToExpand.add(batchRoot.metadata.groupId);
                }
                if (rootId && !batchRoot?.metadata?.imageBatchExpanded) {
                    toggleBatchExpanded(rootId);
                }
            }
            const collapsedGroupIds = [...groupIdsToExpand].filter((groupId) => {
                const group = currentNodes.find((item) => item.id === groupId && item.type === CanvasNodeType.Group);
                return Boolean(group?.metadata?.collapsed && !group.metadata?.locked);
            });
            if (collapsedGroupIds.length > 0) {
                runWithCanvasChangeOrigin({ kind: "local-structure", entry: "other" }, () => {
                    setNodes((prev) => collapsedGroupIds.reduce((acc, groupId) => toggleGroupCollapsedNodes(acc, groupId), prev));
                });
            }
            let minX = Infinity;
            let minY = Infinity;
            let maxX = -Infinity;
            let maxY = -Infinity;
            for (const node of targets) {
                minX = Math.min(minX, node.position.x);
                minY = Math.min(minY, node.position.y);
                maxX = Math.max(maxX, node.position.x + node.width);
                maxY = Math.max(maxY, node.position.y + node.height);
            }
            const boundsWidth = Math.max(120, maxX - minX);
            const boundsHeight = Math.max(120, maxY - minY);
            const areaWidth = Math.max(160, overlayBounds.right - overlayBounds.left);
            const areaHeight = Math.max(160, overlayBounds.bottom - overlayBounds.top);
            const centerX = overlayBounds.left + areaWidth / 2;
            const centerY = overlayBounds.top + areaHeight / 2;
            const worldX = minX + boundsWidth / 2;
            const worldY = minY + boundsHeight / 2;
            const k = Math.min(Math.max(Math.min((areaWidth * 0.72) / boundsWidth, (areaHeight * 0.72) / boundsHeight), 0.05), 1);
            const target = { x: centerX - worldX * k, y: centerY - worldY * k, k };
            setSelectedNodeIds(new Set(targets.map((node) => node.id)));
            setSelectedConnectionId(null);
            setContextMenu(null);
            transitionViewportTo(target);
            pulseCanvasAgentFocusNodes(targets.map((node) => node.id));
        },
        [focusNode, overlayBounds.bottom, overlayBounds.left, overlayBounds.right, overlayBounds.top, toggleBatchExpanded, transitionViewportTo],
    );

    return {
        handleNodeResize,
        autoArrangeCanvasNodes,
        alignSelectedNodes,
        spreadSelectedNodes,
        arrangeSelectedNodes,
        toggleNodeFreeResize,
        focusNode,
        focusNodes,
    };
}

export type CanvasNodeLayoutModel = ReturnType<typeof useCanvasNodeLayoutActions>;
