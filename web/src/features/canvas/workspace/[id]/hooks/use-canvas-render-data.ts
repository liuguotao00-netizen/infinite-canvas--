import { useEffect, useMemo, useRef } from "react";

import { resourceFileUrl, resourceIdFromStorageKey } from "@/shared/api/resources";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { extractNodeVisualList } from "@/features/canvas/editor/node-registry";
import {
    CHARACTER_VOICE_AUDIO_SLOT,
    normalizeFrameSlotRef,
    readBakedColorGradeMedia,
    resolveColorGradeUpstreamVisual,
} from "@/features/canvas/generation/domain/node-input-expansion";
import {
    reuseCanvasReferenceList,
    reuseStableMapValues,
    sameBatchMotion,
    sameMentionReferences,
    sameNodeGenerationInputs,
    sameVideoFrameOptions,
    sameVideoResourceOptions,
} from "@/features/canvas/lib/canvas-render-memo";
import { buildNodeGenerationContext, buildNodeGenerationInputs, type NodeGenerationInput } from "../../canvas-generation-context";
import type { CanvasVideoFrameOption } from "../../components/canvas-node-prompt-panel";
import type { CanvasVideoResourceOption } from "../../components/canvas-video-settings-popover";
import type { CanvasDirectorPanorama } from "@/shared/types/canvas";
import { getStackCoverMembers, isStackGroupNode } from "@/features/canvas/lib/canvas-stack";
import { extractGroupFolderCoverNodes, getCanvasHiddenNodeIds, getHiddenNodeIdsByCollapsedGroups } from "../../utils/canvas-group";
import { filterCanvasDisplayConnections, persistCanvasHideNodeConnections } from "../../utils/canvas-connection-visibility";
import { buildAllCanvasResourceReferences, buildNodeMentionReferences, canvasNodePrompt, getConnectedConfigResourceNodes, getContextResourceNodes, isCanvasReferenceNode } from "../../utils/canvas-resource-references";

import { useCanvasActiveTasks } from "../use-canvas-active-tasks";
import { useCanvasRenderWindow } from "../../hooks/use-canvas-render-window";
import { reconcileCanvasTransientProgress } from "./use-canvas-generation-store";
import type { CanvasPageState } from "./use-canvas-page-state";

