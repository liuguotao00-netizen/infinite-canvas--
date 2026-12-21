"use client";

import { useCallback, useEffect } from "react";

import { useUserStore } from "@/shared/stores/use-user-store";
import { collectImageStorageKeys } from "@/shared/media/image-storage";
import type { CanvasAudioTask } from "@/shared/api/audio";
import type { CanvasImageTask } from "@/shared/api/image";
import type { VideoResponse } from "@/shared/api/video";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    applyCanvasAudioTaskUpdate,
    applyCanvasImageTaskConnections,
    applyCanvasImageTaskUpdate,
    applyCanvasVideoTaskUpdate,
    applyGenerationTaskResultToNodes,
    buildGenerationConfig,
    shouldReportGenerationTaskPersistError,
} from "../../canvas-generation-task-sync";
import type { CanvasNodeTaskRun } from "../../canvas-generation-task-types";
import { fitCanvasMediaNode } from "../../utils/canvas-node-helpers";
import { isCanvasImageNodeType } from "../../utils/canvas-panorama";
import { NODE_STATUS_ERROR, NODE_STATUS_LOADING, type CanvasHistoryEntry } from "../canvas-page-shared";
import type { CanvasPageState } from "./use-canvas-page-state";

type CanvasHistoryDeps = Pick<CanvasPageState,
    | "message"
    | "historyRef"
    | "lastHistoryRef"
    | "historyCommitTimerRef"
    | "historyCleanupTimerRef"
    | "historyCleanupKeysRef"
    | "applyingHistoryRef"
    | "historyPausedRef"
    | "effectiveConfig"
    | "cleanupAssetImages"
    | "nodesRef"
    | "nodes"
    | "setNodes"
    | "connections"
    | "setConnections"
    | "size"
    | "setSelectedNodeIds"
    | "setSelectedConnectionId"
    | "setContextMenu"
    | "backgroundMode"
    | "setBackgroundMode"
    | "showImageInfo"
    | "setShowImageInfo"
    | "projectLoaded"
    | "previewNodeId"
    | "setPreviewNodeId"
    | "setHistoryState"
    | "setReferencePickerNodeId"
    | "connectionsRef"
    | "generationRuntime"
    | "nodeTaskRunsRef"
    | "projectId"
>;

