"use client";

import { useCallback } from "react";
import type { Dispatch, SetStateAction } from "react";

import { createFileUploadPlaceholder } from "@/features/canvas/lib/canvas-file-upload";
import { registerUploadPreview, releaseUploadPreview } from "@/features/canvas/services/canvas-upload-preview";
import { uploadImage, type UploadedImage } from "@/shared/media/image-storage";
import { uploadMediaFile } from "@/shared/media/file-storage";
import { fitNodeSize } from "../utils/canvas-node-size";
import { audioMetadata, buildImportedVideoNode, imageMetadata } from "../utils/canvas-node-helpers";
import type { CanvasNodeData, Position } from "@/shared/types/canvas";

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
};

// 文件节点上传编排：占位节点 -> 上传进度 -> 成功替换或失败标记，并保证任何终态都释放预览 Blob URL。
export function useCanvasFileNodeUpload({
    setNodes,
    setSelectedNodeIds,
    setSelectedConnectionId,
    setDialogNodeId,
    setPendingPanoramaImport,
    message,
}: UseCanvasFileNodeUploadOptions) {
    // 上传占位节点进度：只更新仍在 uploading 的同一节点，防止完成/失败后覆盖终态。
    const uploadNodeProgress = useCallback((id: string) => (progress: number) => {
        const percent = Math.round(Math.min(1, Math.max(0, progress)) * 100);
        setNodes((prev) => prev.map((node) => node.id === id && node.metadata?.fileUpload === "uploading"
            ? { ...node, metadata: { ...node.metadata, fileUploadProgress: percent } }
            : node));
    }, [setNodes]);

    const createImageFileNode = useCallback(async (file: File, position: Position, choosePanoramaImport = false, successMessage?: string) => {
        const id = `image-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
        try {
            const placeholder = await createFileUploadPlaceholder(id, file, position);
            registerUploadPreview(id, file);
            setNodes((prev) => [...prev, placeholder]);
            setSelectedNodeIds(new Set([id]));
            setSelectedConnectionId(null);
            const image = await uploadImage(file, { onProgress: uploadNodeProgress(id) });
            if (choosePanoramaImport && image.width === image.height * 2) {
                setNodes((prev) => prev.filter((node) => node.id !== id));
                releaseUploadPreview(id);
                setPendingPanoramaImport({ image, title: file.name, position });
                return;
            }
            const size = fitNodeSize(image.width, image.height);
            setNodes((prev) => prev.map((node) => node.id === id ? {
                ...node,
                title: file.name,
                position: { x: position.x - size.width / 2, y: position.y - size.height / 2 },
                width: size.width,
                height: size.height,
                metadata: imageMetadata(image),
            } : node));
            releaseUploadPreview(id);
            setDialogNodeId(id);
            if (successMessage) message.success(successMessage);
        } catch (error) {
            console.error("Upload image node failed:", error);
            setNodes((prev) => prev.map((node) => node.id === id ? { ...node, metadata: { ...node.metadata, fileUpload: "error", fileUploadProgress: undefined, errorDetails: error instanceof Error ? error.message : "图片上传失败" } } : node));
            releaseUploadPreview(id);
            message.error("图片上传失败");
        }
    }, [message, setDialogNodeId, setNodes, setPendingPanoramaImport, setSelectedConnectionId, setSelectedNodeIds, uploadNodeProgress]);

    const createVideoFileNode = useCallback(async (file: File, position: Position) => {
        const id = `video-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
        try {
            const placeholder = await createFileUploadPlaceholder(id, file, position);
            registerUploadPreview(id, file);
            setNodes((prev) => [...prev, placeholder]);
            setSelectedNodeIds(new Set([id]));
            setSelectedConnectionId(null);
            const video = await uploadMediaFile(file, "video", undefined, uploadNodeProgress(id));
            const imported = buildImportedVideoNode(video, file.name, position);
            setNodes((prev) => prev.map((node) => node.id === id ? { ...imported, id } : node));
            releaseUploadPreview(id);
            setDialogNodeId(id);
        } catch (error) {
            console.error("Upload video node failed:", error);
            setNodes((prev) => prev.map((node) => node.id === id ? { ...node, metadata: { ...node.metadata, fileUpload: "error", fileUploadProgress: undefined, errorDetails: error instanceof Error ? error.message : "视频上传失败" } } : node));
            releaseUploadPreview(id);
            message.error("视频上传失败");
        }
    }, [message, setDialogNodeId, setNodes, setSelectedConnectionId, setSelectedNodeIds, uploadNodeProgress]);

    const createAudioFileNode = useCallback(async (file: File, position: Position) => {
        const id = `audio-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
        try {
            const placeholder = await createFileUploadPlaceholder(id, file, position);
            registerUploadPreview(id, file);
            setNodes((prev) => [...prev, placeholder]);
            setSelectedNodeIds(new Set([id]));
            setSelectedConnectionId(null);
            const audio = await uploadMediaFile(file, "audio", undefined, uploadNodeProgress(id));
            setNodes((prev) => prev.map((node) => node.id === id ? { ...node, title: file.name, metadata: audioMetadata(audio) } : node));
            releaseUploadPreview(id);
            return id;
        } catch (error) {
            console.error("Upload audio node failed:", error);
            setNodes((prev) => prev.map((node) => node.id === id ? { ...node, metadata: { ...node.metadata, fileUpload: "error", fileUploadProgress: undefined, errorDetails: error instanceof Error ? error.message : "音频上传失败" } } : node));
            releaseUploadPreview(id);
            message.error("音频上传失败");
        }
    }, [message, setDialogNodeId, setNodes, setSelectedConnectionId, setSelectedNodeIds, uploadNodeProgress]);

    return { uploadNodeProgress, createImageFileNode, createVideoFileNode, createAudioFileNode };
}
