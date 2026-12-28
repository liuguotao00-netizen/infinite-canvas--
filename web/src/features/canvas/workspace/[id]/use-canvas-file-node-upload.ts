import { useCallback } from "react";
import type { Dispatch, MutableRefObject, SetStateAction } from "react";

import { createFileUploadPlaceholder } from "@/features/canvas/lib/canvas-file-upload";
import { registerUploadPreview, releaseUploadPreview } from "@/features/canvas/services/canvas-upload-preview";
import { uploadImage, type UploadedImage } from "@/shared/media/image-storage";
import { uploadMediaFile } from "@/shared/media/file-storage";
import { fitNodeSize } from "../utils/canvas-node-size";
import { audioMetadata, buildImportedVideoNode, imageMetadata } from "../utils/canvas-node-helpers";
import { NODE_DEFAULT_SIZE } from "@/features/canvas/editor/node-registry";
import { CanvasNodeType, type CanvasNodeData, type Position } from "@/shared/types/canvas";
import { setCanvasNodeUploadProgress } from "./hooks/use-canvas-generation-store";

export type PendingPanoramaImport = {
    image: UploadedImage;
    title: string;
    position: Position;
};

type UploadMessage = {
    success: (content: string) => void;
    error: (content: string) => void;
};

type UseCanvasFileNodeUploadOptions = {
    nodesRef: MutableRefObject<CanvasNodeData[]>;
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    setSelectedNodeIds: Dispatch<SetStateAction<Set<string>>>;
    setSelectedConnectionId: Dispatch<SetStateAction<string | null>>;
    setDialogNodeId: Dispatch<SetStateAction<string | null>>;
    setPendingPanoramaImport: Dispatch<SetStateAction<PendingPanoramaImport | null>>;
    message: UploadMessage;
    signal: AbortSignal;
    projectId: string;
};

