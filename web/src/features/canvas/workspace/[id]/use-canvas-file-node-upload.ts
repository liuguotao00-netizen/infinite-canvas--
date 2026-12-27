import { useCallback } from "react";
import type { Dispatch, SetStateAction } from "react";

import { createFileUploadPlaceholder } from "@/features/canvas/lib/canvas-file-upload";
import { registerUploadPreview, releaseUploadPreview } from "@/features/canvas/services/canvas-upload-preview";
import { uploadImage, type UploadedImage } from "@/shared/media/image-storage";
import { uploadMediaFile } from "@/shared/media/file-storage";
import { fitNodeSize } from "../utils/canvas-node-size";
import { audioMetadata, buildImportedVideoNode, imageMetadata } from "../utils/canvas-node-helpers";
import { runWithCanvasChangeOrigin } from "@/features/canvas/services/canvas-change-context";
import { NODE_DEFAULT_SIZE } from "../constants";
import { CanvasNodeType, type CanvasNodeData, type Position } from "@/shared/types/canvas";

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
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    setSelectedNodeIds: Dispatch<SetStateAction<Set<string>>>;
    setSelectedConnectionId: Dispatch<SetStateAction<string | null>>;
    setDialogNodeId: Dispatch<SetStateAction<string | null>>;
    setPendingPanoramaImport: Dispatch<SetStateAction<PendingPanoramaImport | null>>;
    message: UploadMessage;
    signal: AbortSignal;
    projectId: string;
};

// 文件节点上传编排：占位节点 -> 上传进度 -> 成功替换或失败标记，并保证任何终态都释放预览 Blob URL。
export function useCanvasFileNodeUpload({
    signal,
    setNodes,
    setSelectedNodeIds,
    setSelectedConnectionId,
    setDialogNodeId,
    setPendingPanoramaImport,
    message,
}: UseCanvasFileNodeUploadOptions) {
    // 上传占位节点进度：只更新仍在 uploading 的同一节点，防止完成/失败后覆盖终态。
    const uploadNodeProgress = useCallback((id: string) => (progress: number) => {
        if (signal.aborted) return;
        const percent = Math.round(Math.min(1, Math.max(0, progress)) * 100);
        runWithCanvasChangeOrigin({ kind: "preview" }, () => setNodes((prev) => prev.map((node) => node.id === id && node.metadata?.fileUpload === "uploading"
            ? { ...node, metadata: { ...node.metadata, fileUploadProgress: percent } }
            : node)));
    }, [setNodes]);

    const createImageFileNode = useCallback(async (file: File, position: Position, choosePanoramaImport = false, successMessage?: string) => {
        const id = `image-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
        const release = () => releaseUploadPreview(id);
        try {
            const placeholder = await createFileUploadPlaceholder(id, file, position);
            if (signal.aborted) return;
            registerUploadPreview(id, file);
            signal.addEventListener("abort", release, { once: true });
            setNodes((prev) => [...prev, placeholder]);
            setSelectedNodeIds(new Set([id]));
            setSelectedConnectionId(null);
            const image = await uploadImage(file, { onProgress: uploadNodeProgress(id) });
            if (signal.aborted) return;
            if (choosePanoramaImport && image.width === image.height * 2) {
                setNodes((prev) => prev.filter((node) => node.id !== id));
                releaseUploadPreview(id);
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
            setNodes((prev) => prev.map((node) => node.id === id ? completed : node));
            releaseUploadPreview(id);
            setDialogNodeId(id);
            if (successMessage) message.success(successMessage);
        } catch (error) {
            if (signal.aborted) return;
            console.error("Upload image node failed:", error);
            setNodes((prev) => prev.map((node) => node.id === id ? { ...node, metadata: { ...node.metadata, fileUpload: "error", fileUploadProgress: undefined, errorDetails: error instanceof Error ? error.message : "图片上传失败" } } : node));
            releaseUploadPreview(id);
            message.error("图片上传失败");
        } finally {
            signal.removeEventListener("abort", release);
        }
    }, [signal, message, setDialogNodeId, setNodes, setPendingPanoramaImport, setSelectedConnectionId, setSelectedNodeIds, uploadNodeProgress]);

    const createVideoFileNode = useCallback(async (file: File, position: Position) => {
        const id = `video-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
        const release = () => releaseUploadPreview(id);
        try {
            const placeholder = await createFileUploadPlaceholder(id, file, position);
            if (signal.aborted) return;
            registerUploadPreview(id, file);
            signal.addEventListener("abort", release, { once: true });
            setNodes((prev) => [...prev, placeholder]);
            setSelectedNodeIds(new Set([id]));
            setSelectedConnectionId(null);
            const video = await uploadMediaFile(file, "video", undefined, uploadNodeProgress(id));
            if (signal.aborted) return;
            const imported = buildImportedVideoNode(video, file.name, position);
            const completed: CanvasNodeData = { ...imported, id };
            setNodes((prev) => prev.map((node) => node.id === id ? completed : node));
            releaseUploadPreview(id);
            setDialogNodeId(id);
        } catch (error) {
            if (signal.aborted) return;
            console.error("Upload video node failed:", error);
            setNodes((prev) => prev.map((node) => node.id === id ? { ...node, metadata: { ...node.metadata, fileUpload: "error", fileUploadProgress: undefined, errorDetails: error instanceof Error ? error.message : "视频上传失败" } } : node));
            releaseUploadPreview(id);
            message.error("视频上传失败");
        } finally {
            signal.removeEventListener("abort", release);
        }
    }, [signal, message, setDialogNodeId, setNodes, setSelectedConnectionId, setSelectedNodeIds, uploadNodeProgress]);

    const createAudioFileNode = useCallback(async (file: File, position: Position) => {
        const id = `audio-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
        const release = () => releaseUploadPreview(id);
        try {
            const placeholder = await createFileUploadPlaceholder(id, file, position);
            if (signal.aborted) return;
            registerUploadPreview(id, file);
            signal.addEventListener("abort", release, { once: true });
            setNodes((prev) => [...prev, placeholder]);
            setSelectedNodeIds(new Set([id]));
            setSelectedConnectionId(null);
            const audio = await uploadMediaFile(file, "audio", undefined, uploadNodeProgress(id));
            if (signal.aborted) return;
            const audioSize = NODE_DEFAULT_SIZE[CanvasNodeType.Audio];
            const completed: CanvasNodeData = {
                id, type: CanvasNodeType.Audio, title: file.name,
                position: { x: position.x - audioSize.width / 2, y: position.y - audioSize.height / 2 },
                width: audioSize.width, height: audioSize.height,
                metadata: { ...audioMetadata(audio), originalFileName: file.name },
            };
            setNodes((prev) => prev.map((node) => node.id === id ? completed : node));
            releaseUploadPreview(id);
            return id;
        } catch (error) {
            if (signal.aborted) return;
            console.error("Upload audio node failed:", error);
            setNodes((prev) => prev.map((node) => node.id === id ? { ...node, metadata: { ...node.metadata, fileUpload: "error", fileUploadProgress: undefined, errorDetails: error instanceof Error ? error.message : "音频上传失败" } } : node));
            releaseUploadPreview(id);
            message.error("音频上传失败");
        } finally {
            signal.removeEventListener("abort", release);
        }
    }, [signal, message, setDialogNodeId, setNodes, setSelectedConnectionId, setSelectedNodeIds, uploadNodeProgress]);

    return { uploadNodeProgress, createImageFileNode, createVideoFileNode, createAudioFileNode };
}
