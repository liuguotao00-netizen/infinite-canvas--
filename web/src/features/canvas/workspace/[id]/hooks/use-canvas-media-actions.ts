import { useCallback, useEffect } from "react";
import type { CanvasSession } from "./use-canvas-editor";
import { nodeMediaTools } from "../../../editor/media-tools";
import { canvasMediaBaseName } from "../../../media/domain/media";
import { nanoid } from "nanoid";

import { defaultConfig } from "@/shared/lib/model-config-pure";
import { retryCanvasAssetSyncAfterRateLimit } from "@/features/canvas";
import { resolveImageUrl, uploadImage, uploadRemoteImageToServer } from "@/shared/media/image-storage";
import { resolveMediaUrl, uploadRemoteMediaToServer } from "@/shared/media/file-storage";
import { ensureCanvasNodeAsset } from "@/shared/runtime-bridge";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { NODE_STATUS_SUCCESS, IMAGE_PROMPT_REVERSE_PRESET } from "../canvas-page-shared";import { audioExtension, createCanvasNode, syncAssistantReferences } from "../../utils/canvas-node-helpers";
import { runWithCanvasChangeOrigin } from "@/features/canvas/services/canvas-change-context";
import { isCanvasImageNodeType } from "../../utils/canvas-panorama";
import { NODE_DEFAULT_SIZE } from "@/features/canvas/editor/node-registry";
import type { CanvasPageState } from "./use-canvas-page-state";

type CanvasMediaActionsDeps = Pick<CanvasPageState,
    | "message"
    | "containerRef"
    | "previewNodeId" | "setPreviewNodeId" | "readCurrentProject"
    | "uploadingMediaNodeIdsRef"
    | "uploadingImageNodeIdsRef"
    | "effectiveConfig"
    | "nodesRef"
    | "nodes"
    | "setNodes"
    | "setConnections"
    | "commitProjectPatch"
    | "setChatSessions"
    | "size"
    | "setSelectedNodeIds"
    | "setSelectedConnectionId"
    | "setContextMenu"
    | "setDialogNodeId"
    | "connectionsRef"
    | "projectId"
>;

