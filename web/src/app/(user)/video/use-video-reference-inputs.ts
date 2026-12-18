"use client";

import { useState } from "react";
import { nanoid } from "nanoid";

import type { ReferenceImage } from "@/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/types/media";
import type { GenerationLog, GenerationResult } from "@/services/generation-history/video-workbench-types";
import { filterAudioReferencesByDuration, isSupportedAudioFile, mediaReferenceUsedByGeneration, referenceUsedByGeneration, type ReferenceLimitSet } from "@/services/generation-history/video-history";
import { deleteStoredMedia, uploadMediaFile } from "@/services/file-storage";
import { deleteStoredImages, uploadImage } from "@/services/image-storage";

type MessageApi = {
    warning: (content: string) => void;
    error: (content: string) => void;
    success: (content: string) => void;
    loading: (content: string, duration?: number) => () => void;
};

/** 视频工作台参考素材：参考图/首尾帧/参考视频/参考音频的增删与上传。 */
export function useVideoReferenceInputs({
    message,
    referenceLimits,
    referenceImageLimit,
    videoReferenceLimit,
    logs,
    results,
}: {
    message: MessageApi;
    referenceLimits: ReferenceLimitSet;
    referenceImageLimit: number;
    videoReferenceLimit: number;
    logs: GenerationLog[];
    results: GenerationResult[];
}) {
    const [references, setReferences] = useState<ReferenceImage[]>([]);
    const [firstFrame, setFirstFrame] = useState<ReferenceImage | null>(null);
    const [lastFrame, setLastFrame] = useState<ReferenceImage | null>(null);
    const [videoReferences, setVideoReferences] = useState<ReferenceVideo[]>([]);
    const [audioReferences, setAudioReferences] = useState<ReferenceAudio[]>([]);

    const addReferences = async (files?: FileList | null) => {
        const selectedFiles = Array.from(files || []);
        const unsupported = selectedFiles.filter(
            (file) =>
                !(file.type.startsWith("image/") && referenceImageLimit > 0) &&
                !(file.type.startsWith("video/") && videoReferenceLimit > 0) &&
                !(isSupportedAudioFile(file) && referenceLimits.audios > 0),
        );
        if (unsupported.length) message.warning("已忽略当前模型不支持的参考素材");
        const imageFiles = selectedFiles
            .filter((file) => file.type.startsWith("image/") && file.size <= referenceLimits.imageMaxBytes)
            .slice(0, Math.max(0, referenceImageLimit - references.length));
        const videoFiles = selectedFiles
            .filter((file) => file.type.startsWith("video/") && file.size <= referenceLimits.videoMaxBytes)
            .slice(0, Math.max(0, videoReferenceLimit - videoReferences.length));
        const audioFiles = selectedFiles
            .filter((file) => isSupportedAudioFile(file) && file.size <= referenceLimits.audioMaxBytes)
            .slice(0, Math.max(0, referenceLimits.audios - audioReferences.length));
        if (selectedFiles.some((file) => file.type.startsWith("image/") && file.size > referenceLimits.imageMaxBytes)) {
            message.warning(`已忽略超过 ${Math.round(referenceLimits.imageMaxBytes / 1024 / 1024)}MB 的参考图`);
        }
        if (selectedFiles.some((file) => file.type.startsWith("video/") && file.size > referenceLimits.videoMaxBytes)) {
            message.warning(`已忽略超过 ${Math.round(referenceLimits.videoMaxBytes / 1024 / 1024)}MB 的参考视频`);
        }
        if (selectedFiles.some((file) => isSupportedAudioFile(file) && file.size > referenceLimits.audioMaxBytes)) {
            message.warning(`已忽略超过 ${Math.round(referenceLimits.audioMaxBytes / 1024 / 1024)}MB 的参考音频`);
        }
        const hideLoading = imageFiles.length ? message.loading("正在上传参考图...", 0) : null;
        try {
            const nextReferences = await Promise.all(
                imageFiles.map(async (file) => {
                    const image = await uploadImage(file);
                    return { id: nanoid(), name: file.name, type: image.mimeType, dataUrl: image.url, storageKey: image.storageKey };
                }),
            );
            const nextVideoReferences = await Promise.all(
                videoFiles.map(async (file) => {
                    const video = await uploadMediaFile(file, "video-reference");
                    return { id: nanoid(), name: file.name, type: video.mimeType, url: video.url, storageKey: video.storageKey, bytes: video.bytes, width: video.width, height: video.height, durationMs: video.durationMs };
                }),
            );
            const uploadedAudioReferences = await Promise.all(
                audioFiles.map(async (file) => {
                    const audio = await uploadMediaFile(file, "audio-reference");
                    return { id: nanoid(), name: file.name, type: audio.mimeType, url: audio.url, storageKey: audio.storageKey, durationMs: audio.durationMs };
                }),
            );
            const nextAudioReferences = filterAudioReferencesByDuration(audioReferences, uploadedAudioReferences, referenceLimits, message.warning);
            setReferences((value) => [...value, ...nextReferences].slice(0, referenceImageLimit));
            setVideoReferences((value) => [...value, ...nextVideoReferences].slice(0, videoReferenceLimit));
            setAudioReferences((value) => [...value, ...nextAudioReferences].slice(0, referenceLimits.audios));
            if (nextReferences.length) message.success(`已上传 ${nextReferences.length} 张参考图`);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "参考素材上传失败");
        } finally {
            hideLoading?.();
        }
    };

    const uploadFrameReference = async (slot: "first" | "last", files?: FileList | null) => {
        const file = Array.from(files || []).find((item) => item.type.startsWith("image/"));
        if (!file) {
            message.error("请选择首尾帧图片");
            return;
        }
        if (file.size > referenceLimits.imageMaxBytes) {
            message.warning(`已忽略超过 ${Math.round(referenceLimits.imageMaxBytes / 1024 / 1024)}MB 的首尾帧图片`);
            return;
        }
        const hideLoading = message.loading(slot === "first" ? "正在上传首帧..." : "正在上传尾帧...", 0);
        try {
            const image = await uploadImage(file);
            const next = { id: nanoid(), name: file.name, type: image.mimeType, dataUrl: image.url, storageKey: image.storageKey };
            slot === "first" ? setFirstFrame(next) : setLastFrame(next);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "首尾帧上传失败");
        } finally {
            hideLoading();
        }
    };

    const addReferencesFromClipboard = async () => {
        if (!referenceImageLimit) {
            message.warning("当前模型不支持参考图");
            return;
        }
        try {
            const items = await navigator.clipboard.read();
            const blobs = await Promise.all(items.flatMap((item) => item.types.filter((type) => type.startsWith("image/")).map((type) => item.getType(type))));
            if (!blobs.length) {
                message.error("剪切板里没有可读取的图片");
                return;
            }
            const nextReferences = await Promise.all(
                blobs.slice(0, Math.max(0, referenceImageLimit - references.length)).map(async (blob, index) => {
                    const image = await uploadImage(blob);
                    return { id: nanoid(), name: `clipboard-${index + 1}.png`, type: image.mimeType, dataUrl: image.url, storageKey: image.storageKey };
                }),
            );
            setReferences((value) => [...value, ...nextReferences].slice(0, referenceImageLimit));
            message.success(`已读取 ${nextReferences.length} 张参考图`);
        } catch {
            message.error("剪切板里没有可读取的图片");
        }
    };

    const setFrameFromClipboard = async (slot: "first" | "last") => {
        try {
            const items = await navigator.clipboard.read();
            const blobs = await Promise.all(items.flatMap((item) => item.types.filter((type) => type.startsWith("image/")).map((type) => item.getType(type))));
            const blob = blobs[0];
            if (!blob) {
                message.error("剪切板里没有可读取的图片");
                return;
            }
            if (blob.size > referenceLimits.imageMaxBytes) {
                message.warning(`已忽略超过 ${Math.round(referenceLimits.imageMaxBytes / 1024 / 1024)}MB 的首尾帧图片`);
                return;
            }
            const hideLoading = message.loading(slot === "first" ? "正在读取首帧..." : "正在读取尾帧...", 0);
            try {
                const image = await uploadImage(blob);
                const next = { id: nanoid(), name: slot === "first" ? "clipboard-first-frame.png" : "clipboard-last-frame.png", type: image.mimeType, dataUrl: image.url, storageKey: image.storageKey };
                slot === "first" ? setFirstFrame(next) : setLastFrame(next);
                message.success(slot === "first" ? "已读取首帧" : "已读取尾帧");
            } finally {
                hideLoading();
            }
        } catch {
            message.error("剪切板里没有可读取的图片");
        }
    };

    const addVideoReferencesFromClipboard = async () => {
        try {
            const items = await navigator.clipboard.read();
            const blobs = await Promise.all(items.flatMap((item) => item.types.filter((type) => type.startsWith("video/")).map((type) => item.getType(type))));
            if (!blobs.length) {
                message.error("剪切板里没有可读取的视频");
                return;
            }
            const usable = blobs.filter((blob) => blob.size <= referenceLimits.videoMaxBytes).slice(0, Math.max(0, videoReferenceLimit - videoReferences.length));
            if (blobs.some((blob) => blob.size > referenceLimits.videoMaxBytes)) message.warning(`已忽略超过 ${referenceLimits.videoMaxBytes / 1024 / 1024}MB 的参考视频`);
            const nextVideoReferences = await Promise.all(
                usable.map(async (blob, index) => {
                    const video = await uploadMediaFile(blob, "video-reference");
                    return { id: nanoid(), name: `clipboard-video-${index + 1}.mp4`, type: video.mimeType, url: video.url, storageKey: video.storageKey, bytes: video.bytes, width: video.width, height: video.height, durationMs: video.durationMs };
                }),
            );
            setVideoReferences((value) => [...value, ...nextVideoReferences].slice(0, videoReferenceLimit));
            message.success(`已读取 ${nextVideoReferences.length} 个参考视频`);
        } catch {
            message.error("剪切板里没有可读取的视频");
        }
    };

    const addAudioReferencesFromClipboard = async () => {
        try {
            const items = await navigator.clipboard.read();
            const blobs = await Promise.all(items.flatMap((item) => item.types.filter((type) => type.startsWith("audio/")).map((type) => item.getType(type))));
            if (!blobs.length) {
                message.error("剪切板里没有可读取的音频");
                return;
            }
            const usable = blobs.filter((blob) => blob.size <= referenceLimits.audioMaxBytes).slice(0, Math.max(0, referenceLimits.audios - audioReferences.length));
            if (blobs.some((blob) => blob.size > referenceLimits.audioMaxBytes)) message.warning(`已忽略超过 ${Math.round(referenceLimits.audioMaxBytes / 1024 / 1024)}MB 的参考音频`);
            const uploadedAudioReferences = await Promise.all(
                usable.map(async (blob, index) => {
                    const audio = await uploadMediaFile(blob, "audio-reference");
                    return { id: nanoid(), name: `clipboard-audio-${index + 1}.mp3`, type: audio.mimeType, url: audio.url, storageKey: audio.storageKey, durationMs: audio.durationMs };
                }),
            );
            const nextAudioReferences = filterAudioReferencesByDuration(audioReferences, uploadedAudioReferences, referenceLimits, message.warning);
            setAudioReferences((value) => [...value, ...nextAudioReferences].slice(0, referenceLimits.audios));
            message.success(`已读取 ${nextAudioReferences.length} 个参考音频`);
        } catch {
            message.error("剪切板里没有可读取的音频");
        }
    };

    const removeReference = async (id: string) => {
        const reference = references.find((item) => item.id === id);
        setReferences((value) => value.filter((ref) => ref.id !== id));
        if (!reference?.storageKey || referenceUsedByGeneration(reference, logs, results)) return;
        try {
            await deleteStoredImages([reference.storageKey]);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "参考图文件删除失败");
        }
    };

    const removeFrameReference = async (slot: "first" | "last") => {
        const reference = slot === "first" ? firstFrame : lastFrame;
        slot === "first" ? setFirstFrame(null) : setLastFrame(null);
        if (!reference?.storageKey || referenceUsedByGeneration(reference, logs, results)) return;
        try {
            await deleteStoredImages([reference.storageKey]);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "首尾帧文件删除失败");
        }
    };

    const removeVideoReference = async (id: string) => {
        const reference = videoReferences.find((item) => item.id === id);
        setVideoReferences((value) => value.filter((ref) => ref.id !== id));
        if (!reference?.storageKey || mediaReferenceUsedByGeneration(reference.storageKey, logs, results)) return;
        try {
            await deleteStoredMedia([reference.storageKey]);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "参考视频文件删除失败");
        }
    };

    const removeAudioReference = async (id: string) => {
        const reference = audioReferences.find((item) => item.id === id);
        setAudioReferences((value) => value.filter((ref) => ref.id !== id));
        if (!reference?.storageKey || mediaReferenceUsedByGeneration(reference.storageKey, logs, results)) return;
        try {
            await deleteStoredMedia([reference.storageKey]);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "参考音频文件删除失败");
        }
    };

    return {
        references,
        setReferences,
        firstFrame,
        setFirstFrame,
        lastFrame,
        setLastFrame,
        videoReferences,
        setVideoReferences,
        audioReferences,
        setAudioReferences,
        addReferences,
        uploadFrameReference,
        addReferencesFromClipboard,
        setFrameFromClipboard,
        addVideoReferencesFromClipboard,
        addAudioReferencesFromClipboard,
        removeReference,
        removeFrameReference,
        removeVideoReference,
        removeAudioReference,
    };
}