// 文件节点上传编排：占位节点 -> 上传进度 -> 成功替换或失败标记，并在进度/完成/错误前校验节点存活，杜绝已删节点写回幽灵进度或误弹提示。
export function useCanvasFileNodeUpload({
    signal,
    nodesRef,
    setNodes,
    setSelectedNodeIds,
    setSelectedConnectionId,
    setDialogNodeId,
    setPendingPanoramaImport,
    message,
    projectId,
}: UseCanvasFileNodeUploadOptions) {
    const isNodeAlive = useCallback((id: string) => nodesRef.current.some((node) => node.id === id), [nodesRef]);

    // 上传占位节点进度仅写入纯内存瞬态存储，永不触发持久文档 setNodes/IndexedDB/云端同步；节点已被删除时立即释放预览与瞬态进度。
    const uploadNodeProgress = useCallback((id: string) => (progress: number) => {
        if (signal.aborted) return;
        if (!isNodeAlive(id)) {
            releaseUploadPreview(id);
            setCanvasNodeUploadProgress(projectId, id, null);
            return;
        }
        const percent = Math.round(Math.min(1, Math.max(0, progress)) * 100);
        setCanvasNodeUploadProgress(projectId, id, percent);
    }, [isNodeAlive, projectId, signal]);

    const createImageFileNode = useCallback(async (file: File, position: Position, choosePanoramaImport = false, successMessage?: string) => {
        const id = `image-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
        let placeholderAdded = false;
        const release = () => {
            releaseUploadPreview(id);
            setCanvasNodeUploadProgress(projectId, id, null);
        };
        try {
            const placeholder = await createFileUploadPlaceholder(id, file, position);
            if (signal.aborted) return;
            registerUploadPreview(id, file);
            signal.addEventListener("abort", release, { once: true });
            setNodes((prev) => [...prev, placeholder]);
            placeholderAdded = true;
            setSelectedNodeIds(new Set([id]));
            setSelectedConnectionId(null);
            const image = await uploadImage(file, { onProgress: uploadNodeProgress(id) });
            if (signal.aborted || !isNodeAlive(id)) {
                release();
                return;
            }
            if (choosePanoramaImport && image.width === image.height * 2) {
                let removed = false;
                setNodes((prev) => {
                    if (!prev.some((node) => node.id === id)) return prev;
                    removed = true;
                    return prev.filter((node) => node.id !== id);
                });
                release();
                if (!removed) return;
                setPendingPanoramaImport({ image, title: file.name, position });
                return;
            }
            const size = fitNodeSize(image.width, image.height);
            const completed: CanvasNodeData = {
                ...placeholder,
                id,
                title: file.name,
                position: { x: position.x - size.width / 2, y: position.y - size.height / 2 },
                width: size.width,
                height: size.height,
                metadata: { ...imageMetadata(image), originalFileName: file.name },
            };
            let applied = false;
            setNodes((prev) => {
                if (!prev.some((node) => node.id === id)) return prev;
                applied = true;
                return prev.map((node) => (node.id === id ? completed : node));
            });
            release();
            if (!applied) return;
            setDialogNodeId(id);
            if (successMessage) message.success(successMessage);
        } catch (error) {
            if (signal.aborted) return;
            release();
            if (placeholderAdded) {
                if (!isNodeAlive(id)) return;
                let exists = false;
                setNodes((prev) => {
                    if (!prev.some((node) => node.id === id)) return prev;
                    exists = true;
                    return prev.map((node) =>
                        node.id === id
                            ? { ...node, metadata: { ...node.metadata, fileUpload: "error", errorDetails: error instanceof Error ? error.message : "图片上传失败" } }
                            : node,
                    );
                });
                if (!exists) return;
            }
            console.error("Upload image node failed:", error);
            message.error("图片上传失败");
        } finally {
            release();
            signal.removeEventListener("abort", release);
        }
    }, [isNodeAlive, message, projectId, setDialogNodeId, setNodes, setPendingPanoramaImport, setSelectedConnectionId, setSelectedNodeIds, signal, uploadNodeProgress]);

    const createVideoFileNode = useCallback(async (file: File, position: Position) => {
        const id = `video-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
        let placeholderAdded = false;
        const release = () => {
            releaseUploadPreview(id);
            setCanvasNodeUploadProgress(projectId, id, null);
        };
        try {
            const placeholder = await createFileUploadPlaceholder(id, file, position);
            if (signal.aborted) return;
            registerUploadPreview(id, file);
            signal.addEventListener("abort", release, { once: true });
            setNodes((prev) => [...prev, placeholder]);
            placeholderAdded = true;
            setSelectedNodeIds(new Set([id]));
            setSelectedConnectionId(null);
            const video = await uploadMediaFile(file, "video", undefined, uploadNodeProgress(id));
            if (signal.aborted || !isNodeAlive(id)) {
                release();
                return;
            }
            const imported = buildImportedVideoNode(video, file.name, position);
            const completed: CanvasNodeData = { ...imported, id };
            let applied = false;
            setNodes((prev) => {
                if (!prev.some((node) => node.id === id)) return prev;
                applied = true;
                return prev.map((node) => (node.id === id ? completed : node));
            });
            release();
            if (!applied) return;
            setDialogNodeId(id);
        } catch (error) {
            if (signal.aborted) return;
            release();
            if (placeholderAdded) {
                if (!isNodeAlive(id)) return;
                let exists = false;
                setNodes((prev) => {
                    if (!prev.some((node) => node.id === id)) return prev;
                    exists = true;
                    return prev.map((node) =>
                        node.id === id
                            ? { ...node, metadata: { ...node.metadata, fileUpload: "error", errorDetails: error instanceof Error ? error.message : "视频上传失败" } }
                            : node,
                    );
                });
                if (!exists) return;
            }
            console.error("Upload video node failed:", error);
            message.error("视频上传失败");
        } finally {
            release();
            signal.removeEventListener("abort", release);
        }
    }, [isNodeAlive, message, projectId, setDialogNodeId, setNodes, setSelectedConnectionId, setSelectedNodeIds, signal, uploadNodeProgress]);

    const createAudioFileNode = useCallback(async (file: File, position: Position) => {
        const id = `audio-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
        let placeholderAdded = false;
        const release = () => {
            releaseUploadPreview(id);
            setCanvasNodeUploadProgress(projectId, id, null);
        };
        try {
            const placeholder = await createFileUploadPlaceholder(id, file, position);
            if (signal.aborted) return;
            registerUploadPreview(id, file);
            signal.addEventListener("abort", release, { once: true });
            setNodes((prev) => [...prev, placeholder]);
            placeholderAdded = true;
            setSelectedNodeIds(new Set([id]));
            setSelectedConnectionId(null);
            const audio = await uploadMediaFile(file, "audio", undefined, uploadNodeProgress(id));
            if (signal.aborted || !isNodeAlive(id)) {
                release();
                return;
            }
            const audioSize = NODE_DEFAULT_SIZE[CanvasNodeType.Audio];
            const completed: CanvasNodeData = {
                id, type: CanvasNodeType.Audio, title: file.name,
                position: { x: position.x - audioSize.width / 2, y: position.y - audioSize.height / 2 },
                width: audioSize.width, height: audioSize.height,
                metadata: { ...audioMetadata(audio), originalFileName: file.name },
            };
            let applied = false;
            setNodes((prev) => {
                if (!prev.some((node) => node.id === id)) return prev;
                applied = true;
                return prev.map((node) => (node.id === id ? completed : node));
            });
            release();
            if (!applied) return;
            return id;
        } catch (error) {
            if (signal.aborted) return;
            release();
            if (placeholderAdded) {
                if (!isNodeAlive(id)) return;
                let exists = false;
                setNodes((prev) => {
                    if (!prev.some((node) => node.id === id)) return prev;
                    exists = true;
                    return prev.map((node) =>
                        node.id === id
                            ? { ...node, metadata: { ...node.metadata, fileUpload: "error", errorDetails: error instanceof Error ? error.message : "音频上传失败" } }
                            : node,
                    );
                });
                if (!exists) return;
            }
            console.error("Upload audio node failed:", error);
            message.error("音频上传失败");
        } finally {
            release();
            signal.removeEventListener("abort", release);
        }
    }, [isNodeAlive, message, projectId, setNodes, setSelectedConnectionId, setSelectedNodeIds, signal, uploadNodeProgress]);

    return { uploadNodeProgress, createImageFileNode, createVideoFileNode, createAudioFileNode };
}
