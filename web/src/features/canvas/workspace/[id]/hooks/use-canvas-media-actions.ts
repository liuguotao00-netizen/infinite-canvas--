"use client";

import { useCallback } from "react";
import { nanoid } from "nanoid";
import { saveAs } from "file-saver";

import { defaultConfig } from "@/shared/lib/model-config-pure";
import { retryCanvasAssetSyncAfterRateLimit } from "@/features/canvas";
import { downloadGeneratedImage, resolveImageUrl, uploadImage, uploadRemoteImageToServer } from "@/shared/media/image-storage";
import { resolveMediaUrl, uploadRemoteMediaToServer } from "@/shared/media/file-storage";
import { ensureCanvasNodeAsset } from "@/shared/runtime-bridge";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { VIDEO_NODE_MAX_HEIGHT, VIDEO_NODE_MAX_WIDTH, NODE_STATUS_SUCCESS, IMAGE_PROMPT_REVERSE_PRESET } from "../canvas-page-shared";
import { audioExtension, createCanvasNode, imageMetadata, syncAssistantReferences } from "../../utils/canvas-node-helpers";
import { isCanvasImageNodeType } from "../../utils/canvas-panorama";
import { NODE_DEFAULT_SIZE } from "../../constants";
import { fitNodeSize } from "../../utils/canvas-node-size";
import { captureVideoFrame, type VideoFramePosition } from "../../utils/canvas-video-frame";
import type { CanvasPageState } from "./use-canvas-page-state";

type CanvasMediaActionsDeps = Pick<CanvasPageState,
    | "message"
    | "containerRef"
    | "uploadingMediaNodeIdsRef"
    | "uploadingImageNodeIdsRef"
    | "effectiveConfig"
    | "nodesRef"
    | "nodes"
    | "setNodes"
    | "setConnections"
    | "setChatSessions"
    | "size"
    | "setSelectedNodeIds"
    | "setSelectedConnectionId"
    | "setContextMenu"
    | "setDialogNodeId"
    | "projectId"
>;

