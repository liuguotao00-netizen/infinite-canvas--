"use client";

import { useCallback, useEffect, useLayoutEffect, useRef, type ChangeEvent as ReactChangeEvent, type DragEvent as ReactDragEvent } from "react";


import { useCanvasStore } from "@/features/canvas";
import { readImageMeta } from "@/shared/lib/image-utils";
import { recordReplacedMediaVersion } from "@/features/canvas/lib/canvas-media-versions";
import { resolveImageUrl, uploadImage, type UploadedImage } from "@/shared/media/image-storage";
import { resolveMediaUrl, uploadMediaFile } from "@/shared/media/file-storage";
import { registerUploadPreview, releaseUploadPreview } from "@/features/canvas/services/canvas-upload-preview";
import { CanvasNodeType, type CanvasAssistantImage, type CanvasAssistantReference, type CanvasNodeData, type InsertAssetPayload, type Position } from "@/shared/types/canvas";
import { CANVAS_ASSET_DRAG_TYPE } from "../../components/canvas-side-panel";
import { NODE_DEFAULT_SIZE } from "../../constants";
import { audioMetadata, imageMetadata, isAudioFile, videoMetadata } from "../../utils/canvas-node-helpers";
import { fitNodeSize } from "../../utils/canvas-node-size";
import { PANORAMA_IMAGE_SIZE, PANORAMA_NODE_SIZE, isPanoramaNodeType } from "../../utils/canvas-panorama";
import { useCanvasFileNodeUpload } from "../use-canvas-file-node-upload";
import { NODE_STATUS_SUCCESS, VIDEO_NODE_MAX_HEIGHT, VIDEO_NODE_MAX_WIDTH } from "../canvas-page-shared";
import type { CanvasPageState } from "./use-canvas-page-state";
import type { useCanvasViewport } from "./use-canvas-viewport";

type CanvasImportsDeps = Pick<CanvasPageState,
    | "message"
    | "containerRef"
    | "imageInputRef"
    | "assetInsertPositionRef"
    | "draggedAssetPayloadRef"
    | "uploadTargetRef"
    | "config"
    | "updateProject"
    | "nodesRef"
    | "setNodes"
    | "setInitialAgentRequest"
    | "size"
    | "setSelectedNodeIds"
    | "setSelectedConnectionId"
    | "setAssetPickerOpen"
    | "pendingPanoramaImport"
    | "setPendingPanoramaImport"
    | "projectLoaded"
    | "setDialogNodeId"
    | "consumedAgentRequestProjectRef"
    | "generationRuntime"
    | "nodeTaskRunsRef"
    | "projectId"
>;
type CanvasViewportActions = ReturnType<typeof useCanvasViewport>;
type CanvasImportsExtras = {
    viewport: Pick<CanvasViewportActions, "screenToCanvas" | "getCanvasCenter">;
    createNode: (type: CanvasNodeType, position?: Position, textContent?: string, nodeId?: string) => void;
};

