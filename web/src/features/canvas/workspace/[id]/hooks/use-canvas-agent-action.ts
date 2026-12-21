"use client";

import { useCallback } from "react";
import { nanoid } from "nanoid";

import { catalogVideoCapability } from "@/shared/lib/catalog-capability";
import { resolvedMediaConfig } from "@/shared/lib/media-settings";
import { useCanvasStore } from "@/features/canvas";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type CanvasNodeMetadata, type Position } from "@/shared/types/canvas";
import type { CanvasAgentAction, CanvasAgentToolResult } from "../../agent/canvas-agent-tools";
import { buildCanvasAgentContext } from "../../agent/canvas-agent-context";
import type { CanvasAgentState } from "@/shared/types/canvas";
import type { CanvasNodeGenerationMode } from "../../components/canvas-node-prompt-panel";
import { metadataFromConfig } from "@/features/canvas/lib/generation-contract";
import { canvasRecoverableTaskId, canvasAgentNodeSummary, canvasAgentTaskSummary, canvasAgentVideoDurationHint, validateCanvasAgentVideoSeconds } from "../../utils/canvas-agent-summaries";
import { applyNodeConfigPatch, createCanvasNode } from "../../utils/canvas-node-helpers";
import { nodeSizeFromRatio } from "../../utils/canvas-node-size";

import { isCanvasImageNodeType } from "../../utils/canvas-panorama";
import { NODE_STATUS_ERROR, NODE_STATUS_SUCCESS, AGENT_PRIMARY_SCRIPT_NODE_SIZE, VIDEO_NODE_MAX_HEIGHT, VIDEO_NODE_MAX_WIDTH } from "../canvas-page-shared";
import { runCanvasAgentQueryAction } from "./canvas-agent-action-query";
import type { CanvasPageState } from "./use-canvas-page-state";
import type { useCanvasViewport } from "./use-canvas-viewport";
import type { useCanvasNodeActions } from "./use-canvas-node-actions";
import type { useCanvasNodeTasks } from "./use-canvas-node-tasks";
import { consumeGenerationTaskAgent } from "@/shared/runtime-bridge";
import { buildGenerationConfig } from "../../canvas-generation-task-sync";
import { getNodeSpec } from "../../constants";

type CanvasAgentActionDeps = Pick<CanvasPageState,
    | "message"
    | "config"
    | "isAiConfigReady"
    | "updateProject"
    | "renameProject"
    | "currentProject"
    | "nodesRef"
    | "nodes"
    | "setNodes"
    | "connections"
    | "setConnections"
    | "size"
    | "selectedNodeIds"
    | "setSelectedNodeIds"
    | "setSelectedConnectionId"
    | "resolvedAgentConfig"
    | "agentEffectiveConfig"
    | "connectionsRef"
    | "selectedNodeIdsRef"
    | "projectId"
>;
type CanvasAgentActionExtras = {
    handleGenerateNode: ReturnType<typeof useCanvasNodeTasks>["executeGeneration"];
    getCanvasCenter: ReturnType<typeof useCanvasViewport>["getCanvasCenter"];
    deleteNodes: ReturnType<typeof useCanvasNodeActions>["deleteNodes"];
    deleteConnection: ReturnType<typeof useCanvasNodeActions>["deleteConnection"];
    createGroupFromSelection: ReturnType<typeof useCanvasNodeActions>["createGroupFromSelection"];
};

