"use client";

import { useCallback } from "react";

import { useAssetStore } from "@/features/asset-state";
import { isolateCopiedNodeMetadata, nextCopiedNodeTitle } from "@/features/canvas/lib/canvas-node-copy";
import { canvasEditLeases } from "@/features/canvas/services/canvas-edit-leases";
import { collectImageStorageKeys, deleteStoredImages } from "@/shared/media/image-storage";
import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata, type ConnectionHandle, type Position } from "@/shared/types/canvas";
import { getGenerationCount } from "../../canvas-generation-task-sync";
import { CONFIG_REFERENCE_PATTERN } from "../../components/canvas-config-composer";
import { useCanvasUiStore } from "../../stores/use-canvas-ui-store";
import { applyBatchPrimary, applyNodeConfigPatch, createCanvasNode, isHiddenBatchChild } from "../../utils/canvas-node-helpers";
import { GROUP_PADDING, getNodeBounds } from "../../utils/canvas-group";
import { getContextResourceNodes, setNodeReferenceOrder } from "../../utils/canvas-resource-references";
import { NODE_STATUS_SUCCESS } from "../canvas-page-shared";
import type { CanvasPageState } from "./use-canvas-page-state";

type CanvasNodeActionsDeps = Pick<CanvasPageState,
    | "message"
    | "historyRef"
    | "lastHistoryRef"
    | "effectiveConfig"
    | "nodesRef"
    | "nodes"
    | "setNodes"
    | "setConnections"
    | "chatSessions"
    | "setChatSessions"
    | "size"
    | "setSelectedNodeIds"
    | "setSelectedConnectionId"
    | "setHoveredNodeId"
    | "setConnectingParams"
    | "setConnectionTargetNodeId"
    | "setPendingConnectionCreate"
    | "setSelectionBox"
    | "setContextMenu"
    | "setRunningNodeId"
    | "setClearConfirmOpen"
    | "setToolbarNodeId"
    | "setDialogNodeId"
    | "setInfoNodeId"
    | "setCropNodeId"
    | "setMaskEditNodeId"
    | "setAngleNodeId"
    | "setPreviewNodeId"
    | "setCollapsingBatchIds"
    | "setOpeningBatchIds"
    | "setReferencePickerNodeId"
    | "connectionsRef"
    | "selectedNodeIdsRef"
    | "connectingParamsRef"
    | "connectionTargetNodeIdRef"
    | "projectId"
>;

type CanvasNodeActionExtras = {
    cleanupCanvasFiles: (extra?: unknown, storageKeys?: ReadonlyMap<string, string>) => void;
    getCanvasCenter: () => Position;
};

