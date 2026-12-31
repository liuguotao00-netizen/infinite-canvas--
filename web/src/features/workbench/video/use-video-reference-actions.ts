

import { nanoid } from "nanoid";








import { uploadMediaFile } from "@/shared/media/file-storage";
import { uploadImage } from "@/shared/media/image-storage";








import { type VideoElementItem, type VideoElementReference } from "@/shared/lib/model-config-pure";
import { effectiveVideoReferenceImageMaxBytes } from "@/shared/lib/video-input-plan";
import { useConfigStore } from "@/shared/stores/use-config-store";




import type { AssetPickerTarget } from "@/features/workbench/services/generation-history/video-workbench-types";
import { isSupportedAudioFile, moveListItem, normalizeKlingElementList } from "@/features/workbench/services/generation-history/video-history";






import type { VideoPageState } from "./use-video-page-state";

/**
 * useVideoReferenceActions：视频工作台拆分出的动作 Hook，依赖参数注入的状态与其他动作，避免页面单文件承载全部闭包。
 */
export function useVideoReferenceActions(state: VideoPageState) {
    const { message, elementFileInputRef, effectiveConfig, updateConfig, setAssetPickerOpen, setAssetPickerTarget, setElementPickerIndex, setElementUploadIndex, referenceLimits } = state;
    const imageCompressEnabled = useConfigStore(
        (store) => store.publicSettings?.generationPolicy?.imageCompressEnabled === true,
    );

    const openAssetPicker = (target: AssetPickerTarget = "general") => {
        setAssetPickerTarget(target);
        setAssetPickerOpen(true);
    };
    const openElementAssetPicker = (index: number) => {
        setElementPickerIndex(index);
        openAssetPicker("element");
    };

    const uploadElementReferences = (index: number) => {
        setElementUploadIndex(index);
        elementFileInputRef.current?.click();
    };

    const updateElementList = (items: VideoElementItem[]) => {
        updateConfig("videoElementList", normalizeKlingElementList(items));
    };

    const updateElementReferences = (elementIndex: number, updater: (references: VideoElementReference[]) => VideoElementReference[]) => {
        const list = normalizeKlingElementList(effectiveConfig.videoElementList);
        updateElementList(list.map((item, index) => (index === elementIndex ? { ...item, references: updater(item.references).slice(0, 4) } : item)));
    };

    const addElementReferences = async (elementIndex: number, files?: FileList | null) => {
        const selectedFiles = Array.from(files || []);
        const list = normalizeKlingElementList(effectiveConfig.videoElementList);
        const current = list[elementIndex];
        if (!current) return;
        const usable = selectedFiles.filter((file) => file.type.startsWith("image/") || file.type.startsWith("video/") || isSupportedAudioFile(file)).slice(0, Math.max(0, 4 - current.references.length));
        const unsupported = selectedFiles.length - usable.length;
        if (unsupported > 0) message.warning("已忽略超出数量或不支持的元素资源");
        const hideLoading = usable.length ? message.loading("正在上传元素资源...", 0) : null;
        try {
            const next = await Promise.all(usable.map(uploadElementReferenceFile));
            const filtered = next.filter((item): item is VideoElementReference => Boolean(item));
            updateElementReferences(elementIndex, (value) => [...value, ...filtered]);
            if (filtered.length) message.success(`已上传 ${filtered.length} 个元素资源`);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "元素资源上传失败");
        } finally {
            hideLoading?.();
        }
    };

    const removeElementReference = (elementIndex: number, id: string) => {
        updateElementReferences(elementIndex, (value) => value.filter((item) => item.id !== id));
    };

    const moveElementReference = (elementIndex: number, index: number, offset: number) => {
        updateElementReferences(elementIndex, (value) => moveListItem(value, index, offset));
    };

    const uploadElementReferenceFile = async (file: File): Promise<VideoElementReference | null> => {
        if (file.type.startsWith("image/")) {
            const maxImageBytes = effectiveVideoReferenceImageMaxBytes(
                referenceLimits.imageMaxBytes,
                file.type,
                file.name,
                imageCompressEnabled,
            );
            if (file.size > maxImageBytes) {
                message.warning(`已忽略「${file.name}」：元素参考图超过 ${Math.round(maxImageBytes / 1024 / 1024)}MB 上限`);
                return null;
            }
            const image = await uploadImage(file);
            return {
                id: nanoid(),
                kind: "image",
                name: file.name,
                type: image.mimeType,
                dataUrl: image.url,
                storageKey: image.storageKey,
                bytes: image.bytes || file.size,
            };
        }
        if (file.type.startsWith("video/")) {
            if (file.size > referenceLimits.videoMaxBytes) {
                message.warning(`已忽略「${file.name}」：元素参考视频超过 ${Math.round(referenceLimits.videoMaxBytes / 1024 / 1024)}MB 上限`);
                return null;
            }
            const video = await uploadMediaFile(file, "video-reference");
            if (video.durationMs && (video.durationMs < 3000 || video.durationMs > 8000)) {
                message.warning(`已忽略「${file.name}」：元素视频时长需在 3–8 秒范围内`);
                return null;
            }
            return { id: nanoid(), kind: "video", name: file.name, type: video.mimeType, url: video.url, storageKey: video.storageKey, bytes: video.bytes, width: video.width, height: video.height, durationMs: video.durationMs };
        }
        if (isSupportedAudioFile(file)) {
            if (file.size > referenceLimits.audioMaxBytes) {
                message.warning(`已忽略「${file.name}」：元素参考音频超过 ${Math.round(referenceLimits.audioMaxBytes / 1024 / 1024)}MB 上限`);
                return null;
            }
            const audio = await uploadMediaFile(file, "audio-reference");
            if (audio.durationMs && (audio.durationMs < 5000 || audio.durationMs > 30000)) {
                message.warning(`已忽略「${file.name}」：元素音频时长需在 5–30 秒范围内`);
                return null;
            }
            return { id: nanoid(), kind: "audio", name: file.name, type: audio.mimeType, url: audio.url, storageKey: audio.storageKey, durationMs: audio.durationMs };
        }
        return null;
    };


    return {
        openAssetPicker,
        openElementAssetPicker,
        uploadElementReferences,
        updateElementList,
        updateElementReferences,
        addElementReferences,
        removeElementReference,
        moveElementReference,
        uploadElementReferenceFile,
    };
}

export type VideoReferenceActions = ReturnType<typeof useVideoReferenceActions>;