/** 画布文件导入、拖拽/粘贴素材、资产插入与输入框上传编排（含目标节点替换上传进度）。 */
export function useCanvasImports(page: CanvasImportsDeps, extras: CanvasImportsExtras) {
    const { message, containerRef, imageInputRef, assetInsertPositionRef, draggedAssetPayloadRef, uploadTargetRef, updateProject, nodesRef, setNodes, setInitialAgentRequest, size, setSelectedNodeIds, setSelectedConnectionId, setAssetPickerOpen, pendingPanoramaImport, setPendingPanoramaImport, projectLoaded, setDialogNodeId, consumedAgentRequestProjectRef, generationRuntime, nodeTaskRunsRef, projectId } = page;
    const { screenToCanvas, getCanvasCenter } = extras.viewport;
    const { createNode } = extras;
    // 记录进行中的目标节点替换上传，组件卸载（切项目/离开页面）时释放占位预览 Blob URL。
    const activeTargetUploadRef = useRef<string | null>(null);
    useEffect(() => () => {
        if (activeTargetUploadRef.current) releaseUploadPreview(activeTargetUploadRef.current);
    }, []);

    const appendImportedImageNode = useCallback((image: UploadedImage, title: string, position: Position, type: CanvasNodeType.Image | CanvasNodeType.Panorama) => {
        const isPanorama = type === CanvasNodeType.Panorama;
        const size = isPanorama ? PANORAMA_NODE_SIZE : fitNodeSize(image.width, image.height);
        const id = type + "-" + Date.now() + "-" + Math.random().toString(36).slice(2, 7);
        const newNode: CanvasNodeData = {
            id,
            type,
            title,
            position: { x: position.x - size.width / 2, y: position.y - size.height / 2 },
            width: size.width,
            height: size.height,
            metadata: isPanorama ? { ...imageMetadata(image), size: PANORAMA_IMAGE_SIZE, panoramaProjection: "equirectangular" } : imageMetadata(image),
        };
        setNodes((prev) => [...prev, newNode]);
        setSelectedNodeIds(new Set([id]));
        setSelectedConnectionId(null);
        setDialogNodeId(id);
    }, []);

    const { createImageFileNode, createVideoFileNode, createAudioFileNode } = useCanvasFileNodeUpload({
        setNodes,
        setSelectedNodeIds,
        setSelectedConnectionId,
        setDialogNodeId,
        setPendingPanoramaImport,
        message,
    });
    const finishPanoramaImport = useCallback((type: CanvasNodeType.Image | CanvasNodeType.Panorama) => {
        if (!pendingPanoramaImport) return;
        setPendingPanoramaImport(null);
        appendImportedImageNode(pendingPanoramaImport.image, pendingPanoramaImport.title, pendingPanoramaImport.position, type);
    }, [appendImportedImageNode, pendingPanoramaImport]);

    const insertAssistantImage = useCallback(
        async (image: CanvasAssistantImage, position?: Position, nodeId?: string) => {
            const storedImage = { url: image.dataUrl || await resolveImageUrl(image.storageKey), storageKey: image.storageKey || "", width: 1, height: 1, bytes: 0, mimeType: "" };
            const meta = storedImage.width === 1 && storedImage.height === 1 ? await readImageMeta(storedImage.url) : storedImage;
            const config = fitNodeSize(meta.width, meta.height);
            const center = position || screenToCanvas((containerRef.current?.getBoundingClientRect().left || 0) + size.width / 2, (containerRef.current?.getBoundingClientRect().top || 0) + size.height / 2);
            const id = nodeId || `image-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
            const node: CanvasNodeData = {
                id,
                type: CanvasNodeType.Image,
                title: image.prompt.slice(0, 32) || "Generated Image",
                position: { x: center.x - config.width / 2, y: center.y - config.height / 2 },
                width: config.width,
                height: config.height,
                metadata: { ...imageMetadata({ ...storedImage, width: meta.width, height: meta.height }), prompt: image.prompt },
            };

            setNodes((prev) => [...prev, node]);
            setSelectedNodeIds(new Set([id]));
            setSelectedConnectionId(null);
            setDialogNodeId(id);
        },
        [screenToCanvas, size.height, size.width],
    );

    function insertAssetAt(payload: InsertAssetPayload, position?: Position, nodeId?: string) {
        const center = position || screenToCanvas((containerRef.current?.getBoundingClientRect().left || 0) + size.width / 2, (containerRef.current?.getBoundingClientRect().top || 0) + size.height / 2);
        if (payload.kind === "text") {
            createNode(CanvasNodeType.Text, position, payload.content, nodeId);
            return;
        }
        if (payload.kind === "video") {
            const spec = NODE_DEFAULT_SIZE[CanvasNodeType.Video];
            const id = nodeId || `video-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
            const nextSize = fitNodeSize(payload.width || spec.width, payload.height || spec.height, VIDEO_NODE_MAX_WIDTH, VIDEO_NODE_MAX_HEIGHT);
            setNodes((prev) => [...prev, { id, type: CanvasNodeType.Video, title: payload.title, position: { x: center.x - nextSize.width / 2, y: center.y - nextSize.height / 2 }, width: nextSize.width, height: nextSize.height, metadata: { content: payload.url, storageKey: payload.storageKey, status: NODE_STATUS_SUCCESS, naturalWidth: payload.width, naturalHeight: payload.height } }]);
            setSelectedNodeIds(new Set([id]));
            setSelectedConnectionId(null);
            return;
        }
        if (payload.kind === "audio") {
            const spec = NODE_DEFAULT_SIZE[CanvasNodeType.Audio];
            const id = nodeId || `audio-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
            setNodes((prev) => [...prev, { id, type: CanvasNodeType.Audio, title: payload.title, position: { x: center.x - spec.width / 2, y: center.y - spec.height / 2 }, width: spec.width, height: spec.height, metadata: { content: payload.url, storageKey: payload.storageKey, status: NODE_STATUS_SUCCESS, bytes: payload.bytes, mimeType: payload.mimeType || "audio/mpeg", durationMs: payload.durationMs } }]);
            setSelectedNodeIds(new Set([id]));
            setSelectedConnectionId(null);
            return;
        }
        return insertAssistantImage({ id: nodeId || `asset-${Date.now()}`, prompt: payload.title, dataUrl: payload.dataUrl, storageKey: payload.storageKey, source: payload.source }, position, nodeId);
    }

    const handleDrop = useCallback(
        (event: ReactDragEvent<HTMLDivElement>) => {
            event.preventDefault();
            const payload = draggedAssetPayloadRef.current;
            if (event.dataTransfer.getData(CANVAS_ASSET_DRAG_TYPE) && payload) {
                void Promise.resolve(insertAssetAt(payload, screenToCanvas(event.clientX, event.clientY))).catch((error) => message.error(error instanceof Error ? error.message : "素材插入失败"));
                return;
            }
            const files = Array.from(event.dataTransfer.files).filter((item) => item.type.startsWith("image/") || item.type.startsWith("video/") || isAudioFile(item));
            if (!files.length) return;
            const pos = screenToCanvas(event.clientX, event.clientY);
            files.forEach((item, index) => {
                const nextPosition = { x: pos.x + index * 48, y: pos.y + index * 48 };
                void (isAudioFile(item)
                    ? createAudioFileNode(item, nextPosition)
                    : item.type.startsWith("video/") ? createVideoFileNode(item, nextPosition) : createImageFileNode(item, nextPosition, files.length === 1)
                ).catch((error) => message.error(error instanceof Error ? error.message : "文件导入失败"));
            });
        },
        [createAudioFileNode, createImageFileNode, createVideoFileNode, insertAssetAt, screenToCanvas],
    );

    const pasteAssistantImage = useCallback(
        (file: File) => {
            const position = screenToCanvas((containerRef.current?.getBoundingClientRect().left || 0) + size.width / 2, (containerRef.current?.getBoundingClientRect().top || 0) + size.height / 2);
            void createImageFileNode(file, position).catch((error) => message.error(error instanceof Error ? error.message : "上传图片失败"));
            message.success("已从剪切板添加图片");
        },
        [createImageFileNode, message, screenToCanvas, size.height, size.width],
    );

    const insertAssetAtRef = useRef(insertAssetAt);
    useLayoutEffect(() => {
        insertAssetAtRef.current = insertAssetAt;
    });

    useEffect(() => {
        if (!projectLoaded || consumedAgentRequestProjectRef.current === projectId) return;
        const request = useCanvasStore.getState().projects.find((project) => project.id === projectId)?.pendingAgentRequest;
        if (!request) return;
        consumedAgentRequestProjectRef.current = projectId;

        void (async () => {
            const center = getCanvasCenter();
            const references: CanvasAssistantReference[] = [];
            for (const [index, asset] of request.assets.entries()) {
                let payload = asset.payload;
                if (payload.kind === "image" && payload.storageKey) {
                    const dataUrl = await resolveImageUrl(payload.storageKey, payload.dataUrl);
                    payload = { ...payload, dataUrl };
                } else if ((payload.kind === "video" || payload.kind === "audio") && payload.storageKey) {
                    const url = await resolveMediaUrl(payload.storageKey, payload.url, payload.kind === "video" ? payload.mimeType || "video/mp4" : payload.mimeType);
                    payload = { ...payload, url };
                }
                const position = { x: center.x + (index - (request.assets.length - 1) / 2) * 360, y: center.y };
                await insertAssetAtRef.current(payload, position, asset.nodeId);
                references.push(
                    payload.kind === "image"
                        ? { ...asset.reference, dataUrl: payload.dataUrl }
                        : payload.kind === "video" || payload.kind === "audio"
                            ? { ...asset.reference, url: payload.url }
                            : asset.reference,
                );
            }
            updateProject(projectId, { pendingAgentRequest: undefined });
            setInitialAgentRequest({ prompt: request.prompt, references, skills: request.skills });
        })().catch((error) => {
            consumedAgentRequestProjectRef.current = null;
            message.error(error instanceof Error ? error.message : "首页素材插入失败");
        });

    }, [getCanvasCenter, message, projectId, projectLoaded, updateProject]);
    const handleAssetInsert = useCallback(
        (payload: InsertAssetPayload) => {
            const position = assetInsertPositionRef.current || undefined;
            assetInsertPositionRef.current = null;
            void Promise.resolve(insertAssetAtRef.current(payload, position)).catch((error) => message.error(error instanceof Error ? error.message : "素材插入失败"));
            setAssetPickerOpen(false);
        },
        [],
    );

    const handleUploadRequest = useCallback((nodeId?: string, position?: Position) => {
        uploadTargetRef.current = { nodeId, position };
        if (imageInputRef.current) imageInputRef.current.multiple = !nodeId;
        imageInputRef.current?.click();
    }, []);

    const handleImageInputChange = useCallback(
        async (event: ReactChangeEvent<HTMLInputElement>) => {
            const files = Array.from(event.target.files || []);
            const file = files[0];
            const target = uploadTargetRef.current;
            if (!file || (!file.type.startsWith("image/") && !file.type.startsWith("video/") && !isAudioFile(file))) return;
            const targetNode = target?.nodeId ? nodesRef.current.find((node) => node.id === target.nodeId) : null;
            const targetRun = target?.nodeId ? nodeTaskRunsRef.current.get(target.nodeId || "") : undefined;
            const targetToken = targetRun?.preparing || targetRun?.generation || targetRun?.controller;
            if (isPanoramaNodeType(targetNode?.type) && !file.type.startsWith("image/")) {
                message.warning("全景图节点仅支持上传图片作为参考");
                uploadTargetRef.current = null;
                event.target.value = "";
                return;
            }

            if (target?.nodeId) {
                const previousNode = targetNode;
                const targetNodeId = target.nodeId;
                // 上传占位进度接线：仅在节点仍处于 uploading 时写回百分比，避免覆盖完成/失败终态。
                const updateUploadProgress = (progress: number) => {
                    const percent = Math.round(Math.min(1, Math.max(0, progress)) * 100);
                    setNodes((prev) => prev.map((node) => node.id === targetNodeId && node.metadata?.fileUpload === "uploading" ? { ...node, metadata: { ...node.metadata, fileUploadProgress: percent } } : node));
                };
                activeTargetUploadRef.current = target.nodeId;
                registerUploadPreview(target.nodeId, file);
                setNodes((prev) => prev.map((node) => node.id === target.nodeId ? { ...node, metadata: { ...node.metadata, fileUpload: "uploading", fileUploadProgress: undefined, errorDetails: undefined } } : node));
                try {
                    const audio = isAudioFile(file) ? await uploadMediaFile(file, "audio", undefined, updateUploadProgress) : null;
                    const video = !audio && file.type.startsWith("video/") ? await uploadMediaFile(file, "video", undefined, updateUploadProgress) : null;
                    const image = !audio && !video ? await uploadImage(file, { onProgress: updateUploadProgress }) : null;
                    const canApplyUpload = (nodeTaskRunsRef.current.get(target.nodeId || "")?.preparing || nodeTaskRunsRef.current.get(target.nodeId || "")?.generation || nodeTaskRunsRef.current.get(target.nodeId || "")?.controller) === targetToken && nodesRef.current.some((node) => node.id === target.nodeId);
                    if (canApplyUpload) {
                        if (targetRun && targetRun.preparing === targetToken) delete targetRun.preparing;
                        if (targetRun) nodeTaskRunsRef.current.set(target.nodeId, { id: "", controller: targetRun.controller, generation: typeof targetToken === "number" ? targetToken : undefined });
                        generationRuntime.cancel(`${projectId}:${target.nodeId || ""}`);
                    }
                    if (audio && canApplyUpload) {
                        const spec = NODE_DEFAULT_SIZE[CanvasNodeType.Audio];
                        setNodes((prev) => (nodeTaskRunsRef.current.get(target.nodeId || "")?.preparing || nodeTaskRunsRef.current.get(target.nodeId || "")?.generation || nodeTaskRunsRef.current.get(target.nodeId || "")?.controller) === targetToken && prev.some((node) => node.id === target.nodeId) ? prev.map((node) => (node.id === target.nodeId ? recordReplacedMediaVersion(node, { ...node, type: CanvasNodeType.Audio, title: file.name, position: { x: node.position.x + node.width / 2 - spec.width / 2, y: node.position.y + node.height / 2 - spec.height / 2 }, width: spec.width, height: spec.height, metadata: { ...node.metadata, ...audioMetadata(audio), fileUpload: undefined, fileUploadProgress: undefined, imageRotation: undefined, clientTaskId: undefined, taskBackend: undefined, errorDetails: undefined } }, "upload") : node)) : prev);
                        setSelectedNodeIds(new Set([target.nodeId]));
                        setSelectedConnectionId(null);
                    } else if (video && canApplyUpload) {
                        const nextSize = fitNodeSize(video.width || 1280, video.height || 720, VIDEO_NODE_MAX_WIDTH, VIDEO_NODE_MAX_HEIGHT);
                        setNodes((prev) => (nodeTaskRunsRef.current.get(target.nodeId || "")?.preparing || nodeTaskRunsRef.current.get(target.nodeId || "")?.generation || nodeTaskRunsRef.current.get(target.nodeId || "")?.controller) === targetToken && prev.some((node) => node.id === target.nodeId) ? prev.map((node) => (node.id === target.nodeId ? recordReplacedMediaVersion(node, { ...node, type: CanvasNodeType.Video, title: file.name, position: { x: node.position.x + node.width / 2 - nextSize.width / 2, y: node.position.y + node.height / 2 - nextSize.height / 2 }, width: nextSize.width, height: nextSize.height, metadata: { ...node.metadata, ...videoMetadata(video), fileUpload: undefined, fileUploadProgress: undefined, imageRotation: undefined, clientTaskId: undefined, taskBackend: undefined, errorDetails: undefined } }, "upload") : node)) : prev);
                        setSelectedNodeIds(new Set([target.nodeId]));
                        setSelectedConnectionId(null);
                        setDialogNodeId(target.nodeId);
                    } else if (image && canApplyUpload) {
                        const size = fitNodeSize(image.width, image.height);
                        setNodes((prev) => (nodeTaskRunsRef.current.get(target.nodeId || "")?.preparing || nodeTaskRunsRef.current.get(target.nodeId || "")?.generation || nodeTaskRunsRef.current.get(target.nodeId || "")?.controller) === targetToken && prev.some((node) => node.id === target.nodeId) ?
                            prev.map((node) => {
                                if (node.id !== target.nodeId) return node;
                                const isPanorama = isPanoramaNodeType(node.type);
                                const nextSize = isPanorama ? PANORAMA_NODE_SIZE : size;
                                return recordReplacedMediaVersion(node, {
                                    ...node,
                                    type: isPanorama ? CanvasNodeType.Panorama : CanvasNodeType.Image,
                                    title: isPanorama ? node.title : file.name,
                                    position: isPanorama ? { x: node.position.x + node.width / 2 - nextSize.width / 2, y: node.position.y + node.height / 2 - nextSize.height / 2 } : node.position,
                                    width: nextSize.width,
                                    height: nextSize.height,
                                    metadata: {
                                        ...node.metadata,
                                        ...imageMetadata(image),
                                        fileUpload: undefined,
                                        fileUploadProgress: undefined,
                                        imageRotation: undefined,
                                        clientTaskId: undefined,
                                        taskBackend: undefined,
                                        errorDetails: undefined,
                                        freeResize: false,
                                        isBatchRoot: undefined,
                                        batchRootId: undefined,
                                        batchChildIds: undefined,
                                        batchUsesReferenceImages: undefined,
                                        generationType: undefined,
                                        model: isPanorama ? node.metadata?.model : undefined,
                                        size: isPanorama ? PANORAMA_IMAGE_SIZE : undefined,
                                        quality: isPanorama ? node.metadata?.quality : undefined,
                                        count: isPanorama ? node.metadata?.count : undefined,
                                        references: undefined,
                                        primaryImageId: undefined,
                                        imageBatchExpanded: undefined,
                                        taskId: undefined,
                                        panoramaSourcePrompt: isPanorama ? node.metadata?.panoramaSourcePrompt : undefined,
                                        panoramaFinalPrompt: undefined,
                                        panoramaProjection: undefined,
                                    },
                                }, "upload");
                            }) : prev,
                        );
                        setSelectedNodeIds(new Set([target.nodeId]));
                        setSelectedConnectionId(null);
                        setDialogNodeId(target.nodeId);
                    }
                    releaseUploadPreview(target.nodeId);
                    activeTargetUploadRef.current = null;
                } catch (error) {
                    console.error("Upload node file failed:", error);
                    releaseUploadPreview(target.nodeId);
                    activeTargetUploadRef.current = null;
                    if (previousNode) setNodes((prev) => prev.map((node) => node.id === target.nodeId ? previousNode : node));
                    message.error("上传失败");
                }
            } else {
                const position = target?.position || screenToCanvas((containerRef.current?.getBoundingClientRect().left || 0) + size.width / 2, (containerRef.current?.getBoundingClientRect().top || 0) + size.height / 2);
                files.forEach((item, index) => {
                    const nextPosition = { x: position.x + index * 48, y: position.y + index * 48 };
                    void (isAudioFile(item)
                        ? createAudioFileNode(item, nextPosition)
                        : item.type.startsWith("video/") ? createVideoFileNode(item, nextPosition) : createImageFileNode(item, nextPosition, files.length === 1)
                    ).catch((error) => message.error(error instanceof Error ? error.message : "文件导入失败"));
                });
            }

            uploadTargetRef.current = null;
            event.target.value = "";
        },
        [createAudioFileNode, createImageFileNode, createVideoFileNode, projectId, screenToCanvas, size.height, size.width],
    );

    return {
        appendImportedImageNode,
        createImageFileNode,
        createVideoFileNode,
        createAudioFileNode,
        finishPanoramaImport,
        insertAssistantImage,
        handleUploadRequest,
        handleImageInputChange,
        handleDrop,
        pasteAssistantImage,
        handleAssetInsert,
    };
}

export type CanvasImportsModel = ReturnType<typeof useCanvasImports>;
