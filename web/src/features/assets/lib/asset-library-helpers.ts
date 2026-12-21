import { assetCategoryLabel } from "@/shared/lib/asset-category";
import { resourceStorageLabel } from "@/shared/lib/resource-storage-status";
import { formatBytes } from "@/shared/lib/image-utils";
import { assetSizeLabel, audioAverageBitrateKbps, formatAssetClock, formatAssetDateTime, imageResolutionTierLabel, isLosslessAudioMimeType, mediaAspectRatioLabel, mediaFormatLabel, videoResolutionTierLabel } from "@/shared/lib/media-spec";
import type { Asset, AssetKind } from "@/features/asset-state";

export const ASSET_LIBRARY_QUERY_KEY = ["asset-library"] as const;
export const ASSET_FOLDER_QUERY_KEY = ["asset-folders"] as const;

export const kindOptions = [
    { label: "全部", value: "all" },
    { label: "文本", value: "text" },
    { label: "图片", value: "image" },
    { label: "视频", value: "video" },
    { label: "音频", value: "audio" },
];

export function assetPrompt(asset: Asset) {
    const prompt = typeof asset.metadata?.prompt === "string" ? asset.metadata.prompt.trim() : "";
    if (prompt) return prompt;
    if (asset.kind === "text") return asset.data.content;
    return asset.title;
}

export function assetArchiveFacts(asset: Asset) {
    const facts: Array<{ label: string; value: string }> = [
        { label: "类型", value: assetKindLabel(asset.kind) },
        { label: "分类", value: assetCategoryLabel(asset.category) },
    ];
    if (asset.kind === "image" || asset.kind === "video") {
        const tier = asset.kind === "video" ? videoResolutionTierLabel(asset.data.width, asset.data.height) : imageResolutionTierLabel(asset.data.width, asset.data.height);
        facts.push({ label: "清晰度", value: tier || "未知" });
        facts.push({ label: "画幅", value: mediaAspectRatioLabel(asset.data.width, asset.data.height) || "未知" });
        facts.push({ label: "尺寸", value: assetSizeLabel(asset.data.width, asset.data.height) });
    }
    if (asset.kind === "video" || asset.kind === "audio") {
        facts.push({ label: "时长", value: formatAssetClock(asset.data.durationMs) || "未知" });
    }
    if (asset.kind === "audio") {
        const bitrate = audioAverageBitrateKbps(asset.data.bytes, asset.data.durationMs);
        if (bitrate) facts.push({ label: isLosslessAudioMimeType(asset.data.mimeType) ? "码率（无损）" : "平均码率", value: `${bitrate} kbps` });
    }
    if (asset.kind !== "text") {
        facts.push({ label: "大小", value: formatBytes(asset.data.bytes || 0) || "未知" });
        facts.push({ label: "格式", value: mediaFormatLabel(asset.data.mimeType) || "未知" });
        facts.push({ label: "存储", value: resourceStorageLabel(asset.data.storageKey) });
    }
    facts.push({ label: "来源", value: asset.source || "未标注" });
    facts.push({ label: "创建", value: formatAssetDateTime(asset.createdAt) });
    facts.push({ label: "更新", value: formatAssetDateTime(asset.updatedAt) });
    return facts;
}

export function assetSearchText(asset: Asset) {
    return [asset.title, asset.source || "", asset.category || "", (asset.tags || []).join(" "), asset.kind === "text" ? asset.data.content : asset.data.mimeType].join(" ").toLowerCase();
}

export function assetKindLabel(kind: AssetKind) {
    if (kind === "image") return "图片";
    if (kind === "video") return "视频";
    if (kind === "audio") return "音频";
    return "文本";
}

export function facetCounts(options: Array<{ label: string; value: string }>, remote: Record<string, number> | undefined, local: Asset[], keyOf: (asset: Asset) => string) {
    const counts = new Map<string, number>();
    options.forEach((option) => {
        if (remote) {
            if (option.value === "all" || option.value === "") counts.set(option.value, Object.values(remote).reduce((sum, value) => sum + value, 0));
            else counts.set(option.value, remote[option.value === "uncategorized" ? "" : option.value] || 0);
            return;
        }
        if (option.value === "all" || option.value === "") counts.set(option.value, local.length);
        else counts.set(option.value, local.filter((asset) => keyOf(asset) === option.value).length);
    });
    return counts;
}