/** 画布 Agent 上下文构建与工具动作执行（查询委托给 canvas-agent-action-query）。 */
export function useCanvasAgentAction(page: CanvasAgentActionDeps, extras: CanvasAgentActionExtras) {
    const { isAiConfigReady, updateProject, renameProject, currentProject, nodesRef, setNodes, setConnections, setSelectedNodeIds, setSelectedConnectionId, resolvedAgentConfig, agentEffectiveConfig, connectionsRef, selectedNodeIdsRef, projectId } = page;
    const { handleGenerateNode, getCanvasCenter, deleteNodes, deleteConnection, createGroupFromSelection } = extras;

const getCanvasAgentContext = useCallback(
    (agentState: CanvasAgentState) =>
        buildCanvasAgentContext({
            projectId,
            projectTitle: currentProject?.title || "未命名画布",
            nodes: nodesRef.current,
            connections: connectionsRef.current,
            selectedNodeIds: selectedNodeIdsRef.current,
            config: agentEffectiveConfig,
            autoGenerateMedia: resolvedAgentConfig.autoGenerateMedia,
            agentState,
        }),
    [agentEffectiveConfig, currentProject?.title, projectId, resolvedAgentConfig.autoGenerateMedia],
);

const executeCanvasAgentAction = useCallback(
    async (action: CanvasAgentAction, messageReferenceNodeIds: string[], signal?: AbortSignal): Promise<CanvasAgentToolResult> => {
        const args = action.arguments;
        const stringValue = (key: string) => (typeof args[key] === "string" ? (args[key] as string).trim() : "");
        const stringValues = (key: string) =>
            Array.isArray(args[key])
                ? [...new Set((args[key] as unknown[]).filter((value): value is string => typeof value === "string").map((value) => value.trim()).filter(Boolean))]
                : [];
        const getNode = (nodeId: string) => nodesRef.current.find((node) => node.id === nodeId);
        const missingNodeResult = (nodeId: string): CanvasAgentToolResult => ({ ok: false, code: "node_not_found", message: "找不到节点 " + nodeId });
        const validateNodeIds = (nodeIds: string[]) => nodeIds.find((nodeId) => !getNode(nodeId)) || "";
        const selectOnly = (nodeId: string) => {
            const nextSelection = new Set([nodeId]);
            selectedNodeIdsRef.current = nextSelection;
            setSelectedNodeIds(nextSelection);
            setSelectedConnectionId(null);
        };
        const commitNodes = (nextNodes: CanvasNodeData[]) => {
            nodesRef.current = nextNodes;
            setNodes(nextNodes);
        };
        const commitConnections = (nextConnections: CanvasConnection[]) => {
            connectionsRef.current = nextConnections;
            setConnections(nextConnections);
        };
        const nextNodeCenter = (type: CanvasNodeType, sourceNodes: CanvasNodeData[], sizeOverride?: { width: number; height: number }) => {
            const spec = sizeOverride ? { ...getNodeSpec(type), ...sizeOverride } : getNodeSpec(type);
            const gapX = 72;
            const gapY = 72;
            const columns = 3;
            const fallbackNodes = nodesRef.current.filter(
                (node) =>
                    node.type !== CanvasNodeType.Group &&
                    node.type !== CanvasNodeType.Config &&
                    node.type !== CanvasNodeType.Director &&
                    !node.metadata?.groupId &&
                    !node.metadata?.excludeUpstreamText,
            );
            const candidates = sourceNodes.length ? sourceNodes : fallbackNodes;
            const source = candidates.length
                ? candidates.reduce((rightmost, node) => (node.position.x + node.width > rightmost.position.x + rightmost.width ? node : rightmost))
                : null;
            const canvasCenter = getCanvasCenter();
            const startX = source ? source.position.x + source.width + 96 + spec.width / 2 : canvasCenter.x;
            const startY = source ? source.position.y + spec.height / 2 : canvasCenter.y;
            const collides = (x: number, y: number) => {
                const left = x - spec.width / 2;
                const right = x + spec.width / 2;
                const top = y - spec.height / 2;
                const bottom = y + spec.height / 2;
                return nodesRef.current.some(
                    (node) =>
                        left < node.position.x + node.width + gapX &&
                        right + gapX > node.position.x &&
                        top < node.position.y + node.height + gapY &&
                        bottom + gapY > node.position.y,
                );
            };
            const maxSlots = Math.max(30, (nodesRef.current.length + 1) * columns * 2);

            for (let slot = 0; slot < maxSlots; slot += 1) {
                const x = startX + (slot % columns) * (spec.width + gapX);
                const y = startY + Math.floor(slot / columns) * (spec.height + gapY);
                if (!collides(x, y)) return { x, y };
            }

            return {
                x: startX,
                y: Math.max(canvasCenter.y, ...nodesRef.current.map((node) => node.position.y + node.height + gapY + spec.height / 2)),
            };
        };

        const isAgentWriteAction = action.name === "generate_image" || action.name === "edit_image" || action.name === "generate_video" || action.name === "generate_audio" || action.name === "create_text_node" || action.name === "update_text_node" || action.name === "update_node" || action.name === "delete_node" || action.name === "create_connection" || action.name === "delete_connection" || action.name === "create_group" || action.name === "arrange_nodes";
        const autoTitlePending = useCanvasStore.getState().projects.find((project) => project.id === projectId)?.autoTitlePending === true;
        if (autoTitlePending && action.name !== "create_primary_script_node" && isAgentWriteAction) {
            updateProject(projectId, { autoTitlePending: false });
        }

        try {
            const queryResult = await runCanvasAgentQueryAction(
                { projectId, projectTitle: currentProject?.title || "未命名画布", nodesRef, connectionsRef, selectedNodeIdsRef, agentEffectiveConfig, resolvedAgentConfig },
                action,
                signal,
            );
            if (queryResult) return queryResult;

            if (action.name === "create_primary_script_node" || action.name === "create_text_node") {
                const sourceNodeIds = stringValues("sourceNodeIds");
                const missingNodeId = validateNodeIds(sourceNodeIds);
                if (missingNodeId) return missingNodeResult(missingNodeId);
                const sourceNodes = sourceNodeIds.map((nodeId) => getNode(nodeId)!);
                const content = stringValue("content");
                const nodeSize = action.name === "create_primary_script_node" ? AGENT_PRIMARY_SCRIPT_NODE_SIZE : undefined;
                const nodeCenter = nextNodeCenter(CanvasNodeType.Text, sourceNodes, nodeSize);
                const node = createCanvasNode(CanvasNodeType.Text, nodeCenter, {
                    content,
                    prompt: content,
                    status: NODE_STATUS_SUCCESS,
                });
                if (nodeSize) {
                    node.position = { x: nodeCenter.x - nodeSize.width / 2, y: nodeCenter.y - nodeSize.height / 2 };
                    node.width = nodeSize.width;
                    node.height = nodeSize.height;
                }
                node.title = stringValue("title") || content.slice(0, 32) || "文本";
                const createdConnections = sourceNodeIds.map((sourceNodeId) => ({ id: nanoid(), fromNodeId: sourceNodeId, toNodeId: node.id }));
                commitNodes([...nodesRef.current, node]);
                commitConnections([...connectionsRef.current, ...createdConnections]);
                selectOnly(node.id);
                const projectTitle = stringValue("projectTitle");
                if (action.name === "create_primary_script_node" && autoTitlePending) {
                    renameProject(projectId, projectTitle);
                }
                return { ok: true, nodeId: node.id, connectionIds: createdConnections.map((connection) => connection.id), node: canvasAgentNodeSummary(node) };
            }

            if (action.name === "update_text_node") {
                const nodeId = stringValue("nodeId");
                const node = getNode(nodeId);
                if (!node) return missingNodeResult(nodeId);
                if (node.type !== CanvasNodeType.Text) return { ok: false, code: "invalid_node_type", message: "只能用 update_text_node 修改文本节点" };
                const title = stringValue("title");
                const content = stringValue("content");
                const nextNodes = nodesRef.current.map((item) =>
                    item.id === nodeId
                        ? {
                            ...item,
                            title: title || item.title,
                            metadata: content ? { ...item.metadata, content, prompt: content, status: NODE_STATUS_SUCCESS, errorDetails: undefined } : item.metadata,
                        }
                        : item,
                );
                commitNodes(nextNodes);
                return { ok: true, nodeId, node: canvasAgentNodeSummary(nextNodes.find((item) => item.id === nodeId)!) };
            }

            if (action.name === "update_node") {
                const nodeId = stringValue("nodeId");
                if (!getNode(nodeId)) return missingNodeResult(nodeId);
                const nextNodes = nodesRef.current.map((node) => (node.id === nodeId ? { ...node, title: stringValue("title") || node.title } : node));
                commitNodes(nextNodes);
                return { ok: true, nodeId, node: canvasAgentNodeSummary(nextNodes.find((node) => node.id === nodeId)!) };
            }

            if (action.name === "delete_node") {
                const nodeId = stringValue("nodeId");
                if (!getNode(nodeId)) return missingNodeResult(nodeId);
                const beforeNodeIds = nodesRef.current.map((node) => node.id);
                deleteNodes(new Set([nodeId]));
                const remainingNodeIds = new Set(nodesRef.current.map((node) => node.id));
                return { ok: true, deletedNodeIds: beforeNodeIds.filter((id) => !remainingNodeIds.has(id)) };
            }

            if (action.name === "create_connection") {
                const fromNodeId = stringValue("fromNodeId");
                const toNodeId = stringValue("toNodeId");
                const fromNode = getNode(fromNodeId);
                const toNode = getNode(toNodeId);
                if (!fromNode) return missingNodeResult(fromNodeId);
                if (!toNode) return missingNodeResult(toNodeId);
                if (fromNodeId === toNodeId) return { ok: false, code: "self_connection", message: "节点不能连接到自身" };
                if (fromNode.type === CanvasNodeType.Config && toNode.type === CanvasNodeType.Config) {
                    return { ok: false, code: "invalid_connection", message: "配置节点之间不能连接" };
                }
                const existing = connectionsRef.current.find((connection) => connection.fromNodeId === fromNodeId && connection.toNodeId === toNodeId);
                if (existing) return { ok: true, connectionId: existing.id, alreadyExists: true };
                const connection = { id: nanoid(), fromNodeId, toNodeId };
                commitConnections([...connectionsRef.current, connection]);
                return { ok: true, connectionId: connection.id };
            }

            if (action.name === "delete_connection") {
                const connectionId = stringValue("connectionId");
                if (!connectionsRef.current.some((connection) => connection.id === connectionId)) {
                    return { ok: false, code: "connection_not_found", message: "找不到连线 " + connectionId };
                }
                deleteConnection(connectionId);
                return { ok: true, deletedConnectionId: connectionId };
            }

            if (action.name === "create_group") {
                const nodeIds = stringValues("nodeIds");
                const missingNodeId = validateNodeIds(nodeIds);
                if (missingNodeId) return missingNodeResult(missingNodeId);
                const groupId = createGroupFromSelection(nodeIds);
                if (!groupId) return { ok: false, code: "invalid_group", message: "分组至少需要两个未分组的普通节点" };
                const title = stringValue("title");
                if (title) {
                    const nextNodes = nodesRef.current.map((node) => (node.id === groupId ? { ...node, title } : node));
                    commitNodes(nextNodes);
                }
                return { ok: true, groupId, nodeIds };
            }

            if (action.name === "arrange_nodes") {
                const requestedIds = stringValues("nodeIds");
                const missingNodeId = validateNodeIds(requestedIds);
                if (missingNodeId) return missingNodeResult(missingNodeId);
                const targetNodes = requestedIds.length
                    ? requestedIds.map((nodeId) => getNode(nodeId)!)
                    : nodesRef.current.filter((node) => !node.metadata?.groupId && !node.metadata?.batchRootId);
                if (!targetNodes.length) return { ok: true, arrangedNodeIds: [] };
                const startX = Math.min(...targetNodes.map((node) => node.position.x));
                const startY = Math.min(...targetNodes.map((node) => node.position.y));
                const positions = new Map<string, Position>();
                let x = startX;
                let y = startY;
                let rowHeight = 0;
                targetNodes.forEach((node, index) => {
                    if (index > 0 && index % 4 === 0) {
                        x = startX;
                        y += rowHeight + 72;
                        rowHeight = 0;
                    }
                    positions.set(node.id, { x, y });
                    x += node.width + 72;
                    rowHeight = Math.max(rowHeight, node.height);
                });
                targetNodes
                    .filter((node) => node.type === CanvasNodeType.Group)
                    .forEach((group) => {
                        const groupPosition = positions.get(group.id);
                        if (!groupPosition) return;
                        const offsetX = groupPosition.x - group.position.x;
                        const offsetY = groupPosition.y - group.position.y;
                        nodesRef.current
                            .filter((node) => node.metadata?.groupId === group.id && !positions.has(node.id))
                            .forEach((node) => positions.set(node.id, { x: node.position.x + offsetX, y: node.position.y + offsetY }));
                    });
                const nextNodes = nodesRef.current.map((node) => (positions.has(node.id) ? { ...node, position: positions.get(node.id)! } : node));
                commitNodes(nextNodes);
                return { ok: true, arrangedNodeIds: targetNodes.map((node) => node.id) };
            }

            if (action.name === "generate_image" || action.name === "edit_image" || action.name === "generate_video" || action.name === "generate_audio") {
                const mode: CanvasNodeGenerationMode = action.name === "generate_video" ? "video" : action.name === "generate_audio" ? "audio" : "image";
                const targetType = mode === "video" ? CanvasNodeType.Video : mode === "audio" ? CanvasNodeType.Audio : CanvasNodeType.Image;
                const sourceNodeIds = Object.prototype.hasOwnProperty.call(args, "sourceNodeIds")
                    ? stringValues("sourceNodeIds")
                    : messageReferenceNodeIds;
                const missingNodeId = validateNodeIds(sourceNodeIds);
                if (missingNodeId) return missingNodeResult(missingNodeId);
                const sourceNodes = sourceNodeIds.map((nodeId) => getNode(nodeId)!);
                if (action.name === "edit_image" && !sourceNodes.some((node) => isCanvasImageNodeType(node.type) && Boolean(node.metadata?.content))) {
                    return { ok: false, code: "image_reference_required", message: "图片编辑需要至少一个已有内容的图片节点" };
                }

                let generationConfig = buildGenerationConfig(agentEffectiveConfig, undefined, mode);
                const requestedVideoSize = stringValue("size");
                if (mode === "video" && requestedVideoSize) {
                    const videoCapability = catalogVideoCapability(generationConfig, generationConfig.model, generationConfig.videoChannelId || generationConfig.activeChannelId);
                    const supportedRatios = videoCapability?.ratios || [];
                    if (supportedRatios.length && !supportedRatios.includes(requestedVideoSize)) {
                        return { ok: false, code: "unsupported_size", message: `当前视频模型不支持画幅 ${requestedVideoSize}`, supported: supportedRatios };
                    }
                    generationConfig = resolvedMediaConfig({ ...generationConfig, size: requestedVideoSize, videoSize: requestedVideoSize }, "video");
                }
                if (!generationConfig.model || !isAiConfigReady(generationConfig, generationConfig.model)) {
                    return { ok: false, code: "model_not_configured", message: "请先在全局配置中完成" + (mode === "video" ? "视频" : mode === "audio" ? "音频" : "图片") + "模型配置" };
                }

                const prompt = stringValue("prompt");
                const seconds = mode === "video" ? (typeof args.seconds === "number" ? args.seconds : Number(generationConfig.videoSeconds)) : undefined;
                if (mode === "video") {
                    const durationError = validateCanvasAgentVideoSeconds(generationConfig, generationConfig.model, seconds as number);
                    if (durationError) return { ok: false, code: "unsupported_duration", message: durationError, supported: canvasAgentVideoDurationHint(generationConfig, generationConfig.model) };
                }
                const metadata: CanvasNodeMetadata = {
                    ...metadataFromConfig(mode, prompt, generationConfig),
                    excludeUpstreamText: true,
                    status: "idle",
                };
                const layoutSourceNodes = mode === "image" ? [] : mode === "video" ? nodesRef.current.filter((node) => !node.metadata?.groupId && (node.type === CanvasNodeType.Text || isCanvasImageNodeType(node.type) || node.type === CanvasNodeType.Group)) : sourceNodes;
                const videoSize = mode === "video" && typeof generationConfig.size === "string"
                    ? nodeSizeFromRatio(generationConfig.size, VIDEO_NODE_MAX_WIDTH, VIDEO_NODE_MAX_HEIGHT) ?? undefined
                    : undefined;
                let node = createCanvasNode(targetType, nextNodeCenter(targetType, layoutSourceNodes, videoSize), metadata);
                const agentPatch: Partial<CanvasNodeMetadata> = {};
                if (stringValue("size")) agentPatch.size = stringValue("size");
                if (mode === "image" && typeof args.count === "number") agentPatch.count = Math.max(1, Math.floor(args.count));
                if (mode === "video") {
                    agentPatch.size = generationConfig.size;
                    agentPatch.vquality = generationConfig.vquality;
                    agentPatch.seconds = String(seconds);
                    if (typeof args.generateAudio === "boolean") agentPatch.generateAudio = String(args.generateAudio);
                }
                if (mode === "audio") {
                    if (stringValue("voice")) agentPatch.audioVoice = stringValue("voice");
                    if (stringValue("instructions")) agentPatch.audioInstructions = stringValue("instructions");
                }
                if (Object.keys(agentPatch).length) node = applyNodeConfigPatch(node, agentPatch);
                const continuationId = nanoid();
                node = { ...node, metadata: { ...node.metadata, agentGenerationContinuation: continuationId } };
                const explicitTitle = stringValue("title");
                node.title = explicitTitle || prompt.slice(0, 32) || (mode === "video" ? "视频" : mode === "audio" ? "音频" : "图片");
                if (explicitTitle) node = { ...node, metadata: { ...node.metadata, manualTitle: true } };
                const createdConnections = sourceNodeIds.map((sourceNodeId) => ({ id: nanoid(), fromNodeId: sourceNodeId, toNodeId: node.id }));
                commitNodes([...nodesRef.current, node]);
                commitConnections([...connectionsRef.current, ...createdConnections]);
                selectOnly(node.id);

                if (!resolvedAgentConfig.autoGenerateMedia) {
                    return {
                        ok: true,
                        message: "媒体节点已创建并完成参数配置，尚未提交生成",
                        submitted: false,
                        nodeId: node.id,
                        createdNodeIds: [node.id],
                        connectionIds: createdConnections.map((connection) => connection.id),
                        type: node.type,
                        status: "idle",
                    };
                }

                await handleGenerateNode(node.id, mode, prompt);
                await new Promise<void>((resolve) => setTimeout(resolve, 0));
                const generatedNode = getNode(node.id) || node;
                const createdNodeIds = [
                    node.id,
                    ...connectionsRef.current.filter((connection) => connection.fromNodeId === node.id).map((connection) => connection.toNodeId),
                ].filter((nodeId, index, values) => values.indexOf(nodeId) === index && Boolean(getNode(nodeId)));
                const task = canvasAgentTaskSummary(generatedNode);
                const generationTaskId = canvasRecoverableTaskId(generatedNode);
                if (generatedNode.metadata?.status === NODE_STATUS_ERROR) {
                    return {
                        ok: false,
                        code: "generation_failed",
                        message: generatedNode.metadata.errorDetails || "生成失败",
                        nodeId: node.id,
                        createdNodeIds,
                        connectionIds: createdConnections.map((connection) => connection.id),
                        ...task,
                    };
                }
                if (generationTaskId && generatedNode.metadata?.agentGenerationContinuation) {
                    try {
                        await consumeGenerationTaskAgent(
                            {
                                id: generationTaskId,
                                status: "succeeded",
                                prompt,
                                outputs: generatedNode.metadata.assetId
                                    ? [{
                                        outputIndex: 0,
                                        mediaType: mode,
                                        storageKey: generatedNode.metadata.storageKey,
                                        materializedAssetId: generatedNode.metadata.assetId,
                                        url: generatedNode.metadata.content,
                                    }]
                                    : undefined,
                            },
                            generatedNode.metadata.agentGenerationContinuation,
                            async () => undefined,
                        );
                    } catch (error) {
                        if (error instanceof DOMException && error.name === "AbortError") throw error;
                        if (!getNode(node.id)?.metadata?.assetId) throw error;
                    }
                }
                const finishedNode = getNode(node.id) || generatedNode;
                if (!finishedNode.metadata?.assetId) {
                    return {
                        ok: false,
                        code: "generation_failed",
                        message: "生成结果没有写入素材库",
                        nodeId: node.id,
                        createdNodeIds,
                        connectionIds: createdConnections.map((connection) => connection.id),
                        ...canvasAgentTaskSummary(finishedNode),
                    };
                }
                return {
                    ok: true,
                    submitted: true,
                    nodeId: node.id,
                    createdNodeIds,
                    connectionIds: createdConnections.map((connection) => connection.id),
                    ...canvasAgentTaskSummary(finishedNode),
                };
            }

            return { ok: false, code: "unsupported_tool", message: "未实现工具 " + action.name };
        } catch (error) {
            return { ok: false, code: "tool_error", message: error instanceof Error ? error.message : "画布工具执行失败" };
        }
    },
    [agentEffectiveConfig, createGroupFromSelection, currentProject?.title, deleteConnection, deleteNodes, getCanvasCenter, handleGenerateNode, isAiConfigReady, projectId, renameProject, resolvedAgentConfig.autoGenerateMedia, updateProject],
);

    return {
        getCanvasAgentContext,
        executeCanvasAgentAction,
    };
}

export type CanvasAgentActionModel = ReturnType<typeof useCanvasAgentAction>;
