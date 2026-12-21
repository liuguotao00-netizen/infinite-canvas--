"use client";

import { useCallback, useEffect } from "react";

import { layoutCanvasAuto } from "@/features/canvas/lib/canvas-layout";
import { imageWheelSize } from "@/features/canvas/lib/canvas-image-wheel-resize";
import { canvasWheelBelongsToViewport } from "@/features/canvas/lib/canvas-wheel-intent";

import { CanvasNodeType, type CanvasNodeData, type Position } from "@/shared/types/canvas";
import { canvasTaskMediaURL } from "../../canvas-generation-task-sync";
import { fitCanvasMediaNode, isHiddenBatchChild } from "../../utils/canvas-node-helpers";
import { findContainingGroupId } from "../../utils/canvas-group";
import { isCanvasImageNodeType } from "../../utils/canvas-panorama";
import type { CanvasPageState } from "./use-canvas-page-state";

type CanvasNodeLayoutDeps = Pick<CanvasPageState,
    | "message"
    | "containerRef"
    | "lastHistoryRef"
    | "focusAnimationRef"
    | "nodesRef"
    | "nodes"
    | "setNodes"
    | "setViewport"
    | "size"
    | "setSelectedNodeIds"
    | "setSelectedConnectionId"
    | "setContextMenu"
    | "connectionsRef"
    | "selectedNodeIdsRef"
    | "viewportRef"
    | "nodeTaskRunsRef"
>;

type CanvasNodeLayoutExtras = {
    toggleBatchExpanded: (nodeId: string) => void;
};

/** 节点尺寸调整、自动整理、自由缩放、滚轮缩放与聚焦动画。 */
export function useCanvasNodeLayoutActions(page: CanvasNodeLayoutDeps, extras: CanvasNodeLayoutExtras) {
    const { message, containerRef, lastHistoryRef, focusAnimationRef, nodesRef, setNodes, setViewport, size, setSelectedNodeIds, setSelectedConnectionId, setContextMenu, connectionsRef, selectedNodeIdsRef, viewportRef, nodeTaskRunsRef } = page;
    const { toggleBatchExpanded } = extras;

    const handleNodeResize = useCallback((nodeId: string, width: number, height: number, position?: Position, loadedNode?: CanvasNodeData) => {
        if (!loadedNode) {
            setNodes((prev) => prev.map((node) => (node.id === nodeId ? { ...node, width, height, position: position || node.position } : node)));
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
        const updates = new Map<CanvasNodeData[], CanvasNodeData[]>();
        setNodes((items) => {
            const cached = updates.get(items);
            if (cached) return cached;
            let changed = false;
            const next = items.map((item) => {
                if (item.id !== nodeId || item.metadata?.clientTaskId !== metadata.clientTaskId) return item;
                const updated = fitCanvasMediaNode(item, mediaSize);
                changed ||= updated !== item;
                return updated;
            });
            const result = changed ? next : items;
            updates.set(items, result);
            if (lastHistoryRef.current?.nodes === items) lastHistoryRef.current.nodes = result;
            return result;
        });
    }, []);

    const autoArrangeCanvasNodes = useCallback(() => {
        const currentNodes = nodesRef.current;
        const selectedIds = selectedNodeIdsRef.current;
        const hasSelection = selectedIds.size > 0;
        const candidates = currentNodes.filter((node) => {
            if (node.type === CanvasNodeType.Group || isHiddenBatchChild(node, currentNodes)) return false;
            if (hasSelection) return selectedIds.has(node.id);
            return !findContainingGroupId(node, currentNodes);
        });
        if (candidates.length < 2) {
            message.info(hasSelection ? "请至少选中两个可整理节点" : "画布上至少需要两个可整理节点");
            return;
        }
        const candidateIds = new Set(candidates.map((node) => node.id));
        const obstacles = currentNodes.filter((node) => !candidateIds.has(node.id) && !isHiddenBatchChild(node, currentNodes));
        const positions = layoutCanvasAuto(candidates, connectionsRef.current, obstacles);
        setNodes(currentNodes.map((node) => (positions.has(node.id) ? { ...node, position: positions.get(node.id)! } : node)));
        message.success(hasSelection ? "已整理选中节点" : "已自动整理画布节点");
    }, [message]);

    const toggleNodeFreeResize = useCallback((nodeId: string) => {
        setNodes((prev) =>
            prev.map((node) => {
                if (node.id !== nodeId) return node;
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
            if (!(event.ctrlKey || event.metaKey)) return;
            const target = event.target instanceof Element ? event.target : null;
            if (!canvasWheelBelongsToViewport(target, container)) return;
            if (target?.closest("input,textarea,select,[contenteditable='true'],[data-canvas-wheel-intent]")) return;
            const selected = selectedNodeIdsRef.current;
            if (selected.size !== 1) return;
            const nodeId = selected.values().next().value as string;
            const node = nodesRef.current.find((item) => item.id === nodeId);
            if (!node || node.type !== CanvasNodeType.Image || node.metadata?.freeResize) return;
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
            const node = nodesRef.current.find((item) => item.id === nodeId);
            if (!node) return;
            const rootId = node.metadata?.batchRootId;
            if (rootId && !nodesRef.current.find((item) => item.id === rootId)?.metadata?.imageBatchExpanded) {
                toggleBatchExpanded(rootId);
            }
            const worldX = node.position.x + node.width / 2;
            const worldY = node.position.y + node.height / 2;
            const k = Math.min(Math.max(Math.min((size.width * 0.6) / node.width, (size.height * 0.6) / node.height), 0.05), 1);
            const target = { x: size.width / 2 - worldX * k, y: size.height / 2 - worldY * k, k };
            setSelectedNodeIds(new Set([node.id]));
            setSelectedConnectionId(null);
            setContextMenu(null);
            if (focusAnimationRef.current) cancelAnimationFrame(focusAnimationRef.current);
            const start = { ...viewportRef.current };
            const duration = 450;
            let startTime: number | null = null;
            const step = (now: number) => {
                if (!startTime) startTime = now;
                const progress = Math.min(1, (now - startTime) / duration);
                const eased = 1 - Math.pow(1 - progress, 3);
                const next = { x: start.x + (target.x - start.x) * eased, y: start.y + (target.y - start.y) * eased, k: start.k + (target.k - start.k) * eased };
                viewportRef.current = next;
                setViewport(next);
                focusAnimationRef.current = progress < 1 ? requestAnimationFrame(step) : null;
            };
            focusAnimationRef.current = requestAnimationFrame(step);
        },
        [size.height, size.width, toggleBatchExpanded],
    );

    useEffect(() => () => {
        if (focusAnimationRef.current) cancelAnimationFrame(focusAnimationRef.current);
    }, []);

    return {
        handleNodeResize,
        autoArrangeCanvasNodes,
        toggleNodeFreeResize,
        focusNode,
    };
}

export type CanvasNodeLayoutModel = ReturnType<typeof useCanvasNodeLayoutActions>;