type CanvasRenderDataDeps = Pick<CanvasPageState,
    | "containerRef"
    | "nodes"
    | "connections"
    | "viewport"
    | "size"
    | "selectedNodeIds"
    | "selectedConnectionId"
    | "reconnectingConnectionId"
    | "hoveredNodeId"
    | "contextMenu"
    | "hideNodeConnections"
    | "projectLoaded"
    | "isDraftProject"
    | "toolbarNodeId"
    | "dialogNodeId"
    | "textEditorNodeId"
    | "anchorCardEditorNodeId"
    | "openDirectorNodeId"
    | "infoNodeId"
    | "cropNodeId"
    | "outpaintNodeId"
    | "audioTrimNodeId"
    | "audioTrimStart"
    | "audioTrimEnd"
    | "splitNodeId"
    | "upscaleNodeId"
    | "angleNodeId"
    | "lightingNodeId"
    | "panoramaConfigNodeId"
    | "emotionNodeId"
    | "layerDecomposeNodeId"
    | "textEditNodeId"
    | "previewNodeId"
    | "mediaVersionNodeId"
    | "videoFrameNodeId"
    | "videoSegmentDialog"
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
        nodes,
        connections,
        viewport,
        size,
        selectedNodeIds,
        selectedConnectionId,
        reconnectingConnectionId,
        hoveredNodeId,
        contextMenu,
        hideNodeConnections,
        projectLoaded,
        isDraftProject,
        toolbarNodeId,
        dialogNodeId,
        textEditorNodeId,
        anchorCardEditorNodeId,
        openDirectorNodeId,
        infoNodeId,
        cropNodeId,
        outpaintNodeId,
        audioTrimNodeId,
        audioTrimStart,
        audioTrimEnd,
        splitNodeId,
        upscaleNodeId,
        angleNodeId,
        lightingNodeId,
        panoramaConfigNodeId,
        emotionNodeId,
        layerDecomposeNodeId,
        textEditNodeId,
        previewNodeId,
        mediaVersionNodeId,
        videoFrameNodeId,
        videoSegmentDialog,
        videoEnhanceNodeId,
        videoDepthNodeId,
        collapsingBatchIds,
        referencePickerNodeId,
        projectId,
    } = page;

    const hiddenGroupChildIds = useMemo(() => getHiddenNodeIdsByCollapsedGroups(nodes), [nodes]);
    const hiddenRenderNodeIds = useMemo(() => getCanvasHiddenNodeIds(nodes, collapsingBatchIds), [collapsingBatchIds, nodes]);
    useEffect(() => {
        reconcileCanvasTransientProgress(projectId, nodes);
    }, [nodes, projectId]);
    const {
        visibleNodes,
        visibleNodeIds,
        nodeRenderLODById,
        queryGesturePreview,
        spatialIndex,
        connectionSpatialIndex,
        nodeById,
    } = useCanvasRenderWindow({
        nodes,
        connections,
        viewport,
        size,
        hiddenIds: hiddenRenderNodeIds,
        selectedNodeIds,
        dialogNodeId,
        containerRef,
    });
    const spatialIndexRef = useRef(spatialIndex);
    spatialIndexRef.current = spatialIndex;
    const connectionSpatialIndexRef = useRef(connectionSpatialIndex);
    connectionSpatialIndexRef.current = connectionSpatialIndex;
    const nodeByIdRef = useRef<ReadonlyMap<string, CanvasNodeData>>(nodeById);
    nodeByIdRef.current = nodeById;
    const activeTasksQuery = useCanvasActiveTasks(projectId, projectLoaded && !isDraftProject);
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
    const minimapNodes = useMemo(
        () => (hiddenRenderNodeIds.size ? nodes.filter((node) => !hiddenRenderNodeIds.has(node.id)) : nodes),
        [hiddenRenderNodeIds, nodes],
    );

    const toolbarNode = toolbarNodeId ? nodeById.get(toolbarNodeId) || null : null;
    const infoNode = infoNodeId ? nodeById.get(infoNodeId) || null : null;
    const cropNode = cropNodeId ? nodeById.get(cropNodeId) || null : null;
    const outpaintNode = outpaintNodeId ? nodeById.get(outpaintNodeId) || null : null;
    const audioTrimNode = audioTrimNodeId ? nodeById.get(audioTrimNodeId) || null : null;
    const audioTrimTooShort = Math.round((audioTrimEnd - audioTrimStart) * 100) < 50;

    const splitNode = splitNodeId ? nodeById.get(splitNodeId) || null : null;
    const upscaleNode = upscaleNodeId ? nodeById.get(upscaleNodeId) || null : null;
    const angleNode = angleNodeId ? nodeById.get(angleNodeId) || null : null;
    const lightingNode = lightingNodeId ? nodeById.get(lightingNodeId) || null : null;
    const panoramaConfigNode = panoramaConfigNodeId ? nodeById.get(panoramaConfigNodeId) || null : null;
    const emotionNode = emotionNodeId ? nodeById.get(emotionNodeId) || null : null;
    const layerDecomposeNode = layerDecomposeNodeId ? nodeById.get(layerDecomposeNodeId) || null : null;
    const textEditNode = textEditNodeId ? nodeById.get(textEditNodeId) || null : null;
    const contextMenuNode = contextMenu?.type === "node" ? nodeById.get(contextMenu.nodeId) || null : null;
    const previewNode = previewNodeId ? nodeById.get(previewNodeId) || null : null;
    const mediaVersionNode = mediaVersionNodeId ? nodeById.get(mediaVersionNodeId) || null : null;
    const textEditorNode = textEditorNodeId ? nodeById.get(textEditorNodeId) || null : null;
    const anchorCardEditorNode = anchorCardEditorNodeId ? nodeById.get(anchorCardEditorNodeId) || null : null;
    const openDirectorNode = openDirectorNodeId ? nodeById.get(openDirectorNodeId) || null : null;
    const videoFrameNode = videoFrameNodeId ? nodeById.get(videoFrameNodeId) || null : null;
    const videoSegmentNode = videoSegmentDialog ? nodeById.get(videoSegmentDialog.nodeId) || null : null;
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
    const groupCoverNodesById = useMemo(() => {
        const grouped = new Map<string, CanvasNodeData[]>();
        for (const node of nodes) {
            if (node.type === CanvasNodeType.Group) continue;
            const groupId = node.metadata?.groupId;
            if (!groupId) continue;
            const list = grouped.get(groupId);
            if (list) list.push(node);
            else grouped.set(groupId, [node]);
        }
        const covers = new Map<string, CanvasNodeData[]>();
        for (const [groupId, children] of grouped) {
            const owner = nodeById.get(groupId);
            if (isStackGroupNode(owner)) {
                covers.set(groupId, getStackCoverMembers(nodes, groupId, 3));
            } else {
                covers.set(groupId, extractGroupFolderCoverNodes(children));
            }
        }
        return covers;
    }, [nodeById, nodes]);
    const prevBatchMotionRef = useRef<Map<string, { x: number; y: number; index: number }>>(new Map());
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
        const stable = reuseStableMapValues(map, prevBatchMotionRef.current, sameBatchMotion);
        prevBatchMotionRef.current = stable;
        return stable;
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

    const visibleConnections = useMemo(() => {
        const visibleByGroup = hiddenGroupChildIds.size
            ? connections.filter((conn) => !hiddenGroupChildIds.has(conn.fromNodeId) && !hiddenGroupChildIds.has(conn.toNodeId))
            : connections;
        return filterCanvasDisplayConnections(visibleByGroup, {
            enabled: hideNodeConnections,
            hoveredNodeId,
            selectedNodeIds,
            activeNodeId,
            selectedConnectionId: selectedConnectionId || reconnectingConnectionId,
        });
    }, [activeNodeId, connections, hiddenGroupChildIds, hideNodeConnections, hoveredNodeId, reconnectingConnectionId, selectedConnectionId, selectedNodeIds]);
    const visibleConnectionsById = useMemo(
        () => new Map(visibleConnections.map((connection) => [connection.id, connection])),
        [visibleConnections],
    );
    const visibleConnectionsByIdRef = useRef<ReadonlyMap<string, (typeof visibleConnections)[number]>>(visibleConnectionsById);
    visibleConnectionsByIdRef.current = visibleConnectionsById;

    useEffect(() => {
        persistCanvasHideNodeConnections(hideNodeConnections);
    }, [hideNodeConnections]);

    const prevConfigInputsRef = useRef<Map<string, NodeGenerationInput[]>>(new Map());
    const configInputsById = useMemo(() => {
        const map = new Map<string, NodeGenerationInput[]>();
        nodes.forEach((node) => {
            if (node.type !== CanvasNodeType.Config) return;
            map.set(node.id, buildNodeGenerationInputs(node.id, nodes, connections));
        });
        const stable = reuseStableMapValues(map, prevConfigInputsRef.current, sameNodeGenerationInputs);
        prevConfigInputsRef.current = stable;
        return stable;
    }, [connections, nodes]);
    const directorPanoramasByNodeId = useMemo(() => {
        const map = new Map<string, CanvasDirectorPanorama[]>();
        nodes.forEach((node) => {
            if (node.type === CanvasNodeType.Director) map.set(node.id, []);
        });
        // P0-16：统一消费 L1 注册表 extractNodeVisualList，打通普通图、全景图、预处理图与角色卡/商品卡激活视觉图。
        connections.forEach((connection) => {
            const target = nodeById.get(connection.toNodeId);
            const source = nodeById.get(connection.fromNodeId);
            if (target?.type !== CanvasNodeType.Director || !source) return;
            const visuals = extractNodeVisualList(source);
            if (!visuals.length) return;
            const bucket = map.get(target.id);
            if (!bucket) return;
            for (const visual of visuals) {
                const resId = resourceIdFromStorageKey(visual.storageKey);
                const imageUrl = resId
                    ? resourceFileUrl(resId, undefined, { proxy: true })
                    : visual.content || visual.previewUrl || "";
                if (!imageUrl) continue;
                const displayName =
                    visuals.length > 1 && visual.label
                        ? `${source.title || "画布图片"} - ${visual.label}`
                        : source.title || visual.label || "画布图片";
                bucket.push({
                    edgeId: visual.slotId ? `${connection.id}:${visual.slotId}` : connection.id,
                    sourceNodeId: source.id,
                    imageUrl,
                    fileName: `${displayName}.png`,
                    projectionMode:
                        source.type === CanvasNodeType.Panorama && source.metadata?.panoramaProjection === "equirectangular"
                            ? "equirectangular"
                            : "backdrop",
                });
            }
        });
        return map;
    }, [connections, nodeById, nodes]);
    const prevMentionReferencesRef = useRef<Map<string, ReturnType<typeof buildNodeMentionReferences>>>(new Map());
    const mentionReferencesByNodeId = useMemo(() => {
        const map = new Map<string, ReturnType<typeof buildNodeMentionReferences>>();
        nodes.forEach((node) => {
            const previous = prevMentionReferencesRef.current.get(node.id);
            map.set(node.id, reuseCanvasReferenceList(previous, buildNodeMentionReferences(node, nodes, connections)));
        });
        const stable = reuseStableMapValues(map, prevMentionReferencesRef.current, sameMentionReferences);
        prevMentionReferencesRef.current = stable;
        return stable;
    }, [connections, nodes]);
    const prevMediaReferenceMentionsRef = useRef<ReturnType<typeof buildAllCanvasResourceReferences> | undefined>(undefined);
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
            : [
                normalizeFrameSlotRef(node.metadata?.firstFrameNodeId, node.metadata?.firstFrameSlotId)?.nodeId,
                normalizeFrameSlotRef(node.metadata?.lastFrameNodeId, node.metadata?.lastFrameSlotId)?.nodeId,
            ].filter(Boolean));
        const movableIds = new Set(connected.filter((item) => !frameIds.has(item.id)).map((item) => item.id));
        if (node.type === CanvasNodeType.Config) return { connected, movableIds };
        if (!frameIds.size || !connections.some((connection) => connection.toNodeId === node.id && connection.referenceOrder !== undefined)) {
            return { connected, movableIds };
        }

        const { referenceImages, referenceVideos, referenceAudios } = buildNodeGenerationContext(node.id, nodes, connections, "");
        const inputs = node.type === CanvasNodeType.Video ? [...referenceImages, ...referenceVideos, ...referenceAudios] : referenceImages;
        const used = new Set(inputs.map((item) => item.id));
        const numbered = [...inputs.map((item) => connected[positions.get(item.id)!]), ...connected.filter((item) => !used.has(item.id))];
        const mentions = reuseCanvasReferenceList(
            prevMediaReferenceMentionsRef.current,
            buildAllCanvasResourceReferences(numbered, { allNodes: nodes, connections })
                .map((item) => ({ ...item, id: item.label }))
                .sort((left, right) => positions.get(left.nodeId)! - positions.get(right.nodeId)!),
        );
        prevMediaReferenceMentionsRef.current = mentions;
        return { connected, movableIds, mentions };
    }, [connections, dialogNodeId, nodeById, nodes]);

    const connectedNodesByNodeId = useMemo(() => {
        const map = new Map<string, CanvasNodeData[]>();
        const lookupContext = { allNodes: nodes, connections };
        connections.forEach((connection) => {
            const source = nodeById.get(connection.fromNodeId);
            if (!source || !isCanvasReferenceNode(source, lookupContext)) return;
            const connected = map.get(connection.toNodeId);
            if (connected) connected.push(source);
            else map.set(connection.toNodeId, [source]);
        });
        return map;
    }, [connections, nodeById, nodes]);
    const referenceConnectedNodeIds = useMemo(() => new Set([referencePickerNodeId, ...(referencePickerNodeId ? connectedNodesByNodeId.get(referencePickerNodeId)?.map((node) => node.id) || [] : [])].filter((id): id is string => Boolean(id))), [connectedNodesByNodeId, referencePickerNodeId]);
    const prevVideoFrameOptionsRef = useRef<Map<string, CanvasVideoFrameOption[]>>(new Map());
    const videoFrameOptionsByNodeId = useMemo(() => {
        const map = new Map<string, CanvasVideoFrameOption[]>();
        nodes.forEach((node) => {
            if (node.type !== CanvasNodeType.Video && node.type !== CanvasNodeType.Config) return;
            // 全部输出真实 nodeId + 结构化 slotId，开放有效 ColorGrade 与 MediaConversion 作为视频首尾帧候选项。
            const options = connections.flatMap((connection) => {
                if (connection.toNodeId !== node.id) return [];
                const source = nodeById.get(connection.fromNodeId);
                if (!source) return [];
                if (source.type === CanvasNodeType.ColorGrade) {
                    const baked = readBakedColorGradeMedia(source);
                    const upstream = resolveColorGradeUpstreamVisual(source, nodes, connections);
                    if (!baked && !upstream) return [];
                    return [{
                        nodeId: source.id,
                        label: source.title || "调色节点",
                        previewUrl: baked?.previewUrl || baked?.content || upstream?.visual.previewUrl || upstream?.visual.content || "",
                        storageKey: baked?.storageKey || upstream?.visual.storageKey,
                    }];
                }
                const visuals = extractNodeVisualList(source);
                if (!visuals.length) return [];
                return visuals.map((visual) => ({
                    nodeId: source.id,
                    ...(visual.slotId ? { slotId: visual.slotId } : {}),
                    label:
                        source.type === CanvasNodeType.Character || source.type === CanvasNodeType.Product
                            ? visual.label
                                ? `${source.title || "卡片"} · ${visual.label}`
                                : source.title || "卡片参考图"
                            : source.title || "图片节点",
                    previewUrl: visual.previewUrl || visual.content || "",
                    storageKey: visual.storageKey,
                }));
            });
            map.set(node.id, options);
        });
        const stable = reuseStableMapValues(map, prevVideoFrameOptionsRef.current, sameVideoFrameOptions);
        prevVideoFrameOptionsRef.current = stable;
        return stable;
    }, [connections, nodeById, nodes]);
    const prevVideoResourceOptionsRef = useRef<Map<string, CanvasVideoResourceOption[]>>(new Map());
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
                if (source.type === CanvasNodeType.ColorGrade) {
                    const baked = readBakedColorGradeMedia(source);
                    const upstream = resolveColorGradeUpstreamVisual(source, nodes, connections);
                    if (!baked && !upstream) return [];
                    return [{
                        nodeId: source.id,
                        kind: "image" as const,
                        label,
                        previewUrl: baked?.previewUrl || baked?.content || upstream?.visual.previewUrl || upstream?.visual.content || "",
                        storageKey: baked?.storageKey || upstream?.visual.storageKey,
                    }];
                }
                if (source.type === CanvasNodeType.Character || source.type === CanvasNodeType.Product) {
                    const visuals = extractNodeVisualList(source);
                    const items: CanvasVideoResourceOption[] = visuals.map((visual) => ({
                        nodeId: source.id,
                        ...(visual.slotId ? { slotId: visual.slotId } : {}),
                        kind: "image" as const,
                        label: visual.label ? `${label} · ${visual.label}` : label,
                        previewUrl: visual.previewUrl || visual.content || "",
                        storageKey: visual.storageKey,
                    }));
                    // P0-18：角色卡连入音频/视频节点时，若无图也提供 character 角色项供多角色配音绑定，绑定音色走结构化 audioSlot。
                    if (source.type === CanvasNodeType.Character) {
                        if (!items.length) {
                            items.push({ nodeId: source.id, kind: "character" as const, label });
                        }
                        if (source.metadata?.characterCard?.voiceSampleResourceKey || source.metadata?.characterCard?.voiceSampleUrl) {
                            items.push({
                                nodeId: source.id,
                                audioSlot: CHARACTER_VOICE_AUDIO_SLOT,
                                kind: "audio" as const,
                                label: `${label} · 角色音色`,
                            });
                        }
                    }
                    if (!items.length) {
                        const text = canvasNodePrompt(source);
                        if (text.trim()) items.push({ nodeId: source.id, kind: "text" as const, label, text });
                    }
                    return items;
                }
                const standardVisual = extractNodeVisualList(source)[0];
                if (standardVisual) {
                    return [{
                        nodeId: source.id,
                        kind: "image" as const,
                        label,
                        previewUrl: standardVisual.previewUrl || standardVisual.content || "",
                        storageKey: standardVisual.storageKey,
                    }];
                }
                if (source.type === CanvasNodeType.Video && (source.metadata?.content || source.metadata?.storageKey)) {
                    return [{ nodeId: source.id, kind: "video" as const, label, previewUrl: source.metadata.content, storageKey: source.metadata.storageKey }];
                }
                if (source.type === CanvasNodeType.Audio && (source.metadata?.content || source.metadata?.storageKey)) {
                    return [{ nodeId: source.id, kind: "audio" as const, label }];
                }
                return [];
            });
            map.set(node.id, options);
        });
        const stable = reuseStableMapValues(map, prevVideoResourceOptionsRef.current, sameVideoResourceOptions);
        prevVideoResourceOptionsRef.current = stable;
        return stable;
    }, [connections, nodeById, nodes]);

    return {
        hiddenGroupChildIds,
        hiddenRenderNodeIds,
        visibleNodes,
        visibleNodeIds,
        nodeRenderLODById,
        queryGesturePreview,
        spatialIndex,
        connectionSpatialIndex,
        spatialIndexRef,
        connectionSpatialIndexRef,
        nodeByIdRef,
        visibleConnectionsByIdRef,
        activeTasksQuery,
        minimapNodes,
        nodeById,
        toolbarNode,
        infoNode,
        cropNode,
        outpaintNode,
        audioTrimNode,
        audioTrimTooShort,
        splitNode,
        upscaleNode,
        angleNode,
        lightingNode,
        panoramaConfigNode,
        emotionNode,
        layerDecomposeNode,
        textEditNode,
        contextMenuNode,
        previewNode,
        mediaVersionNode,
        textEditorNode,
        anchorCardEditorNode,
        openDirectorNode,
        videoFrameNode,
        videoSegmentNode,
        videoEnhanceNode,
        videoDepthNode,
        hasMultipleSelectedNodes,
        activeNodeId,
        batchChildCountById,
        groupChildCountById,
        groupCoverNodesById,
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