/** 节点增删改、复制/分组、批量展开及配置变更动作。 */
export function useCanvasNodeActions(page: CanvasNodeActionsDeps, extras: CanvasNodeActionExtras) {
    const { message, historyRef, lastHistoryRef, effectiveConfig, nodesRef, setNodes, setConnections, chatSessions, setChatSessions, setSelectedNodeIds, setSelectedConnectionId, setHoveredNodeId, setConnectingParams, setConnectionTargetNodeId, setPendingConnectionCreate, setSelectionBox, setContextMenu, setRunningNodeId, setClearConfirmOpen, setToolbarNodeId, setDialogNodeId, setInfoNodeId, setCropNodeId, setMaskEditNodeId, setAngleNodeId, setPreviewNodeId, setCollapsingBatchIds, setOpeningBatchIds, setReferencePickerNodeId, connectionsRef, selectedNodeIdsRef, connectingParamsRef, connectionTargetNodeIdRef, projectId } = page;
    const { cleanupCanvasFiles, getCanvasCenter } = extras;

    const setConnecting = useCallback((next: ConnectionHandle | null) => {
        connectingParamsRef.current = next;
        setConnectingParams(next);
        if (!next) {
            connectionTargetNodeIdRef.current = null;
            setConnectionTargetNodeId(null);
        }
    }, []);

    const cancelPendingConnectionCreate = useCallback(() => {
        setPendingConnectionCreate(null);
        setConnecting(null);
    }, [setConnecting]);

    const createNode = useCallback(
        (type: CanvasNodeType, position?: Position, textContent?: string, nodeId?: string) => {
            const targetPosition = position || getCanvasCenter();
            const configMetadata =
                type === CanvasNodeType.Config
                    ? {
                        model: effectiveConfig.imageModel || effectiveConfig.model,
                        size: effectiveConfig.size,
                        count: getGenerationCount(effectiveConfig.canvasImageCount || effectiveConfig.count),
                    }
                    : undefined;
            const newNode = createCanvasNode(
                type,
                targetPosition,
                type === CanvasNodeType.Text && textContent !== undefined
                    ? { content: textContent, status: NODE_STATUS_SUCCESS }
                    : configMetadata,
                nodeId,
            );
            if (type === CanvasNodeType.Text && textContent !== undefined) newNode.title = textContent.slice(0, 32) || "Assistant Text";
            setNodes((prev) => [...prev, newNode]);
            setSelectedNodeIds(new Set([newNode.id]));
            setSelectedConnectionId(null);
            if (type !== CanvasNodeType.Text && type !== CanvasNodeType.Audio && type !== CanvasNodeType.Director) setDialogNodeId(newNode.id);
        },
        [effectiveConfig.canvasImageCount, effectiveConfig.count, effectiveConfig.imageModel, effectiveConfig.model, effectiveConfig.size, getCanvasCenter],
    );

    const deleteNodes = useCallback(
        (ids: Set<string>) => {
            if (!ids.size) return;
            const allIds = new Set(ids);
            nodesRef.current.forEach((node) => {
                if (ids.has(node.id)) node.metadata?.batchChildIds?.forEach((childId) => allIds.add(childId));
            });
            nodesRef.current.forEach((node) => {
                if (node.metadata?.isBatchRoot && node.metadata?.batchChildIds) {
                    const allChildrenDeleted = node.metadata.batchChildIds.every((childId) => allIds.has(childId));
                    if (allChildrenDeleted) allIds.add(node.id);
                }
            });
            const removedNodes = nodesRef.current.filter((node) => allIds.has(node.id));
            const remainingNodes = nodesRef.current.filter((node) => !allIds.has(node.id));
            const removedKeys = collectImageStorageKeys(removedNodes);
            const usedKeys = collectImageStorageKeys({ nodes: remainingNodes, assets: useAssetStore.getState().assets, history: historyRef.current, lastHistory: lastHistoryRef.current });
            const disposableKeys = [...removedKeys].filter((key) => !usedKeys.has(key));
            setChatSessions((sessions) => sessions.map((session) => ({
                ...session,
                messages: session.messages.map((message) => ({
                    ...message,
                    references: message.references?.map((reference) => allIds.has(reference.id) ? {
                        ...reference,
                        dataUrl: undefined,
                        url: undefined,
                        storageKey: undefined,
                    } : reference),
                })),
            })));
            if (disposableKeys.length) void deleteStoredImages(disposableKeys).catch((error) => message.error(error instanceof Error ? error.message : "图片文件删除失败"));
            const nextNodes = remainingNodes.map((node) => {
                const nextNode = node.metadata?.groupId && allIds.has(node.metadata.groupId) ? { ...node, metadata: { ...node.metadata, groupId: undefined } } : node;
                const childIds = nextNode.metadata?.batchChildIds?.filter((childId) => !allIds.has(childId));
                if (!nextNode.metadata?.isBatchRoot || childIds?.length === nextNode.metadata.batchChildIds?.length) return nextNode;
                const primaryImageId = childIds?.includes(nextNode.metadata.primaryImageId || "") ? nextNode.metadata.primaryImageId : childIds?.[0];
                const primaryNode = remainingNodes.find((item) => item.id === primaryImageId);
                const syncPrimary = primaryImageId !== nextNode.metadata.primaryImageId && nextNode.type === CanvasNodeType.Image && !nextNode.metadata.clientTaskId;
                return {
                    ...nextNode,
                    metadata: {
                        ...nextNode.metadata,
                        batchChildIds: childIds,
                        primaryImageId,
                        status: syncPrimary ? primaryNode?.metadata?.status : nextNode.metadata.status,
                        taskId: syncPrimary ? (primaryNode?.metadata?.taskBackend === "workflow" ? undefined : primaryNode?.metadata?.taskId) : nextNode.metadata.taskId,
                        taskBackend: syncPrimary ? primaryNode?.metadata?.taskBackend : nextNode.metadata.taskBackend,
                        content: primaryNode?.metadata?.content || (syncPrimary ? undefined : nextNode.metadata.content),
                        storageKey: primaryNode?.metadata?.content ? primaryNode.metadata.storageKey : syncPrimary ? "" : nextNode.metadata.storageKey,
                        bytes: primaryNode?.metadata?.content ? primaryNode.metadata.bytes : nextNode.metadata.bytes,
                        mimeType: primaryNode?.metadata?.content ? primaryNode.metadata.mimeType : nextNode.metadata.mimeType,
                        naturalWidth: primaryNode?.metadata?.naturalWidth || nextNode.metadata.naturalWidth,
                        naturalHeight: primaryNode?.metadata?.naturalHeight || nextNode.metadata.naturalHeight,
                        panoramaProjection: primaryNode?.metadata?.panoramaProjection || nextNode.metadata.panoramaProjection,
                    },
                };
            });
            const nextConnections = connectionsRef.current.filter((connection) => !allIds.has(connection.fromNodeId) && !allIds.has(connection.toNodeId));
            nodesRef.current = nextNodes;
            connectionsRef.current = nextConnections;
            selectedNodeIdsRef.current = new Set();
            setNodes(nextNodes);
            setConnections(nextConnections);
            setSelectedNodeIds(new Set());
            setSelectedConnectionId(null);
            setHoveredNodeId((current) => (current && allIds.has(current) ? null : current));
            setToolbarNodeId((current) => (current && allIds.has(current) ? null : current));
            setDialogNodeId((current) => (current && allIds.has(current) ? null : current));
            setInfoNodeId((current) => (current && allIds.has(current) ? null : current));
            setCropNodeId((current) => (current && allIds.has(current) ? null : current));
            setMaskEditNodeId((current) => (current && allIds.has(current) ? null : current));
            setAngleNodeId((current) => (current && allIds.has(current) ? null : current));
            setPreviewNodeId((current) => (current && allIds.has(current) ? null : current));
            setRunningNodeId((current) => (current && allIds.has(current) ? null : current));
            setReferencePickerNodeId((current) => (current && allIds.has(current) ? null : current));
            setContextMenu((current) => (current?.type === "node" && allIds.has(current.nodeId) ? null : current));
            cleanupCanvasFiles({ projectId, nodes: nextNodes, chatSessions });
        },
        [chatSessions, cleanupCanvasFiles, projectId],
    );

    const deleteConnection = useCallback((connectionId: string) => {
        const nextConnections = connectionsRef.current.filter((connection) => connection.id !== connectionId);
        connectionsRef.current = nextConnections;
        setConnections(nextConnections);
        setSelectedConnectionId((current) => (current === connectionId ? null : current));
        setContextMenu((current) => (current?.type === "connection" && current.connectionId === connectionId ? null : current));
    }, []);

    const deselectCanvas = useCallback(() => {
        cancelPendingConnectionCreate();
        setSelectedNodeIds(new Set());
        setSelectedConnectionId(null);
        setContextMenu(null);
        setSelectionBox(null);
        setHoveredNodeId(null);
        setToolbarNodeId(null);
        setDialogNodeId(null);
    }, [cancelPendingConnectionCreate]);

    const clearCanvas = useCallback(() => {
        setNodes([]);
        setConnections([]);
        setInfoNodeId(null);
        setCropNodeId(null);
        setMaskEditNodeId(null);
        setAngleNodeId(null);
        setPreviewNodeId(null);
        setRunningNodeId(null);
        setReferencePickerNodeId(null);
        deselectCanvas();
        setClearConfirmOpen(false);
        cleanupCanvasFiles({ projectId, nodes: [], chatSessions: [] });
    }, [cleanupCanvasFiles, deselectCanvas, projectId]);

    const duplicateNode = useCallback((nodeId: string, configOnly = false) => {
        const source = nodesRef.current.find((node) => node.id === nodeId);
        if (!source) return;

        let configMetadata: CanvasNodeMetadata | undefined;
        if (configOnly && source.metadata) {
            const metadata = source.metadata;
            const keys = [
                "generationMode", "generationSpec", "model", "channelId", "logicalModelId", "size", "quality",
                "imageResolution", "imageParameters", "transparentBackground", "imageOutputFormat", "count",
                "cameraControl", "excludeUpstreamText", "seconds", "vquality", "mode", "negativePrompt",
                "multiShot", "shotType", "generateAudio", "characterOrientation", "watermark",
                "audioVoice", "audioFormat", "audioSpeed", "audioInstructions", "audioMode",
            ] as const satisfies readonly (keyof CanvasNodeMetadata)[];
            const composerContent = metadata.composerContent?.replace(CONFIG_REFERENCE_PATTERN, "");
            const generationSpec = metadata.generationSpec && typeof metadata.generationSpec === "object" && !Array.isArray(metadata.generationSpec)
                ? { ...metadata.generationSpec, prompt: composerContent || "" }
                : undefined;
            configMetadata = {
                ...Object.fromEntries(keys.map((key) => [key, metadata[key]])),
                ...(generationSpec ? { generationSpec } : {}),
                composerContent,
                panoramaSourcePrompt: metadata.panoramaSourcePrompt?.replace(CONFIG_REFERENCE_PATTERN, ""),
                status: "idle",
            };
        }

        const gap = 36;
        const id = `${source.type}-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
        const position = { x: source.position.x + source.width + gap, y: source.position.y };
        const draft: CanvasNodeData = { ...source, id, position };
        const idMap = new Map([[source.id, id]]);
        const next: CanvasNodeData = {
            ...draft,
            title: configOnly ? `${source.title} Copy` : nextCopiedNodeTitle(source.title, nodesRef.current.map((node) => node.title)),
            metadata: configOnly
                ? configMetadata
                : source.metadata
                  ? isolateCopiedNodeMetadata(draft, idMap)
                  : undefined,
        };

        setNodes((prev) => {
            const { x: startX, y } = next.position;
            let x = startX;
            for (;;) {
                const occupied = prev.find((node) =>
                    node.position.y < y + next.height && y < node.position.y + node.height &&
                    node.position.x < x + next.width + gap && x < node.position.x + node.width + gap &&
                    !isHiddenBatchChild(node, prev),
                );
                if (!occupied) return [...prev, { ...next, position: { x, y } }];
                x = occupied.position.x + occupied.width + gap;
            }
        });
        setSelectedNodeIds(new Set([id]));
        setSelectedConnectionId(null);
        setDialogNodeId(id);
    }, []);

    const createGroupFromSelection = useCallback((nodeIds?: string[]) => {
        const selectedIds = new Set(nodeIds || Array.from(selectedNodeIdsRef.current));
        const selectedNodes = nodesRef.current.filter((node) => selectedIds.has(node.id));
        if (selectedNodes.length < 2 || selectedNodes.some((node) => node.type === CanvasNodeType.Group || node.metadata?.groupId)) return null;

        const bounds = getNodeBounds(selectedNodes);
        const width = bounds.right - bounds.left + GROUP_PADDING * 2;
        const height = bounds.bottom - bounds.top + GROUP_PADDING * 2;
        const group = createCanvasNode(CanvasNodeType.Group, {
            x: bounds.left - GROUP_PADDING + width / 2,
            y: bounds.top - GROUP_PADDING + height / 2,
        });
        group.width = width;
        group.height = height;
        group.position = { x: bounds.left - GROUP_PADDING, y: bounds.top - GROUP_PADDING };

        const nextNodes = [
            ...nodesRef.current.map((node) => (selectedIds.has(node.id) ? { ...node, metadata: { ...node.metadata, groupId: group.id } } : node)),
            group,
        ];
        nodesRef.current = nextNodes;
        selectedNodeIdsRef.current = new Set([group.id]);
        setNodes(nextNodes);
        setSelectedNodeIds(new Set([group.id]));
        setSelectedConnectionId(null);
        setDialogNodeId(null);
        return group.id;
    }, []);

    const handleNodeContentChange = useCallback((nodeId: string, content: string) => {
        canvasEditLeases.input(projectId, nodeId);
        setNodes((prev) => prev.map((node) => (node.id === nodeId ? { ...node, metadata: { ...node.metadata, content } } : node)));
    }, [projectId]);

    const handleNodeTitleChange = useCallback((nodeId: string, title: string) => {
        canvasEditLeases.input(projectId, nodeId);
        setNodes((prev) => prev.map((node) => (node.id === nodeId ? { ...node, title, metadata: { ...node.metadata, manualTitle: true } } : node)));
    }, [projectId]);

    const toggleBatchExpanded = useCallback((nodeId: string) => {
        const isExpanded = Boolean(nodesRef.current.find((node) => node.id === nodeId)?.metadata?.imageBatchExpanded);
        if (isExpanded) {
            setCollapsingBatchIds((prev) => new Set(prev).add(nodeId));
            window.setTimeout(() => {
                setCollapsingBatchIds((prev) => {
                    const next = new Set(prev);
                    next.delete(nodeId);
                    return next;
                });
            }, 320);
        } else {
            setOpeningBatchIds((prev) => new Set(prev).add(nodeId));
            window.setTimeout(() => {
                setOpeningBatchIds((prev) => {
                    const next = new Set(prev);
                    next.delete(nodeId);
                    return next;
                });
            }, 260);
        }
        setNodes((prev) =>
            prev.map((node) => {
                if (node.id !== nodeId) return node;
                return { ...node, metadata: { ...node.metadata, imageBatchExpanded: !node.metadata?.imageBatchExpanded } };
            }),
        );
    }, []);

    const setBatchPrimary = useCallback((child: CanvasNodeData) => {
        const rootId = child.metadata?.batchRootId;
        if (!rootId || !child.metadata?.content) return;
        setNodes((prev) => prev.map((node) => node.id === rootId ? applyBatchPrimary(node, child) : node));
    }, []);

    const handleNodePromptChange = useCallback((nodeId: string, prompt: string) => {
        canvasEditLeases.input(projectId, nodeId);
        setNodes((prev) => prev.map((node) => {
            if (node.id !== nodeId) return node;
            const patch = node.type === CanvasNodeType.Panorama ? { composerContent: prompt, panoramaSourcePrompt: prompt } : { composerContent: prompt };
            return applyNodeConfigPatch(node, patch);
        }));
    }, [projectId]);

    const handleConfigNodeChange = useCallback((nodeId: string, patch: Partial<CanvasNodeData["metadata"]>) => {
        setNodes((prev) => prev.map((node) => (node.id === nodeId ? applyNodeConfigPatch(node, patch) : node)));
        const node = nodesRef.current.find((item) => item.id === nodeId);
        const type = node?.type;
        if ((node?.type === CanvasNodeType.Video || (node?.type === CanvasNodeType.Config && node.metadata?.generationMode === "video"))
            && patch && ("firstFrameNodeId" in patch || "lastFrameNodeId" in patch)) {
            const metadata = { ...node.metadata, ...patch };
            const frames = [metadata.firstFrameNodeId, metadata.lastFrameNodeId];
            setConnections((prev) => {
                const ids = getContextResourceNodes(nodeId, nodesRef.current, prev).map((item) => item.id);
                const pinned = new Set(frames.filter((id): id is string => Boolean(id && ids.includes(id))));
                return pinned.size ? setNodeReferenceOrder(prev, nodeId, [...pinned, ...ids.filter((id) => !pinned.has(id))]) : prev;
            });
        }
        if (type === CanvasNodeType.Image || type === CanvasNodeType.Video) {
            const settings = Object.fromEntries(Object.entries(patch || {}).filter(([key, value]) =>
                value !== undefined && (key === "size" || key === (type === CanvasNodeType.Image ? "quality" : "vquality"))));
            if (Object.keys(settings).length) useCanvasUiStore.setState((state) => ({
                generationDefaults: { ...state.generationDefaults, [type]: { ...state.generationDefaults[type], ...settings } },
            }));
        }
    }, []);

    return {
        setConnecting,
        cancelPendingConnectionCreate,
        createNode,
        deleteNodes,
        deleteConnection,
        deselectCanvas,
        clearCanvas,
        duplicateNode,
        createGroupFromSelection,
        toggleBatchExpanded,
        setBatchPrimary,
        handleNodeContentChange,
        handleNodeTitleChange,
        handleNodePromptChange,
        handleConfigNodeChange,
    };
}

export type CanvasNodeActionsModel = ReturnType<typeof useCanvasNodeActions>;
