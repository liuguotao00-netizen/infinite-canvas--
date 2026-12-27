import { useEffect, useMemo, useRef } from "react";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { buildGenerationConfig } from "../../canvas-generation-task-sync";
import { buildNodeGenerationContext, buildNodeGenerationInputs, type NodeGenerationInput } from "../../components/canvas-node-generation";
import type { CanvasVideoFrameOption } from "../../components/canvas-node-prompt-panel";
import type { CanvasVideoResourceOption } from "../../components/canvas-video-settings-popover";
import type { CanvasDirectorPanorama } from "@/shared/types/canvas";
import { isHiddenBatchChild } from "../../utils/canvas-node-helpers";
import { isCanvasImageNodeType } from "../../utils/canvas-panorama";
import { filterCanvasDisplayConnections, persistCanvasHideNodeConnections } from "../../utils/canvas-connection-visibility";
import { buildAllCanvasResourceReferences, buildNodeMentionReferences, canvasNodePrompt, getConnectedConfigResourceNodes, getContextResourceNodes, isCanvasReferenceNode } from "../../utils/canvas-resource-references";

import { useCanvasActiveTasks } from "../use-canvas-active-tasks";
import { useCanvasRenderWindow } from "../use-canvas-render-window";
import type { CanvasPageState } from "./use-canvas-page-state";

type CanvasRenderDataDeps = Pick<CanvasPageState,
    | "containerRef"
    | "effectiveConfig"
    | "nodes"
    | "connections"
    | "viewport"
    | "size"
    | "selectedNodeIds"
    | "selectedConnectionId"
    | "hoveredNodeId"
    | "contextMenu"
    | "hideNodeConnections"
    | "projectLoaded"
    | "toolbarNodeId"
    | "dialogNodeId"
    | "textEditorNodeId"
    | "openDirectorNodeId"
    | "infoNodeId"
    | "cropNodeId"
    | "audioTrimNodeId"
    | "audioTrimStart"
    | "audioTrimEnd"
    | "maskEditNodeId"
    | "maskEditModel"
    | "maskEditChannelId"
    | "splitNodeId"
    | "upscaleNodeId"
    | "angleNodeId"
    | "layerDecomposeNodeId"
    | "textEditNodeId"
    | "previewNodeId"
    | "mediaVersionNodeId"
    | "videoFrameNodeId"
    | "videoSegmentNodeId"
    | "videoEnhanceNodeId"
    | "videoDepthNodeId"
    | "collapsingBatchIds"
    | "referencePickerNodeId"
    | "projectId"
>;