/** 下载、截帧、上传云存储、保存素材与反推提示词等媒体动作。 */
export function useCanvasMediaActions(page: CanvasMediaActionsDeps) {
    const { message, containerRef, uploadingMediaNodeIdsRef, uploadingImageNodeIdsRef, effectiveConfig, nodesRef, setNodes, setConnections, setChatSessions, setSelectedNodeIds, setSelectedConnectionId, setContextMenu, setDialogNodeId, projectId } = page;

    const downloadNodeImage = useCallback((node: CanvasNodeData) => {
        if ((!isCanvasImageNodeType(node.type) && node.type !== CanvasNodeType.Video && node.type !== CanvasNodeType.Audio) || !node.metadata?.content) return;
        const basename = `canvas-${node.type}-${node.id}`;
        if (isCanvasImageNodeType(node.type)) return downloadGeneratedImage(node.metadata.content, basename, node.metadata.mimeType, { jpeg: true });
        saveAs(node.metadata.content, basename + "." + (node.type === CanvasNodeType.Video ? "mp4" : audioExtension(node.metadata.mimeType)));
    }, []);

    const captureVideoNodeFrame = useCallback(
        async (nodeId: string, position: VideoFramePosition) => {
            setContextMenu(null);
            const node = nodesRef.current.find((item) => item.id === nodeId);
            const video = containerRef.current?.querySelector<HTMLVideoElement>(`[data-node-id="${CSS.escape(nodeId)}"] video`);
            if (node?.type !== CanvasNodeType.Video || !node.metadata?.content || !video) return message.error("无法截取该画面，请重试");
            try {
                const image = await uploadImage(await captureVideoFrame(node.metadata.content, position, video.currentTime));
                const size = fitNodeSize(image.width, image.height, VIDEO_NODE_MAX_WIDTH, VIDEO_NODE_MAX_HEIGHT);
                const id = nanoid();
                const x = node.position.x + node.width + 96;
                let y = node.position.y + node.height / 2 - size.height / 2;
                while (nodesRef.current.some((item) => item.id !== node.id && item.position.x < x + size.width && item.position.x + item.width > x && item.position.y < y + size.height && item.position.y + item.height > y)) y += size.height + 24;
                const frameName = position === "first" ? "首帧" : position === "last" ? "尾帧" : "当前帧";
                const child: CanvasNodeData = {
                    id,
                    type: CanvasNodeType.Image,
                    title: `${node.title || "视频"} ${frameName}`,
                    position: { x, y },
                    ...size,
                    metadata: imageMetadata(image),
                };
                setNodes((prev) => [...prev, child]);
                setConnections((prev) => [...prev, { id: nanoid(), fromNodeId: node.id, toNodeId: id }]);
                setSelectedNodeIds(new Set([id]));
                setSelectedConnectionId(null);
                setDialogNodeId(id);
                message.success("已生成图片节点");
            } catch {
                message.error("无法截取该画面，请重试");
            }
        },
        [message],
    );

    const uploadNodeMediaToCloud = useCallback(async (node: CanvasNodeData) => {
        if ((node.type !== CanvasNodeType.Video && node.type !== CanvasNodeType.Audio) || !node.metadata?.content || node.metadata.storageKey?.startsWith("resource:") || uploadingMediaNodeIdsRef.current.has(node.id)) return;
        uploadingMediaNodeIdsRef.current.add(node.id);
        const isAudio = node.type === CanvasNodeType.Audio;
        const mediaName = isAudio ? "音频" : "视频";
        const hideLoading = message.loading(`正在上传${mediaName}至云存储...`, 0);
        try {
            const mediaUrl = await resolveMediaUrl(node.metadata.storageKey, node.metadata.content);
            const filename = `canvas-${node.type}-${node.id}.${isAudio ? audioExtension(node.metadata.mimeType) : "mp4"}`;
            const uploaded = await uploadRemoteMediaToServer(mediaUrl, filename);
            setNodes((nodes) => nodes.some((item) => item.id === node.id && item.metadata?.content === node.metadata?.content && item.metadata?.storageKey === node.metadata?.storageKey) ? nodes.map((item) => (item.id === node.id ? {
                ...item,
                metadata: {
                    ...item.metadata,
                    content: uploaded.url,
                    storageKey: uploaded.storageKey,
                    bytes: uploaded.bytes,
                    mimeType: uploaded.mimeType,
                    naturalWidth: uploaded.width || item.metadata?.naturalWidth,
                    naturalHeight: uploaded.height || item.metadata?.naturalHeight,
                },
            } : item)) : nodes);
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
    }, [message]);

    const uploadNodeImageToCloud = useCallback(async (node: CanvasNodeData) => {
        if (!isCanvasImageNodeType(node.type) || !node.metadata?.content || node.metadata.storageKey?.startsWith("resource:") || uploadingImageNodeIdsRef.current.has(node.id)) return;
        uploadingImageNodeIdsRef.current.add(node.id);
        const hideLoading = message.loading("正在上传图片至云存储...", 0);
        try {
            const imageUrl = await resolveImageUrl(node.metadata.storageKey, node.metadata.content);
            const uploaded = await uploadRemoteImageToServer(imageUrl, "canvas-image-" + node.id, node.metadata.mimeType);
            setNodes((nodes) => nodes.some((item) => item.id === node.id && item.metadata?.content === node.metadata?.content && item.metadata?.storageKey === node.metadata?.storageKey) ? nodes.map((item) => (item.id === node.id ? {
                ...item,
                metadata: {
                    ...item.metadata,
                    content: uploaded.url,
                    storageKey: uploaded.storageKey,
                    bytes: uploaded.bytes,
                    mimeType: uploaded.mimeType,
                    naturalWidth: uploaded.width || item.metadata?.naturalWidth,
                    naturalHeight: uploaded.height || item.metadata?.naturalHeight,
                },
            } : item)) : nodes);
            setChatSessions((sessions) => syncAssistantReferences(sessions, [{
                ...node,
                metadata: {
                    ...node.metadata,
                    content: uploaded.url,
                    storageKey: uploaded.storageKey,
                    mimeType: uploaded.mimeType,
                },
            }], false, node));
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
    }, [message]);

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
                const taskId = working.metadata?.taskId;
                const result = await retryCanvasAssetSyncAfterRateLimit(() =>
                    ensureCanvasNodeAsset({
                        canvasId: projectId,
                        node: working,
                        source: taskId ? "canvas-generation" : "canvas-manual",
                        taskId,
                    }),
                );
                setNodes((current) =>
                    current.map((item) =>
                        item.id === node.id
                            ? { ...item, metadata: { ...item.metadata, ...working.metadata, assetId: result.assetId } }
                            : item,
                    ),
                );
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
            if (!isCanvasImageNodeType(node.type) || !node.metadata?.content) {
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

            setNodes((prev) => [...prev, textNode, configNode]);
            setConnections((prev) => [
                ...prev,
                { id: nanoid(), fromNodeId: node.id, toNodeId: configNode.id },
                { id: nanoid(), fromNodeId: textNode.id, toNodeId: configNode.id },
            ]);
            setSelectedNodeIds(new Set([configNode.id]));
            setSelectedConnectionId(null);
            setDialogNodeId(configNode.id);
            setContextMenu(null);
        },
        [effectiveConfig.model, effectiveConfig.textModel, message],
    );

    return {
        downloadNodeImage,
        captureVideoNodeFrame,
        uploadNodeMediaToCloud,
        uploadNodeImageToCloud,
        saveNodeAsset,
        createImageReversePromptNodes,
    };
}

export type CanvasMediaActionsModel = ReturnType<typeof useCanvasMediaActions>;