/** 下载、截帧、上传云存储、保存素材与反推提示词等媒体动作。 */
export function useCanvasMediaActions(page: CanvasMediaActionsDeps, { editor, media, signal }: CanvasSession) {
    const { previewNodeId, setPreviewNodeId, readCurrentProject, nodes } = page;
    const getBatchGroupNodes = useCallback((node: CanvasNodeData) => {
        const rootId = node.metadata?.batchRootId || (node.metadata?.isBatchRoot && node.id);
        return rootId ? nodes.filter((item) => item.metadata?.batchRootId === rootId && isCanvasImageNodeType(item.type) && nodeMediaTools(item).preview) : [node];
    }, [nodes]);
    useEffect(() => {
        if (!previewNodeId) return;
        const onKey = (event: KeyboardEvent) => {
            const node = nodes.find((item) => item.id === previewNodeId);
            if (!node || !["Escape", "ArrowLeft", "ArrowRight"].includes(event.key)) return;
            event.preventDefault();
            if (event.key === "Escape") return setPreviewNodeId(null);
            const group = getBatchGroupNodes(node);
            const index = Math.max(0, group.findIndex((item) => item.id === (node.metadata?.primaryImageId || node.id)));
            const next = group[index + (event.key === "ArrowLeft" ? -1 : 1)];
            if (next) setPreviewNodeId(next.id);
        };
        window.addEventListener("keydown", onKey);
        return () => window.removeEventListener("keydown", onKey);
    }, [previewNodeId, nodes, getBatchGroupNodes, setPreviewNodeId]);

    const currentSource = useCallback((source: CanvasNodeData) => {
        if (signal.aborted) return;
        const item = readCurrentProject()?.nodes.find((node) => node.id === source.id);
        if (item && item.type === source.type && !item.metadata?.locked && item.metadata?.content === source.metadata?.content && item.metadata?.storageKey === source.metadata?.storageKey) return item;
    }, [signal, readCurrentProject]);
    const { message, uploadingMediaNodeIdsRef, uploadingImageNodeIdsRef, effectiveConfig, nodesRef, setNodes, commitProjectPatch, setChatSessions, setSelectedNodeIds, setSelectedConnectionId, setContextMenu, setDialogNodeId, connectionsRef, projectId } = page;

    const downloadNodeImage = useCallback((node: CanvasNodeData) => {
        void media
            .download(node, { projectTitle: readCurrentProject()?.title })
            .catch((error) => message.error(error instanceof Error ? error.message : "下载失败"));
    }, [media, message, readCurrentProject]);

    const uploadNodeMediaToCloud = useCallback(async (node: CanvasNodeData) => {
        if ((node.type !== CanvasNodeType.Video && node.type !== CanvasNodeType.Audio) || !(node.metadata?.content || node.metadata?.storageKey) || node.metadata.storageKey?.startsWith("resource:") || uploadingMediaNodeIdsRef.current.has(node.id)) return;
        uploadingMediaNodeIdsRef.current.add(node.id);
        const isAudio = node.type === CanvasNodeType.Audio;
        const mediaName = isAudio ? "音频" : "视频";
        const hideLoading = message.loading(`正在上传${mediaName}至云存储...`, 0);
        try {
            const mediaUrl = await resolveMediaUrl(node.metadata.storageKey, node.metadata.content);
            const filename = `${canvasMediaBaseName(node)}.${isAudio ? audioExtension(node.metadata.mimeType) : "mp4"}`;
            const uploaded = await uploadRemoteMediaToServer(mediaUrl, filename);
            const current = currentSource(node);
            if (!current) return;
            const uploadedNode: CanvasNodeData = {
                ...current,
                metadata: {
                    ...current.metadata,
                    content: uploaded.url,
                    storageKey: uploaded.storageKey,
                    bytes: uploaded.bytes,
                    mimeType: uploaded.mimeType,
                    naturalWidth: uploaded.width || node.metadata?.naturalWidth,
                    naturalHeight: uploaded.height || node.metadata?.naturalHeight,
                },
            };
            setNodes((nodes) => nodes.some((item) => item.id === node.id && item.metadata?.content === node.metadata?.content && item.metadata?.storageKey === node.metadata?.storageKey) ? nodes.map((item) => (item.id === node.id ? { ...uploadedNode } : item)) : nodes);
            message.success(`${mediaName}已上传至云存储`);
        } catch (error) {
            const errorMessage = error instanceof Error ? error.message : "";
            if (errorMessage.includes("服务端对象存储未启用")) {
                message.error("未添加云存储");
            } else {
                message.error(errorMessage || `${mediaName}上传失败`);
            }
        } finally {
            hideLoading();
            uploadingMediaNodeIdsRef.current.delete(node.id);
        }
    }, [message, projectId]);

    const uploadNodeImageToCloud = useCallback(async (node: CanvasNodeData) => {
        if (!isCanvasImageNodeType(node.type) || !(node.metadata?.content || node.metadata?.storageKey) || node.metadata.storageKey?.startsWith("resource:") || uploadingImageNodeIdsRef.current.has(node.id)) return;
        uploadingImageNodeIdsRef.current.add(node.id);
        const hideLoading = message.loading("正在上传图片至云存储...", 0);
        try {
            const imageUrl = await resolveImageUrl(node.metadata.storageKey, node.metadata.content);
            const uploaded = await uploadRemoteImageToServer(imageUrl, canvasMediaBaseName(node), node.metadata.mimeType);
            const current = currentSource(node);
            if (!current) return;
            const uploadedNode: CanvasNodeData = {
                ...current,
                metadata: {
                    ...current.metadata,
                    content: uploaded.url,
                    storageKey: uploaded.storageKey,
                    bytes: uploaded.bytes,
                    mimeType: uploaded.mimeType,
                    naturalWidth: uploaded.width || node.metadata?.naturalWidth,
                    naturalHeight: uploaded.height || node.metadata?.naturalHeight,
                },
            };
            setNodes((nodes) => nodes.some((item) => item.id === node.id && item.metadata?.content === node.metadata?.content && item.metadata?.storageKey === node.metadata?.storageKey) ? nodes.map((item) => (item.id === node.id ? { ...uploadedNode } : item)) : nodes);
            setChatSessions((sessions) => syncAssistantReferences(sessions, [uploadedNode], false, node));
            message.success("图片已上传至云存储");
        } catch (error) {
            const errorMessage = error instanceof Error ? error.message : "";
            if (errorMessage.includes("服务端对象存储未启用")) {
                message.error("未添加云存储");
            } else {
                message.error(errorMessage || "图片上传失败");
            }
        } finally {
            hideLoading();
            uploadingImageNodeIdsRef.current.delete(node.id);
        }
    }, [message, projectId]);

    const saveNodeAsset = useCallback(
        async (node: CanvasNodeData) => {
            try {
                const stored = node.type === CanvasNodeType.Image && !node.metadata?.storageKey && node.metadata?.content?.startsWith("blob:")
                    ? await uploadImage(node.metadata.content, { localOnly: true })
                    : null;
                const working: CanvasNodeData = stored
                    ? {
                        ...node,
                        metadata: {
                            ...node.metadata,
                            content: stored.url,
                            storageKey: stored.storageKey,
                            bytes: stored.bytes,
                            mimeType: stored.mimeType,
                            naturalWidth: stored.width || node.metadata?.naturalWidth,
                            naturalHeight: stored.height || node.metadata?.naturalHeight,
                        },
                    }
                    : node;
                if (!currentSource(node)) return;
                const taskId = working.metadata?.taskId;
                const result = await retryCanvasAssetSyncAfterRateLimit(() =>
                    ensureCanvasNodeAsset({
                        canvasId: projectId,
                        node: working,
                        source: taskId ? "canvas-generation" : "canvas-manual",
                        taskId, signal,
                    }), { signal },
                );
                if (!currentSource(node)) return;
                runWithCanvasChangeOrigin({ kind: "asset-repair" }, () => setNodes((current) =>
                    current.map((item) =>
                        item.id === node.id
                            ? { ...item, metadata: { ...item.metadata, ...working.metadata, assetId: result.assetId } }
                            : item,
                    ),
                ));
                message.success(result.created ? "已加入我的素材" : "素材已在库中");
                if (result.syncPending) message.info("已保存到本地，云端同步稍后完成");
            } catch (error) {
                message.error(error instanceof Error ? error.message : "加入素材失败");
            }
        },
        [message, projectId],
    );

    const createImageReversePromptNodes = useCallback(
        (node: CanvasNodeData) => {
            if (!isCanvasImageNodeType(node.type) || !(node.metadata?.content || node.metadata?.storageKey)) {
                message.warning("图片节点为空，无法反推提示词");
                return;
            }

            const gap = 96;
            const textSpec = NODE_DEFAULT_SIZE[CanvasNodeType.Text];
            const configSpec = NODE_DEFAULT_SIZE[CanvasNodeType.Config];
            const centerY = node.position.y + node.height / 2;
            const textNode = {
                ...createCanvasNode(
                    CanvasNodeType.Text,
                    { x: node.position.x + node.width + gap + textSpec.width / 2, y: centerY },
                    { content: IMAGE_PROMPT_REVERSE_PRESET, prompt: IMAGE_PROMPT_REVERSE_PRESET, status: NODE_STATUS_SUCCESS, fontSize: 14 },
                ),
                title: "反推提示词",
            };
            const configNode = {
                ...createCanvasNode(
                    CanvasNodeType.Config,
                    { x: textNode.position.x + textNode.width + gap + configSpec.width / 2, y: centerY },
                    {
                        generationMode: "text",
                        model: effectiveConfig.textModel || effectiveConfig.model || defaultConfig.textModel,
                        count: 1,
                        composerContent: `参考图片：@[node:${node.id}]\n任务说明：@[node:${textNode.id}]`,
                    },
                ),
                title: "反推提示词配置",
            };

            commitProjectPatch({
                nodes: [...nodesRef.current, textNode, configNode],
                connections: [
                    ...connectionsRef.current,
                    { id: nanoid(), fromNodeId: node.id, toNodeId: configNode.id },
                    { id: nanoid(), fromNodeId: textNode.id, toNodeId: configNode.id },
                ],
            });
            setSelectedNodeIds(new Set([configNode.id]));
            setSelectedConnectionId(null);
            setDialogNodeId(configNode.id);
            setContextMenu(null);
        },
        [effectiveConfig.model, effectiveConfig.textModel, message],
    );

    return {
        getBatchGroupNodes,
        downloadNodeImage,
        uploadNodeMediaToCloud,
        uploadNodeImageToCloud,
        saveNodeAsset,
        createImageReversePromptNodes,
    };
}

export type CanvasMediaActionsModel = ReturnType<typeof useCanvasMediaActions>;