/** 渲染窗口、活动任务提示与节点/连线/引用派生数据（纯选择器，集中缓存）。 */
export function useCanvasRenderData(page: CanvasRenderDataDeps) {
    const {
        containerRef,
        effectiveConfig,
        nodes,
        connections,
        viewport,
        size,
        selectedNodeIds,
        selectedConnectionId,
        hoveredNodeId,
        contextMenu,
        hideNodeConnections,
        projectLoaded,
        toolbarNodeId,
        dialogNodeId,
        textEditorNodeId,
        openDirectorNodeId,
        infoNodeId,
        cropNodeId,
        audioTrimNodeId,
        audioTrimStart,
        audioTrimEnd,
        maskEditNodeId,
        maskEditModel,
        maskEditChannelId,
        splitNodeId,
        upscaleNodeId,
        angleNodeId,
        layerDecomposeNodeId,
        textEditNodeId,
        previewNodeId,
        mediaVersionNodeId,
        videoFrameNodeId,
        videoSegmentNodeId,
        videoEnhanceNodeId,
        videoDepthNodeId,
        collapsingBatchIds,
        referencePickerNodeId,
        projectId,
    } = page;

    const hiddenRenderNodeIds = useMemo(() => new Set(nodes.filter((node) => isHiddenBatchChild(node, nodes, collapsingBatchIds)).map((node) => node.id)), [collapsingBatchIds, nodes]);
    const { visibleNodes, visibleNodeIds, nodeRenderLODById, queryGesturePreview } = useCanvasRenderWindow({
        nodes,
        connections,
        viewport,
        size,
        hiddenIds: hiddenRenderNodeIds,
        selectedNodeIds,
        dialogNodeId,
        containerRef,
    });
    const activeTasksQuery = useCanvasActiveTasks(projectId, projectLoaded);
    const previousActiveTaskCountRef = useRef(0);
    useEffect(() => {
        const count = activeTasksQuery.data?.length || 0;
        if (previousActiveTaskCountRef.current > 0 && count === 0) {
            if (document.hidden) document.title = "生成完成";
            if (typeof Notification !== "undefined" && Notification.permission === "granted") {
                try {
                    new Notification("生成完成");
                } catch {
                    /* 部分环境禁用通知 */
                }
            }
        }
        previousActiveTaskCountRef.current = count;
    }, [activeTasksQuery.data]);
    const minimapNodes = useMemo(() => nodes.filter((node) => !isHiddenBatchChild(node, nodes, collapsingBatchIds)), [collapsingBatchIds, nodes]);

    const nodeById = useMemo(() => new Map(nodes.map((node) => [node.id, node])), [nodes]);
    const toolbarNode = toolbarNodeId ? nodeById.get(toolbarNodeId) || null : null;
    const infoNode = infoNodeId ? nodeById.get(infoNodeId) || null : null;
    const cropNode = cropNodeId ? nodeById.get(cropNodeId) || null : null;
    const audioTrimNode = audioTrimNodeId ? nodeById.get(audioTrimNodeId) || null : null;
    const audioTrimTooShort = Math.round((audioTrimEnd - audioTrimStart) * 100) < 50;

    const maskEditNode = maskEditNodeId ? nodeById.get(maskEditNodeId) || null : null;
    const maskEditConfig = maskEditNode ? buildGenerationConfig(effectiveConfig, maskEditNode, "image") : null;
    const currentMaskEditModel = maskEditModel || maskEditConfig?.model || "";
    const currentMaskEditChannelId = maskEditChannelId || maskEditConfig?.imageChannelId || "";
    const splitNode = splitNodeId ? nodeById.get(splitNodeId) || null : null;
    const upscaleNode = upscaleNodeId ? nodeById.get(upscaleNodeId) || null : null;
    const angleNode = angleNodeId ? nodeById.get(angleNodeId) || null : null;
    const layerDecomposeNode = layerDecomposeNodeId ? nodeById.get(layerDecomposeNodeId) || null : null;
    const textEditNode = textEditNodeId ? nodeById.get(textEditNodeId) || null : null;
    const contextMenuNode = contextMenu?.type === "node" ? nodeById.get(contextMenu.nodeId) || null : null;
    const previewNode = previewNodeId ? nodeById.get(previewNodeId) || null : null;
    const mediaVersionNode = mediaVersionNodeId ? nodeById.get(mediaVersionNodeId) || null : null;
    const textEditorNode = textEditorNodeId ? nodeById.get(textEditorNodeId) || null : null;
    const openDirectorNode = openDirectorNodeId ? nodeById.get(openDirectorNodeId) || null : null;
    const videoFrameNode = videoFrameNodeId ? nodeById.get(videoFrameNodeId) || null : null;
    const videoSegmentNode = videoSegmentNodeId ? nodeById.get(videoSegmentNodeId) || null : null;
    const videoEnhanceNode = videoEnhanceNodeId ? nodeById.get(videoEnhanceNodeId) || null : null;
    const videoDepthNode = videoDepthNodeId ? nodeById.get(videoDepthNodeId) || null : null;
    const hasMultipleSelectedNodes = selectedNodeIds.size > 1;
    const activeNodeId = hasMultipleSelectedNodes ? null : hoveredNodeId || (selectedNodeIds.size === 1 ? Array.from(selectedNodeIds)[0] : null);
    const batchChildCountById = useMemo(() => {
        const map = new Map<string, number>();
        nodes.forEach((node) => {
            if (node.metadata?.isBatchRoot) map.set(node.id, node.metadata.batchChildIds?.length || 0);
        });
        return map;
    }, [nodes]);
    const groupChildCountById = useMemo(() => {
        const map = new Map<string, number>();
        nodes.forEach((node) => {
            const groupId = node.metadata?.groupId;
            if (groupId) map.set(groupId, (map.get(groupId) || 0) + 1);
        });
        return map;
    }, [nodes]);
    const batchMotionById = useMemo(() => {
        const map = new Map<string, { x: number; y: number; index: number }>();
        nodes.forEach((node) => {
            const rootId = node.metadata?.batchRootId;
            if (!rootId) return;
            const root = nodeById.get(rootId);
            const index = root?.metadata?.batchChildIds?.indexOf(node.id) ?? 0;
            const stackX = root ? root.position.x + 34 + index * 14 : node.position.x;
            const stackY = root ? root.position.y + 14 + index * 8 : node.position.y;
            map.set(node.id, { x: stackX - node.position.x, y: stackY - node.position.y, index: Math.max(index, 0) });
        });
        return map;
    }, [nodeById, nodes]);
    const relatedHighlight = useMemo(() => {
        const nodeIds = new Set<string>();
        const connectionIds = new Set<string>();

        if (!activeNodeId) return { nodeIds, connectionIds };

        nodeIds.add(activeNodeId);
        connections.forEach((connection) => {
            if (connection.fromNodeId !== activeNodeId && connection.toNodeId !== activeNodeId) return;
            connectionIds.add(connection.id);
            nodeIds.add(connection.fromNodeId);
            nodeIds.add(connection.toNodeId);
        });

        return { nodeIds, connectionIds };
    }, [activeNodeId, connections]);

    const visibleConnections = useMemo(
        () =>
            filterCanvasDisplayConnections(connections, {
                enabled: hideNodeConnections,
                hoveredNodeId,
                selectedNodeIds,
                activeNodeId,
                selectedConnectionId,
            }),
        [activeNodeId, connections, hideNodeConnections, hoveredNodeId, selectedConnectionId, selectedNodeIds],
    );

    useEffect(() => {
        persistCanvasHideNodeConnections(hideNodeConnections);
    }, [hideNodeConnections]);

    const configInputsById = useMemo(() => {
        const map = new Map<string, NodeGenerationInput[]>();
        nodes.forEach((node) => {
            if (node.type !== CanvasNodeType.Config) return;
            map.set(node.id, buildNodeGenerationInputs(node.id, nodes, connections));
        });
        return map;
    }, [connections, nodes]);
    const directorPanoramasByNodeId = useMemo(() => {
        const map = new Map<string, CanvasDirectorPanorama[]>();
        nodes.forEach((node) => {
            if (node.type === CanvasNodeType.Director) map.set(node.id, []);
        });
        connections.forEach((connection) => {
            const target = nodeById.get(connection.toNodeId);
            const source = nodeById.get(connection.fromNodeId);
            if (target?.type !== CanvasNodeType.Director || !isCanvasImageNodeType(source?.type) || !source?.metadata?.content) return;
            map.get(target.id)?.push({
                edgeId: connection.id,
                sourceNodeId: source.id,
                imageUrl: source.metadata.content,
                fileName: source.title || "画布图片.png",
                projectionMode: source.metadata.panoramaProjection === "equirectangular" ? "equirectangular" : "backdrop",
            });
        });
        return map;
    }, [connections, nodeById, nodes]);
    const mentionReferencesByNodeId = useMemo(() => {
        const map = new Map<string, ReturnType<typeof buildNodeMentionReferences>>();
        nodes.forEach((node) => map.set(node.id, buildNodeMentionReferences(node, nodes, connections)));
        return map;
    }, [connections, nodes]);
    const mediaReferencePanel = useMemo(() => {
        const node = dialogNodeId ? nodeById.get(dialogNodeId) : undefined;
        if (node?.type !== CanvasNodeType.Image && node?.type !== CanvasNodeType.Video && node?.type !== CanvasNodeType.Config) return;

        const connected = getContextResourceNodes(node.id, nodes, connections);
        const configResources = getConnectedConfigResourceNodes(node.id, nodes, connections);
        if (configResources.length) return { connected: configResources };

        const positions = new Map(connected.map((item, index) => [item.id, index]));
        if (positions.size !== connected.length) return { connected };

        const frameIds = new Set(node.type === CanvasNodeType.Config && node.metadata?.generationMode !== "video"
            ? []
            : [node.metadata?.firstFrameNodeId, node.metadata?.lastFrameNodeId].filter(Boolean));
        const movableIds = new Set(connected.filter((item) => !frameIds.has(item.id)).map((item) => item.id));
        if (node.type === CanvasNodeType.Config) return { connected, movableIds };
        if (!frameIds.size || !connections.some((connection) => connection.toNodeId === node.id && connection.referenceOrder !== undefined)) {
            return { connected, movableIds };
        }

        const { referenceImages, referenceVideos, referenceAudios } = buildNodeGenerationContext(node.id, nodes, connections, "");
        const inputs = node.type === CanvasNodeType.Video ? [...referenceImages, ...referenceVideos, ...referenceAudios] : referenceImages;
        const used = new Set(inputs.map((item) => item.id));
        const numbered = [...inputs.map((item) => connected[positions.get(item.id)!]), ...connected.filter((item) => !used.has(item.id))];
        const mentions = buildAllCanvasResourceReferences(numbered)
            .map((item) => ({ ...item, id: item.label }))
            .sort((left, right) => positions.get(left.nodeId)! - positions.get(right.nodeId)!);
        return { connected, movableIds, mentions };
    }, [connections, dialogNodeId, nodeById, nodes]);

    const connectedNodesByNodeId = useMemo(() => {
        const map = new Map<string, CanvasNodeData[]>();
        connections.forEach((connection) => {
            const source = nodeById.get(connection.fromNodeId);
            if (!source || !isCanvasReferenceNode(source)) return;
            const connected = map.get(connection.toNodeId);
            if (connected) connected.push(source);
            else map.set(connection.toNodeId, [source]);
        });
        return map;
    }, [connections, nodeById]);
    const referenceConnectedNodeIds = useMemo(() => new Set([referencePickerNodeId, ...(referencePickerNodeId ? connectedNodesByNodeId.get(referencePickerNodeId)?.map((node) => node.id) || [] : [])].filter((id): id is string => Boolean(id))), [connectedNodesByNodeId, referencePickerNodeId]);
    const videoFrameOptionsByNodeId = useMemo(() => {
        const map = new Map<string, CanvasVideoFrameOption[]>();
        nodes.forEach((node) => {
            if (node.type !== CanvasNodeType.Video && node.type !== CanvasNodeType.Config) return;
            const options = connections.flatMap((connection) => {
                if (connection.toNodeId !== node.id) return [];
                const imageNode = nodeById.get(connection.fromNodeId);
                return isCanvasImageNodeType(imageNode?.type) && imageNode?.metadata?.content ? [{ nodeId: imageNode.id, label: imageNode.title || "图片节点", previewUrl: imageNode.metadata.content, storageKey: imageNode.metadata.storageKey }] : [];
            });
            map.set(node.id, options);
        });
        return map;
    }, [connections, nodeById, nodes]);
    const videoResourceOptionsByNodeId = useMemo(() => {
        const map = new Map<string, CanvasVideoResourceOption[]>();
        nodes.forEach((node) => {
            if (node.type !== CanvasNodeType.Video && node.type !== CanvasNodeType.Config && node.type !== CanvasNodeType.Audio) return;
            const options: CanvasVideoResourceOption[] = connections.flatMap<CanvasVideoResourceOption>((connection) => {
                if (connection.toNodeId !== node.id) return [];
                const source = nodeById.get(connection.fromNodeId);
                if (!source) return [];
                const label = source.title || source.id;
                if (source.type === CanvasNodeType.Text) {
                    const text = canvasNodePrompt(source);
                    return text.trim() ? [{ nodeId: source.id, kind: "text" as const, label, text }] : [];
                }
                if (isCanvasImageNodeType(source.type) && source.metadata?.content) return [{ nodeId: source.id, kind: "image" as const, label, previewUrl: source.metadata.content, storageKey: source.metadata.storageKey }];
                if (source.type === CanvasNodeType.Video && source.metadata?.content) return [{ nodeId: source.id, kind: "video" as const, label, previewUrl: source.metadata.content, storageKey: source.metadata.storageKey }];
                if (source.type === CanvasNodeType.Audio && source.metadata?.content) return [{ nodeId: source.id, kind: "audio" as const, label }];
                return [];
            });
            map.set(node.id, options);
        });
        return map;
    }, [connections, nodeById, nodes]);

    return {
        hiddenRenderNodeIds,
        visibleNodes,
        visibleNodeIds,
        nodeRenderLODById,
        queryGesturePreview,
        activeTasksQuery,
        minimapNodes,
        nodeById,
        toolbarNode,
        infoNode,
        cropNode,
        audioTrimNode,
        audioTrimTooShort,
        maskEditNode,
        maskEditConfig,
        currentMaskEditModel,
        currentMaskEditChannelId,
        splitNode,
        upscaleNode,
        angleNode,
        layerDecomposeNode,
        textEditNode,
        contextMenuNode,
        previewNode,
        mediaVersionNode,
        textEditorNode,
        openDirectorNode,
        videoFrameNode,
        videoSegmentNode,
        videoEnhanceNode,
        videoDepthNode,
        hasMultipleSelectedNodes,
        activeNodeId,
        batchChildCountById,
        groupChildCountById,
        batchMotionById,
        relatedHighlight,
        visibleConnections,
        configInputsById,
        directorPanoramasByNodeId,
        mentionReferencesByNodeId,
        mediaReferencePanel,
        connectedNodesByNodeId,
        referenceConnectedNodeIds,
        videoFrameOptionsByNodeId,
        videoResourceOptionsByNodeId,
    };
}

export type CanvasRenderDataModel = ReturnType<typeof useCanvasRenderData>;
