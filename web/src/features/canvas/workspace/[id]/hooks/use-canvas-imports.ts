import { useCallback, useEffect, useLayoutEffect, useRef, type ChangeEvent as ReactChangeEvent, type DragEvent as ReactDragEvent } from "react";
import { nanoid } from "nanoid";


import { selectCanvasProject, useCanvasStore } from "@/features/canvas";
import { readImageMeta } from "@/shared/lib/image-utils";
import { recordReplacedMediaVersion } from "@/features/canvas/lib/canvas-media-versions";
import { resolveImageUrl, uploadImage, type UploadedImage } from "@/shared/media/image-storage";
import { resolveMediaUrl, uploadMediaFile } from "@/shared/media/file-storage";
import { registerUploadPreview, releaseUploadPreview } from "@/features/canvas/services/canvas-upload-preview";
import { CanvasNodeType, type CanvasAssistantImage, type CanvasAssistantReference, type CanvasNodeData, type InsertAssetPayload, type Position } from "@/shared/types/canvas";
import { CANVAS_ASSET_DRAG_TYPE } from "../../components/canvas-side-panel";
import { NODE_DEFAULT_SIZE } from "@/features/canvas/editor/node-registry";
import { audioMetadata, imageMetadata, isAudioFile, videoMetadata } from "../../utils/canvas-node-helpers";
import { runWithCanvasChangeOrigin } from "@/features/canvas/services/canvas-change-context";
import { fitNodeSize } from "../../utils/canvas-node-size";
import { applyCanvasAssetPayload } from "../../utils/canvas-asset-insert";
import { replaceMediaMetadata } from "../../utils/canvas-media-replace";
import { PANORAMA_IMAGE_SIZE, PANORAMA_NODE_SIZE, isPanoramaNodeType } from "../../utils/canvas-panorama";
import { useCanvasFileNodeUpload } from "../use-canvas-file-node-upload";
import { setCanvasNodeUploadProgress } from "./use-canvas-generation-store";
import { VIDEO_NODE_MAX_WIDTH, VIDEO_NODE_MAX_HEIGHT } from "../canvas-page-shared";
import { connectionPolicy } from "../../../connection/policy";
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
> & Partial<Pick<CanvasPageState, "assetLinkTargetNodeIdRef" | "effectiveConfig" | "connectionsRef" | "setConnections">>;
type CanvasViewportActions = ReturnType<typeof useCanvasViewport>;
type CanvasImportsExtras = {
    signal: AbortSignal;
    viewport: Pick<CanvasViewportActions, "screenToCanvas" | "getCanvasCenter">;
    createNode: (type: CanvasNodeType, position?: Position, textContent?: string, nodeId?: string) => void;
};