/** 画布撤销/重做历史、历史节点清理与批量分组节点查询。 */
export function useCanvasHistory(page: CanvasHistoryDeps) {
    const { historyRef, lastHistoryRef, historyCommitTimerRef, historyCleanupTimerRef, historyCleanupKeysRef, applyingHistoryRef, historyPausedRef, effectiveConfig, cleanupAssetImages, nodesRef, nodes, setNodes, connections, setConnections, setSelectedNodeIds, setSelectedConnectionId, setContextMenu, backgroundMode, setBackgroundMode, showImageInfo, setShowImageInfo, projectLoaded, previewNodeId, setPreviewNodeId, setHistoryState, setReferencePickerNodeId, connectionsRef, generationRuntime, nodeTaskRunsRef, projectId } = page;

    const createHistoryEntry = useCallback(
        (): CanvasHistoryEntry => ({
            nodes: nodesRef.current,
            connections: connectionsRef.current,
            backgroundMode,
            showImageInfo,
        }),
        [backgroundMode, showImageInfo],
    );

    const cleanupCanvasFiles = useCallback(
        (extra?: unknown, storageKeys?: ReadonlyMap<string, string>) => {
            cleanupAssetImages({ extra, history: historyRef.current, lastHistory: lastHistoryRef.current, tasks: Array.from(nodeTaskRunsRef.current.values()) }, storageKeys);
        },
        [cleanupAssetImages],
    );

    const getBatchGroupNodes = useCallback((activeNode: CanvasNodeData | null) => {
        if (!activeNode) return [];
        const rootId = activeNode.metadata?.batchRootId || (activeNode.metadata?.isBatchRoot ? activeNode.id : null);
        if (!rootId) return [activeNode];
        return nodes.filter(
            (n) =>
                n.metadata?.batchRootId === rootId &&
                isCanvasImageNodeType(n.type) &&
                n.metadata?.content
        );
    }, [nodes]);

    useEffect(() => {
        if (!previewNodeId) return;
        const handlePreviewKeyDown = (event: KeyboardEvent) => {
            const pn = previewNodeId ? nodesRef.current.find((n) => n.id === previewNodeId) : null;
            if (!pn) return;
            const group = getBatchGroupNodes(pn);
            if (group.length <= 1) {
                if (event.key === "Escape") { event.preventDefault(); setPreviewNodeId(null); }
                return;
            }
            const idx = group.findIndex((n) => n.id === previewNodeId);
            if (event.key === "ArrowLeft") { event.preventDefault(); if (idx > 0) setPreviewNodeId(group[idx - 1].id); }
            else if (event.key === "ArrowRight") { event.preventDefault(); if (idx < group.length - 1) setPreviewNodeId(group[idx + 1].id); }
            else if (event.key === "Escape") { event.preventDefault(); setPreviewNodeId(null); }
        };
        window.addEventListener("keydown", handlePreviewKeyDown);
        return () => window.removeEventListener("keydown", handlePreviewKeyDown);
    }, [previewNodeId, getBatchGroupNodes]);

    useEffect(() => () => {
        const storageKeys = historyCleanupKeysRef.current;
        collectImageStorageKeys([historyRef.current, lastHistoryRef.current, Array.from(nodeTaskRunsRef.current.values())], new Set(), undefined, storageKeys).forEach((key) => storageKeys.set(key, key));
        historyCleanupKeysRef.current = new Map<string, string>();
        if (historyCleanupTimerRef.current) {
            clearTimeout(historyCleanupTimerRef.current);
            historyCleanupTimerRef.current = null;
        }
        const usedKeys = collectImageStorageKeys(nodesRef.current, new Set(), storageKeys);
        if (Array.from(storageKeys.values()).some((key) => !usedKeys.has(key))) cleanupAssetImages({ nodes: nodesRef.current }, storageKeys, (useUserStore.getState().user?.id ?? ""));
    }, [cleanupAssetImages]);

    useEffect(() => {
        if (!projectLoaded || applyingHistoryRef.current || historyPausedRef.current) return;
        const next = createHistoryEntry();
        const previous = lastHistoryRef.current;
        if (previous?.nodes === next.nodes && previous.connections === next.connections && previous.backgroundMode === next.backgroundMode && previous.showImageInfo === next.showImageInfo) return;

        if (historyCommitTimerRef.current) clearTimeout(historyCommitTimerRef.current);
        historyCommitTimerRef.current = setTimeout(() => {
            const current = createHistoryEntry();
            const last = lastHistoryRef.current;
            if (!last) return;
            const historyDropped = historyRef.current.past.length >= 10 || historyRef.current.future.length > 0;
            if (historyDropped) {
                const dropped = [...historyRef.current.past.slice(0, -9), ...historyRef.current.future];
                collectImageStorageKeys([dropped, Array.from(nodeTaskRunsRef.current.values())], new Set(), undefined, historyCleanupKeysRef.current).forEach((key) => historyCleanupKeysRef.current.set(key, key));
                const retainedNodes = [...current.nodes, ...last.nodes, ...historyRef.current.past.slice(-9).flatMap((entry) => entry.nodes)];
                const retainedRuns = new Set(retainedNodes.map((node) => `${node.id}:${node.metadata?.clientTaskId || ""}`));
                nodeTaskRunsRef.current.forEach((run, key) => {
                    if (key.includes(":") && !retainedRuns.has(key)) { delete run.task; delete run.mediaSize; nodeTaskRunsRef.current.delete(key); }
                });
            }
            historyRef.current.past = [...historyRef.current.past.slice(-9), last];
            historyRef.current.future = [];
            setHistoryState({ canUndo: true, canRedo: false });
            lastHistoryRef.current = current;
            historyCommitTimerRef.current = null;
            if (historyDropped) {
                if (historyCleanupTimerRef.current) clearTimeout(historyCleanupTimerRef.current);
                historyCleanupTimerRef.current = setTimeout(() => {
                    historyCleanupTimerRef.current = null;
                    const storageKeys = historyCleanupKeysRef.current;
                    historyCleanupKeysRef.current = new Map<string, string>();
                    cleanupCanvasFiles(undefined, storageKeys);
                }, 2000);
            }
        }, 180);

        return () => {
            if (historyCommitTimerRef.current) {
                clearTimeout(historyCommitTimerRef.current);
                historyCommitTimerRef.current = null;
            }
        };
    }, [backgroundMode, cleanupCanvasFiles, connections, createHistoryEntry, nodes, projectLoaded, showImageInfo]);

    const applyHistory = useCallback(async (entry: CanvasHistoryEntry) => {
        if (historyCommitTimerRef.current) {
            clearTimeout(historyCommitTimerRef.current);
            historyCommitTimerRef.current = null;
        }
        applyingHistoryRef.current = true;
        let restoredConnections = entry.connections;
        const pendingRestores: [CanvasNodeData, CanvasNodeTaskRun][] = [];
        let mediaSizeChanged = false;
        let restoredNodes = entry.nodes.map((node) => {
            const id = node.metadata?.clientTaskId;
            if (!id) {
                if (nodeTaskRunsRef.current.get(node.id)?.id) nodeTaskRunsRef.current.set(node.id, { id: "", controller: new AbortController() });
                return node;
            }
            const run: CanvasNodeTaskRun = nodeTaskRunsRef.current.get(`${node.id}:${id}`) || { id, controller: new AbortController(), backend: node.metadata?.taskBackend };
            nodeTaskRunsRef.current.set(node.id, run);
            nodeTaskRunsRef.current.set(`${node.id}:${id}`, run);
            if (run.backend || (run.task && !run.controller.signal.aborted && node.metadata?.status === NODE_STATUS_LOADING && !node.metadata.content)) pendingRestores.push([node, run]);
            const updated = fitCanvasMediaNode(node, run.mediaSize);
            mediaSizeChanged ||= updated !== node;
            return updated;
        });
        if (!mediaSizeChanged) restoredNodes = entry.nodes;
        for (const [node, run] of pendingRestores) {
            const id = node.metadata!.clientTaskId!;
            if (run.backend) restoredNodes = restoredNodes.map((item) => item.id === node.id ? { ...item, metadata: { ...item.metadata, taskBackend: run.backend } } : item);
            if (!run.task || run.controller.signal.aborted || node.metadata?.status !== NODE_STATUS_LOADING || node.metadata.content) continue;
            const startedAt = node.metadata.startedAt || Date.now();
            const size = { width: node.width, height: node.height };
            const restoreNodesRef = { current: restoredNodes };
            const restoreConnectionsRef = { current: restoredConnections };
            const syncRestoreConnections = (update: React.SetStateAction<typeof restoredConnections>) => {
                restoreConnectionsRef.current = typeof update === "function" ? update(restoreConnectionsRef.current) : update;
                restoredConnections = restoreConnectionsRef.current;
            };
            const fail = (error: unknown) => {
                if (!shouldReportGenerationTaskPersistError(error)) return;
                const errorDetails = error instanceof Error ? error.message : "生成结果保存失败";
                restoreNodesRef.current = restoreNodesRef.current.map((item) => item.id === node.id ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails } } : item);
                restoredNodes = restoreNodesRef.current;
            };
            const syncRestoreNodes = (update: React.SetStateAction<typeof restoredNodes>) => {
                restoreNodesRef.current = typeof update === "function" ? update(restoreNodesRef.current) : update;
                restoredNodes = restoreNodesRef.current;
            };
            if (node.type === CanvasNodeType.Video) {
                await applyGenerationTaskResultToNodes({
                    runtime: generationRuntime,
                    nodeId: node.id,
                    canvasId: projectId,
                    task: run.task as VideoResponse,
                    kind: "video",
                    nodesRef: restoreNodesRef,
                    setNodes: syncRestoreNodes,
                    connectionsRef: restoreConnectionsRef,
                    setConnections: syncRestoreConnections,
                    onError: fail,
                    commitNodes: (nodes, ready) => applyCanvasVideoTaskUpdate(nodes, node.id, ready, buildGenerationConfig(effectiveConfig, node, "video"), startedAt, size, id),
                });
            } else if (node.type === CanvasNodeType.Audio) {
                await applyGenerationTaskResultToNodes({
                    runtime: generationRuntime,
                    nodeId: node.id,
                    canvasId: projectId,
                    task: run.task as CanvasAudioTask,
                    kind: "audio",
                    nodesRef: restoreNodesRef,
                    setNodes: syncRestoreNodes,
                    connectionsRef: restoreConnectionsRef,
                    setConnections: syncRestoreConnections,
                    onError: fail,
                    commitNodes: (nodes, ready) => applyCanvasAudioTaskUpdate(nodes, node.id, ready, startedAt, id),
                });
            } else if (isCanvasImageNodeType(node.type)) {
                const task = run.task as CanvasImageTask;
                await applyGenerationTaskResultToNodes({
                    runtime: generationRuntime,
                    nodeId: node.id,
                    canvasId: projectId,
                    task,
                    kind: "image",
                    nodesRef: restoreNodesRef,
                    setNodes: syncRestoreNodes,
                    connectionsRef: restoreConnectionsRef,
                    setConnections: syncRestoreConnections,
                    onError: fail,
                    commitNodes: (nodes, ready) => {
                        let next = applyCanvasImageTaskUpdate(nodes, node.id, ready, startedAt, size, id);
                        const root = next.find((item) => item.id === node.metadata?.batchRootId);
                        if (ready.source !== "workflow" && root?.metadata?.primaryImageId === node.id) next = applyCanvasImageTaskUpdate(next, root.id, ready, startedAt, size);
                        return next;
                    },
                    commitConnections: (connections, ready) => applyCanvasImageTaskConnections(connections, node.id, ready, node.metadata?.batchRootId),
                });
            }
        }
        const restoredEntry = { ...entry, nodes: restoredNodes, connections: restoredConnections };
        lastHistoryRef.current = restoredEntry;
        nodesRef.current = restoredNodes;
        connectionsRef.current = restoredConnections;
        setNodes(restoredNodes);
        setConnections(restoredConnections);
        setBackgroundMode(entry.backgroundMode);
        setShowImageInfo(entry.showImageInfo);
        setSelectedNodeIds(new Set());
        setSelectedConnectionId(null);
        setContextMenu(null);
        setReferencePickerNodeId(null);
        setTimeout(() => {
            applyingHistoryRef.current = false;
            setHistoryState({ canUndo: historyRef.current.past.length > 0, canRedo: historyRef.current.future.length > 0 });
        });
    }, [effectiveConfig, projectId]);

    const undoCanvas = useCallback(() => {
        const previous = historyRef.current.past.pop();
        const current = lastHistoryRef.current;
        if (!previous || !current) return;
        historyRef.current.future.push(current);
        applyHistory(previous);
    }, [applyHistory]);

    const redoCanvas = useCallback(() => {
        const next = historyRef.current.future.pop();
        const current = lastHistoryRef.current;
        if (!next || !current) return;
        historyRef.current.past.push(current);
        applyHistory(next);
    }, [applyHistory]);

    return {
        createHistoryEntry,
        cleanupCanvasFiles,
        getBatchGroupNodes,
        applyHistory,
        undoCanvas,
        redoCanvas,
    };
}

export type CanvasHistoryModel = ReturnType<typeof useCanvasHistory>;
