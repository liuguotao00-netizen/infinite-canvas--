import {
    resolveVideoMergeOutputDimensions,
    validateMergeItems,
    type CanvasVideoMergeItem,
} from "../domain/video-merge";

interface VideoMergePorts {
    resolveVideoUrl(item: CanvasVideoMergeItem): Promise<string>;
    downloadVideoBlob(url: string): Promise<Blob>;
    mergeBlobs(
        blobs: readonly Blob[],
        options: { width: number; height: number; totalDurationMs?: number },
        signal: AbortSignal,
        onProgress?: (percent: number) => void,
    ): Promise<Blob>;
}

export type VideoMergeProgress = {
    stage: "downloading" | "merging" | "uploading";
    percent: number;
    label: string;
};

/**
 * 多视频拼接应用用例（依赖倒置，零浏览器/React 耦合）：
 * 校验输入 → 依次拉取各段视频原件 → 委托 FFmpeg 适配器标准化并无缝合并 → 返回标准 MP4 File。
 */
export function createVideoMergeUseCase(ports: VideoMergePorts) {
    return {
        async merge(
            items: readonly CanvasVideoMergeItem[],
            signal: AbortSignal,
            onProgress?: (progress: VideoMergeProgress) => void,
        ): Promise<{ file: File; width: number; height: number; totalDurationMs: number }> {
            const validationError = validateMergeItems(items);
            if (validationError) throw new Error(validationError);
            signal.throwIfAborted();

            const blobs: Blob[] = [];
            let totalDurationMs = 0;
            for (let i = 0; i < items.length; i += 1) {
                signal.throwIfAborted();
                const item = items[i]!;
                onProgress?.({
                    stage: "downloading",
                    percent: Math.round((i / items.length) * 35),
                    label: `正在准备第 ${i + 1}/${items.length} 段视频…`,
                });
                const url = await ports.resolveVideoUrl(item);
                if (!url) throw new Error(`无法读取视频原件：${item.title}`);
                const blob = await ports.downloadVideoBlob(url);
                signal.throwIfAborted();
                blobs.push(blob);
                totalDurationMs += item.durationMs && item.durationMs > 0 ? item.durationMs : 5000;
            }

            const dimensions = resolveVideoMergeOutputDimensions(items);
            onProgress?.({ stage: "merging", percent: 38, label: "正在合并视频…" });
            const mergedBlob = await ports.mergeBlobs(
                blobs,
                { width: dimensions.width, height: dimensions.height, totalDurationMs },
                signal,
                (adapterPct) => {
                    const mapped = Math.min(92, 38 + Math.round(adapterPct * 0.54));
                    onProgress?.({ stage: "merging", percent: mapped, label: "正在标准化并拼接视频…" });
                },
            );
            signal.throwIfAborted();
            onProgress?.({ stage: "uploading", percent: 95, label: "正在保存合并结果到画布…" });
            const file = new File([mergedBlob], `merged-video-${Date.now()}.mp4`, { type: "video/mp4" });
            return { file, width: dimensions.width, height: dimensions.height, totalDurationMs };
        },
    };
}
