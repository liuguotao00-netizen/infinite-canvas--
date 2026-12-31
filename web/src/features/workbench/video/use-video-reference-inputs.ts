import { useState } from "react";
import { nanoid } from "nanoid";

import type { ReferenceImage } from "@/shared/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { effectiveVideoReferenceImageMaxBytes, planVideoInput } from "@/shared/lib/video-input-plan";
import { useConfigStore } from "@/shared/stores/use-config-store";
import type { GenerationLog, GenerationResult } from "@/features/workbench/services/generation-history/video-workbench-types";
import { filterAudioReferencesByDuration, isSupportedAudioFile, mediaReferenceUsedByGeneration, referenceUsedByGeneration } from "@/features/workbench/services/generation-history/video-history";
import { deleteStoredMedia, uploadMediaFile } from "@/shared/media/file-storage";
import { deleteStoredImages, uploadImage } from "@/shared/media/image-storage";

type MessageApi = {
    warning: (content: string) => void;
    error: (content: string) => void;
    success: (content: string) => void;
    loading: (content: string, duration?: number) => () => void;
};

/** 视频工作台参考素材：与规范输入共用模式支持、交集限额；不支持或超限时明确提示且不静默截断。 */
export function useVideoReferenceInputs({
    message,
    config,
    model,
    logs,
    results,
}: {
    message: MessageApi;
    config: AiConfig;
    model: string;
    logs: GenerationLog[];
    results: GenerationResult[];
}) {
    const [references, setReferences] = useState<ReferenceImage[]>([]);
    const [firstFrame, setFirstFrame] = useState<ReferenceImage | null>(null);
    const [lastFrame, setLastFrame] = useState<ReferenceImage | null>(null);
    const [videoReferences, setVideoReferences] = useState<ReferenceVideo[]>([]);
    const [audioReferences, setAudioReferences] = useState<ReferenceAudio[]>([]);
    const imageCompressEnabled = useConfigStore(
        (state) => state.publicSettings?.generationPolicy?.imageCompressEnabled === true,
    );
    const plan = planVideoInput(
        config,
        model,
        { references, firstFrame, lastFrame, videoReferences, audioReferences },
        { imageCompressEnabled },
    );
    const limits = plan.modelLimits;

    const addReferences = async (files?: FileList | null) => {
        const selectedFiles = Array.from(files || []);
        const support = plan.support;
        const imageCandidates: File[] = [];
        const videoCandidates: File[] = [];
        const audioCandidates: File[] = [];
        const warned = new Set<string>();
        const warn = (text: string) => {
            if (warned.has(text)) return;
            warned.add(text);
            message.warning(text);
        };
        for (const file of selectedFiles) {
            if (file.type.startsWith("image/")) {
                if (!support.images) {
                    warn("当前模式不支持参考图片");
                    continue;
                }
                if (limits.images <= 0) {
                    warn("当前模型不支持参考图片");
                    continue;
                }
                const maxImageBytes = effectiveVideoReferenceImageMaxBytes(
                    limits.imageMaxBytes,
                    file.type,
                    file.name,
                    imageCompressEnabled,
                );
                if (file.size > maxImageBytes) {
                    warn(`已忽略「${file.name}」：参考图超过 ${Math.round(maxImageBytes / 1024 / 1024)}MB 上限`);
                    continue;
                }
                imageCandidates.push(file);
                continue;
            }
            if (file.type.startsWith("video/")) {
                if (!support.videos) {
                    warn("当前模式不支持参考视频");
                    continue;
                }
                if (limits.videos <= 0) {
                    warn("当前模型不支持参考视频");
                    continue;
                }
                if (file.size > limits.videoMaxBytes) {
                    warn(`已忽略「${file.name}」：参考视频超过 ${Math.round(limits.videoMaxBytes / 1024 / 1024)}MB 上限`);
                    continue;
                }
                videoCandidates.push(file);
                continue;
            }
            if (isSupportedAudioFile(file)) {
                if (!support.audios) {
                    warn("当前模式不支持参考音频");
                    continue;
                }
                if (limits.audios <= 0) {
                    warn("当前模型不支持参考音频");
                    continue;
                }
                if (file.size > limits.audioMaxBytes) {
                    warn(`已忽略「${file.name}」：参考音频超过 ${Math.round(limits.audioMaxBytes / 1024 / 1024)}MB 上限`);
                    continue;
                }
                audioCandidates.push(file);
                continue;
            }
            warn("已忽略当前模型不支持的参考素材");
        }
        const imageRemaining = support.images ? Math.max(0, plan.imageLimit - plan.effectiveCounts.image) : 0;
        const videoRemaining = support.videos ? Math.max(0, limits.videos - plan.effective.videoReferences.length) : 0;
        const audioRemaining = support.audios ? Math.max(0, limits.audios - plan.effective.audioReferences.length) : 0;
        const imageFiles = imageCandidates.slice(0, imageRemaining);
        const videoFiles = videoCandidates.slice(0, videoRemaining);
        const audioFiles = audioCandidates.slice(0, audioRemaining);
        if (imageCandidates.length > imageFiles.length) {
            warn(plan.imageLimit > 0 ? `当前模式最多 ${plan.imageLimit} 张图片（含首尾帧），已忽略 ${imageCandidates.length - imageFiles.length} 张超出参考图` : "当前模式不支持图片引用");
        }
        if (videoCandidates.length > videoFiles.length) {
            warn(limits.videos > 0 ? `当前模式参考视频最多 ${limits.videos} 个，已忽略 ${videoCandidates.length - videoFiles.length} 个超出视频` : "当前模型不支持参考视频");
        }
        if (audioCandidates.length > audioFiles.length) {
            warn(limits.audios > 0 ? `当前模式参考音频最多 ${limits.audios} 个，已忽略 ${audioCandidates.length - audioFiles.length} 个超出音频` : "当前模型不支持参考音频");
        }
        if (!imageFiles.length && !videoFiles.length && !audioFiles.length) return;
        const hideLoading = imageFiles.length ? message.loading("正在上传参考图...", 0) : null;
        try {
            const nextReferences = await Promise.all(
                imageFiles.map(async (file) => {
                    const image = await uploadImage(file);
                    return { id: nanoid(), name: file.name, type: image.mimeType, dataUrl: image.url, storageKey: image.storageKey, bytes: image.bytes || file.size };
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
            const nextAudioReferences = filterAudioReferencesByDuration(audioReferences, uploadedAudioReferences, limits, message.warning);
            if (nextReferences.length) setReferences((value) => [...value, ...nextReferences]);
            if (nextVideoReferences.length) setVideoReferences((value) => [...value, ...nextVideoReferences]);
            if (nextAudioReferences.length) setAudioReferences((value) => [...value, ...nextAudioReferences]);
            if (nextReferences.length) message.success(`已上传 ${nextReferences.length} 张参考图`);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "参考素材上传失败");
        } finally {
            hideLoading?.();
        }
    };

    const uploadFrameReference = async (slot: "first" | "last", files?: FileList | null) => {
        if (!plan.support.frames) {
            message.warning("当前模式不支持首尾帧，请切换模式");
            return;
        }
        const file = Array.from(files || []).find((item) => item.type.startsWith("image/"));
        if (!file) {
            message.error("请选择首尾帧图片");
            return;
        }
        const maxFrameBytes = effectiveVideoReferenceImageMaxBytes(
            limits.imageMaxBytes,
            file.type,
            file.name,
            imageCompressEnabled,
        );
        if (file.size > maxFrameBytes) {
            message.warning(`已忽略「${file.name}」：首尾帧图片超过 ${Math.round(maxFrameBytes / 1024 / 1024)}MB 上限`);
            return;
        }
        const existing = slot === "first" ? firstFrame : lastFrame;
        if (!existing && plan.imageLimit > 0 && plan.effectiveCounts.image >= plan.imageLimit) {
            message.warning(`当前模式最多 ${plan.imageLimit} 张图片（含首尾帧）`);
            return;
        }
        const hideLoading = message.loading(slot === "first" ? "正在上传首帧..." : "正在上传尾帧...", 0);
        try {
            const image = await uploadImage(file);
            const next = { id: nanoid(), name: file.name, type: image.mimeType, dataUrl: image.url, storageKey: image.storageKey, bytes: image.bytes || file.size };
            slot === "first" ? setFirstFrame(next) : setLastFrame(next);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "首尾帧上传失败");
        } finally {
            hideLoading();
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
        removeReference,
        removeFrameReference,
        removeVideoReference,
        removeAudioReference,
    };
}