/** 画布文件导入、拖拽/粘贴素材、资产插入与输入框上传编排（含目标节点替换上传进度）。 */
export function useCanvasImports(page: CanvasImportsDeps, extras: CanvasImportsExtras) {
    const { message, containerRef, imageInputRef, assetInsertPositionRef, assetLinkTargetNodeIdRef, draggedAssetPayloadRef, uploadTargetRef, effectiveConfig, updateProject, nodesRef, setNodes, connectionsRef, setConnections, setInitialAgentRequest, size, setSelectedNodeIds, setSelectedConnectionId, setAssetPickerOpen, pendingPanoramaImport, setPendingPanoramaImport, projectLoaded, setDialogNodeId, consumedAgentRequestProjectRef, generationRuntime, nodeTaskRunsRef, projectId } = page;
    const { screenToCanvas, getCanvasCenter } = extras.viewport;
    const { createNode, signal } = extras;
    // 按 nodeId 记录所有进行中的目标节点替换上传（Map 承载多节点并发上传与同节点重传隔离），组件卸载时统一释放全部占位预览并清理内存进度。
    const activeTargetUploadsRef = useRef<Map<string, { projectId: string; nodeId: string; token: symbol }>>(new Map());
    useEffect(() => () => {
        for (const entry of activeTargetUploadsRef.current.values()) {
            releaseUploadPreview(entry.nodeId);
            setCanvasNodeUploadProgress(entry.projectId, entry.nodeId, null);
        }
        activeTargetUploadsRef.current.clear();
    }, []);

    const appendImportedImageNode = useCallback((image: UploadedImage, title: string, position: Position, type: CanvasNodeType.Image | CanvasNodeType.Panorama) => {
        const isPanorama = type === CanvasNodeType.Panorama;
        const size = isPanorama ? PANORAMA_NODE_SIZE : fitNodeSize(image.width, image.height);
        const id = type + "-" + Date.now() + "-" + Math.random().toString(36).slice(2, 7);
        const rawNode: CanvasNodeData = {
            id,
            type,
            title,
            position: { x: position.x - size.width / 2, y: position.y - size.height / 2 },
            width: size.width,
            height: size.height,
            metadata: isPanorama ? { ...imageMetadata(image), size: PANORAMA_IMAGE_SIZE, panoramaProjection: "equirectangular" } : imageMetadata(image),
        };
        setNodes((prev) => [...prev, rawNode]);
        setSelectedNodeIds(new Set([id]));
        setSelectedConnectionId(null);
        setDialogNodeId(id);
    }, [projectId]);

    const { createImageFileNode, createVideoFileNode, createAudioFileNode } = useCanvasFileNodeUpload({
        signal,
        nodesRef,
        setNodes,
        setSelectedNodeIds,
        setSelectedConnectionId,
        setDialogNodeId,
        setPendingPanoramaImport,
        message,
        projectId,
    });
    const finishPanoramaImport = useCallback((type: CanvasNodeType.Image | CanvasNodeType.Panorama) => {
        if (!pendingPanoramaImport) return;
        setPendingPanoramaImport(null);
        appendImportedImageNode(pendingPanoramaImport.image, pendingPanoramaImport.title, pendingPanoramaImport.position, type);
    }, [appendImportedImageNode, pendingPanoramaImport]);

    const insertAssistantImage = useCallback(
        async (image: CanvasAssistantImage, position?: Position, nodeId?: string, assetId?: string) => {
            const storedImage = { url: image.dataUrl || await resolveImageUrl(image.storageKey), storageKey: image.storageKey || "", width: 1, height: 1, bytes: 0, mimeType: "" };
            const meta = storedImage.width === 1 && storedImage.height === 1 ? await readImageMeta(storedImage.url) : storedImage;
            if (signal.aborted) return;
            const center = position || screenToCanvas((containerRef.current?.getBoundingClientRect().left || 0) + size.width / 2, (containerRef.current?.getBoundingClientRect().top || 0) + size.height / 2);
            const id = nodeId || `image-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
            const payload: InsertAssetPayload = {
                kind: "image",
                dataUrl: storedImage.url,
                storageKey: image.storageKey || undefined,
                title: image.prompt.slice(0, 32) || "Generated Image",
                width: meta.width,
                height: meta.height,
                bytes: storedImage.bytes,
                mimeType: storedImage.mimeType,
                ...(assetId ? { assetId } : {}),
                ...(image.source ? { source: image.source } : {}),
            };
            const replaceNodeId = nodeId && nodesRef.current.some((node) => node.id === nodeId) ? nodeId : undefined;
            const result = applyCanvasAssetPayload(nodesRef.current, payload, { id, center, replaceNodeId, metadata: { prompt: image.prompt } });
            if (!result) return;
            setNodes(result.nodes);
            setSelectedNodeIds(new Set([result.nodeId]));
            setSelectedConnectionId(null);
            setDialogNodeId(result.nodeId);
        },
        [nodesRef, projectId, screenToCanvas, size.height, size.width],
    );

    function upsertMediaAsset(payload: InsertAssetPayload, center: Position, nodeId?: string) {
        const replaceNodeId = nodeId && nodesRef.current.some((node) => node.id === nodeId) ? nodeId : undefined;
        const result = applyCanvasAssetPayload(nodesRef.current, payload, { ...(nodeId ? { id: nodeId } : {}), center, ...(replaceNodeId ? { replaceNodeId } : {}) });
        if (!result) return null;
        setNodes(result.nodes);
        setSelectedNodeIds(new Set([result.nodeId]));
        setSelectedConnectionId(null);
        if (payload.kind === "image" || result.replaced) setDialogNodeId(result.nodeId);
        return result.nodeId;
    }

    function insertAssetAt(payload: InsertAssetPayload, position?: Position, nodeId?: string): string | null {
        const center = position || screenToCanvas((containerRef.current?.getBoundingClientRect().left || 0) + size.width / 2, (containerRef.current?.getBoundingClientRect().top || 0) + size.height / 2);
        if (payload.kind === "text") {
            const targetId = nodeId || `text-${nanoid(8)}`;
            createNode(CanvasNodeType.Text, position, payload.content, targetId);
            return targetId;
        }
        return upsertMediaAsset(payload, center, nodeId);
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
        const request = selectCanvasProject(useCanvasStore.getState(), projectId)?.pendingAgentRequest;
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
                if (signal.aborted) return;
                await insertAssetAtRef.current(payload, position, asset.nodeId);
                if (signal.aborted) return;
                references.push(
                    payload.kind === "image"
                        ? { ...asset.reference, dataUrl: payload.dataUrl }
                        : payload.kind === "video" || payload.kind === "audio"
                            ? { ...asset.reference, url: payload.url }
                            : asset.reference,
                );
            }
            updateProject(projectId, { pendingAgentRequest: undefined });
            setInitialAgentRequest({ prompt: request.prompt, references, pinnedSkillIds: request.pinnedSkillIds || [] });
        })().catch((error) => {
            consumedAgentRequestProjectRef.current = null;
            message.error(error instanceof Error ? error.message : "首页素材插入失败");
        });

    }, [getCanvasCenter, message, projectId, projectLoaded, updateProject]);
    const handleAssetInsert = useCallback(
        (payload: InsertAssetPayload) => {
            const position = assetInsertPositionRef.current || undefined;
            const linkTargetId = assetLinkTargetNodeIdRef?.current ?? null;
            assetInsertPositionRef.current = null;
            if (assetLinkTargetNodeIdRef) assetLinkTargetNodeIdRef.current = null;
            void Promise.resolve(insertAssetAtRef.current(payload, position))
                .then((insertedNodeId) => {
                    if (!linkTargetId || !insertedNodeId || insertedNodeId === linkTargetId) return;
                    if (!nodesRef.current.some((item) => item.id === linkTargetId)) return;
                    if (connectionsRef && setConnections && effectiveConfig && !connectionsRef.current.some((item) => item.fromNodeId === insertedNodeId && item.toNodeId === linkTargetId)) {
                        const validation = connectionPolicy(
                            { nodes: nodesRef.current, connections: connectionsRef.current },
                            { nodeId: insertedNodeId, handleType: "source" },
                            linkTargetId,
                            effectiveConfig,
                        );
                        if (typeof validation === "string") {
                            message.warning(validation);
                        } else {
                            setConnections((prev) =>
                                prev.some((item) => item.fromNodeId === insertedNodeId && item.toNodeId === linkTargetId)
                                    ? prev
                                    : [...prev, { id: nanoid(), fromNodeId: insertedNodeId, toNodeId: linkTargetId }],
                            );
                        }
                    }
                    setSelectedNodeIds(new Set([linkTargetId]));
                    setDialogNodeId(linkTargetId);
                })
                .catch((error) => message.error(error instanceof Error ? error.message : "素材插入失败"));
            setAssetPickerOpen(false);
        },
        [assetInsertPositionRef, assetLinkTargetNodeIdRef, connectionsRef, effectiveConfig, message, nodesRef, setAssetPickerOpen, setConnections, setDialogNodeId, setSelectedNodeIds],
    );

    const handleBatchAssetInsert = useCallback(
        (payloads: InsertAssetPayload[]) => {
            const mediaPayloads = payloads.filter((item) => item.kind !== "text");
            if (!mediaPayloads.length) return;
            const anchor = assetInsertPositionRef.current || getCanvasCenter();
            assetInsertPositionRef.current = null;
            const gap = 36;
            const cols = Math.min(3, Math.max(1, Math.ceil(Math.sqrt(mediaPayloads.length))));

            let workingNodes = [...nodesRef.current];
            const insertedIds: string[] = [];

            const collides = (x: number, y: number, width: number, height: number) =>
                workingNodes.some(
                    (node) =>
                        node.position.x < x + width + gap
                        && x < node.position.x + node.width + gap
                        && node.position.y < y + height + gap
                        && y < node.position.y + node.height + gap,
                );

            mediaPayloads.forEach((payload, index) => {
                const col = index % cols;
                const row = Math.floor(index / cols);
                const probe = applyCanvasAssetPayload(workingNodes, payload, { center: anchor });
                if (!probe) return;
                const created = probe.nodes[probe.nodes.length - 1];
                let x = anchor.x - created.width / 2 + col * (created.width + gap);
                const y = anchor.y - created.height / 2 + row * (created.height + gap);
                let guard = 0;
                while (collides(x, y, created.width, created.height) && guard < 40) {
                    x += created.width + gap;
                    guard += 1;
                }
                const placed: CanvasNodeData = { ...created, position: { x, y } };
                workingNodes = [...workingNodes, placed];
                insertedIds.push(placed.id);
            });

            if (!insertedIds.length) return;
            nodesRef.current = workingNodes;
            setNodes(workingNodes);
            setSelectedNodeIds(new Set(insertedIds));
            setSelectedConnectionId(null);
            if (insertedIds.length === 1) setDialogNodeId(insertedIds[0]);
            message.success(`已插入 ${insertedIds.length} 张参考图到画布`);
        },
        [assetInsertPositionRef, getCanvasCenter, message, nodesRef, setDialogNodeId, setNodes, setSelectedConnectionId, setSelectedNodeIds],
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
            if (signal.aborted || targetNode?.metadata?.locked) return;
            const targetRun = target?.nodeId ? nodeTaskRunsRef.current.get(target.nodeId || "") : undefined;
            const targetToken = targetRun?.preparing || targetRun?.generation || targetRun?.controller;
            if (isPanoramaNodeType(targetNode?.type) && !file.type.startsWith("image/")) {
                message.warning("全景图节点仅支持上传图片作为参考");
                uploadTargetRef.current = null;
                event.target.value = "";
                return;
            }

            uploadTargetRef.current = null;
            event.target.value = "";

            if (target?.nodeId) {
                const previousNode = targetNode;
                const targetNodeId = target.nodeId;
                const uploadToken = Symbol(`upload:${targetNodeId}`);
                const isLatestUpload = () => activeTargetUploadsRef.current.get(targetNodeId)?.token === uploadToken;
                const isTargetNodeAlive = () => nodesRef.current.some((node) => node.id === targetNodeId);
                const cleanupUpload = () => {
                    if (!isLatestUpload()) return;
                    activeTargetUploadsRef.current.delete(targetNodeId);
                    releaseUploadPreview(targetNodeId);
                    setCanvasNodeUploadProgress(projectId, targetNodeId, null);
                };
                // 上传占位进度仅写入纯内存瞬态存储，永不触发持久文档 setNodes/IndexedDB/云端同步；节点被删除时立即清理并放弃写入。
                const updateUploadProgress = (progress: number) => {
                    if (signal.aborted || !isLatestUpload()) return;
                    if (!isTargetNodeAlive()) {
                        cleanupUpload();
                        return;
                    }
                    const percent = Math.round(Math.min(1, Math.max(0, progress)) * 100);
                    setCanvasNodeUploadProgress(projectId, targetNodeId, percent);
                };
                activeTargetUploadsRef.current.set(targetNodeId, { projectId, nodeId: targetNodeId, token: uploadToken });
                registerUploadPreview(targetNodeId, file);
                setCanvasNodeUploadProgress(projectId, targetNodeId, null);
                runWithCanvasChangeOrigin({ kind: "preview" }, () => setNodes((prev) => prev.map((node) => node.id === targetNodeId ? { ...node, metadata: { ...node.metadata, fileUpload: "uploading", errorDetails: undefined } } : node)));
                try {
                    const audio = isAudioFile(file) ? await uploadMediaFile(file, "audio", undefined, updateUploadProgress) : null;
                    const video = !audio && file.type.startsWith("video/") ? await uploadMediaFile(file, "video", undefined, updateUploadProgress) : null;
                    const image = !audio && !video ? await uploadImage(file, { onProgress: updateUploadProgress }) : null;
                    if (signal.aborted || !isLatestUpload() || !isTargetNodeAlive()) {
                        cleanupUpload();
                        return;
                    }
                    const canApplyUpload = (nodeTaskRunsRef.current.get(targetNodeId)?.preparing || nodeTaskRunsRef.current.get(targetNodeId)?.generation || nodeTaskRunsRef.current.get(targetNodeId)?.controller) === targetToken && nodesRef.current.some((node) => node.id === targetNodeId && !node.metadata?.locked);
                    if (canApplyUpload) {
                        if (targetRun && targetRun.preparing === targetToken) delete targetRun.preparing;
                        if (targetRun) nodeTaskRunsRef.current.set(targetNodeId, { id: "", controller: targetRun.controller, generation: typeof targetToken === "number" ? targetToken : undefined });
                        generationRuntime.cancel(`${projectId}:${targetNodeId}`);
                    }
                    if (audio && canApplyUpload) {
                        const spec = NODE_DEFAULT_SIZE[CanvasNodeType.Audio];
                        const current = nodesRef.current.find((node) => node.id === targetNodeId) || previousNode;
                        let applied = false;
                        if (current) {
                            const replacement: CanvasNodeData = {
                                ...current,
                                type: CanvasNodeType.Audio,
                                title: file.name,
                                position: { x: current.position.x + current.width / 2 - spec.width / 2, y: current.position.y + current.height / 2 - spec.height / 2 },
                                width: spec.width,
                                height: spec.height,
                                metadata: replaceMediaMetadata(current.metadata, audioMetadata(audio)),
                            };
                            setNodes((prev) => {
                                const stillValid = (nodeTaskRunsRef.current.get(targetNodeId)?.preparing || nodeTaskRunsRef.current.get(targetNodeId)?.generation || nodeTaskRunsRef.current.get(targetNodeId)?.controller) === targetToken && prev.some((node) => node.id === targetNodeId);
                                if (!stillValid) return prev;
                                applied = true;
                                return prev.map((node) => (node.id === targetNodeId ? recordReplacedMediaVersion(node, replacement, "upload") : node));
                            });
                        }
                        if (applied) {
                            setSelectedNodeIds(new Set([targetNodeId]));
                            setSelectedConnectionId(null);
                        }
                    } else if (video && canApplyUpload) {
                        const nextSize = fitNodeSize(video.width || 1280, video.height || 720, VIDEO_NODE_MAX_WIDTH, VIDEO_NODE_MAX_HEIGHT);
                        const current = nodesRef.current.find((node) => node.id === targetNodeId) || previousNode;
                        let applied = false;
                        if (current) {
                            const replacement: CanvasNodeData = {
                                ...current,
                                type: CanvasNodeType.Video,
                                title: file.name,
                                position: { x: current.position.x + current.width / 2 - nextSize.width / 2, y: current.position.y + current.height / 2 - nextSize.height / 2 },
                                width: nextSize.width,
                                height: nextSize.height,
                                metadata: replaceMediaMetadata(current.metadata, videoMetadata(video)),
                            };
                            setNodes((prev) => {
                                const stillValid = (nodeTaskRunsRef.current.get(targetNodeId)?.preparing || nodeTaskRunsRef.current.get(targetNodeId)?.generation || nodeTaskRunsRef.current.get(targetNodeId)?.controller) === targetToken && prev.some((node) => node.id === targetNodeId);
                                if (!stillValid) return prev;
                                applied = true;
                                return prev.map((node) => (node.id === targetNodeId ? recordReplacedMediaVersion(node, replacement, "upload") : node));
                            });
                        }
                        if (applied) {
                            setSelectedNodeIds(new Set([targetNodeId]));
                            setSelectedConnectionId(null);
                            setDialogNodeId(targetNodeId);
                        }
                    } else if (image && canApplyUpload) {
                        const size = fitNodeSize(image.width, image.height);
                        const current = nodesRef.current.find((node) => node.id === targetNodeId) || previousNode;
                        let applied = false;
                        if (current) {
                            const isPanorama = isPanoramaNodeType(current.type);
                            const nextSize = isPanorama ? PANORAMA_NODE_SIZE : size;
                            const replacement: CanvasNodeData = {
                                ...current,
                                type: isPanorama ? CanvasNodeType.Panorama : CanvasNodeType.Image,
                                title: isPanorama ? current.title : file.name,
                                position: isPanorama ? { x: current.position.x + current.width / 2 - nextSize.width / 2, y: current.position.y + current.height / 2 - nextSize.height / 2 } : current.position,
                                width: nextSize.width,
                                height: nextSize.height,
                                metadata: {
                                    ...replaceMediaMetadata(current.metadata, imageMetadata(image), {
                                        keepPanorama: isPanorama,
                                        clearGenerationConfig: !isPanorama,
                                    }),
                                    freeResize: false,
                                    ...(isPanorama ? {
                                        model: current.metadata?.model,
                                        size: PANORAMA_IMAGE_SIZE,
                                        quality: current.metadata?.quality,
                                        count: current.metadata?.count,
                                        panoramaSourcePrompt: current.metadata?.panoramaSourcePrompt,
                                    } : {}),
                                },
                            };
                            setNodes((prev) => {
                                const stillValid = (nodeTaskRunsRef.current.get(targetNodeId)?.preparing || nodeTaskRunsRef.current.get(targetNodeId)?.generation || nodeTaskRunsRef.current.get(targetNodeId)?.controller) === targetToken && prev.some((node) => node.id === targetNodeId);
                                if (!stillValid) return prev;
                                applied = true;
                                return prev.map((node) => (node.id === targetNodeId ? recordReplacedMediaVersion(node, replacement, "upload") : node));
                            });
                        }
                        if (applied) {
                            setSelectedNodeIds(new Set([targetNodeId]));
                            setSelectedConnectionId(null);
                            setDialogNodeId(targetNodeId);
                        }
                    }
                    cleanupUpload();
                } catch (error) {
                    if (!isLatestUpload()) return;
                    cleanupUpload();
                    if (signal.aborted || !isTargetNodeAlive()) return;
                    let restored = false;
                    if (previousNode) {
                        runWithCanvasChangeOrigin({ kind: "preview" }, () =>
                            setNodes((prev) => {
                                if (!prev.some((node) => node.id === targetNodeId)) return prev;
                                restored = true;
                                return prev.map((node) => (node.id === targetNodeId ? previousNode : node));
                            }),
                        );
                    }
                    if (!restored && !isTargetNodeAlive()) return;
                    console.error("Upload node file failed:", error);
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
        handleBatchAssetInsert,
    };
}

export type CanvasImportsModel = ReturnType<typeof useCanvasImports>;
