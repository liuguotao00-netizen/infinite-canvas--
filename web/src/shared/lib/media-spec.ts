// 素材卡片/档案共用：清晰度、画幅、格式。尺寸未知（0 或 1×1 占位）时返回空串。

const STANDARD_RATIOS = ["1:1", "4:3", "3:4", "3:2", "2:3", "16:9", "9:16", "21:9", "9:21", "4:5", "5:4", "2:1", "1:2"] as const;
const RATIO_TOLERANCE = 0.03;
const VIDEO_SHORT_EDGE_TIERS = [240, 360, 480, 540, 720, 768, 1080] as const;

function knownSize(width: number | undefined, height: number | undefined): width is number {
    return Boolean(width && height && width > 1 && height > 1 && Number.isFinite(width) && Number.isFinite(height));
}

export function mediaAspectRatioLabel(width?: number, height?: number) {
    if (!knownSize(width, height) || !height) return "";
    const value = width / height;
    let closest = "";
    let bestDifference = Number.POSITIVE_INFINITY;
    for (const label of STANDARD_RATIOS) {
        const [w, h] = label.split(":").map(Number);
        const difference = Math.abs(value - w / h) / (w / h);
        if (difference < bestDifference) {
            closest = label;
            bestDifference = difference;
        }
    }
    if (bestDifference <= RATIO_TOLERANCE) return closest;
    let a = Math.round(width);
    let b = Math.round(height);
    while (b) [a, b] = [b, a % b];
    const reducedWidth = Math.round(width) / a;
    const reducedHeight = Math.round(height) / a;
    if (reducedWidth <= 32 && reducedHeight <= 32) return `${reducedWidth}:${reducedHeight}`;
    return value >= 1 ? `${value.toFixed(2)}:1` : `1:${(1 / value).toFixed(2)}`;
}

export function imageResolutionTierLabel(width?: number, height?: number) {
    if (!knownSize(width, height) || !height) return "";
    const pixels = width * height;
    if (pixels >= 5_000_000) return "4K";
    if (pixels > 2_200_000) return "2K";
    if (pixels >= 700_000) return "1K";
    return Math.min(width, height) >= 600 ? "720P" : "标清";
}

export function videoResolutionTierLabel(width?: number, height?: number) {
    if (!knownSize(width, height) || !height) return "";
    const shortEdge = Math.min(width, height);
    if (shortEdge >= 2000) return "4K";
    if (shortEdge >= 1300) return "2K";
    let closest: number = VIDEO_SHORT_EDGE_TIERS[0];
    for (const tier of VIDEO_SHORT_EDGE_TIERS) {
        if (Math.abs(shortEdge - tier) < Math.abs(shortEdge - closest)) closest = tier;
    }
    return `${closest}P`;
}

export function audioAverageBitrateKbps(bytes?: number, durationMs?: number) {
    if (!bytes || !durationMs || bytes <= 0 || durationMs < 1000) return 0;
    return Math.round((bytes * 8) / durationMs);
}

const MIME_FORMAT_LABELS: Record<string, string> = {
    "image/jpeg": "JPG",
    "image/svg+xml": "SVG",
    "audio/mpeg": "MP3",
    "audio/mp3": "MP3",
    "audio/x-wav": "WAV",
    "audio/wave": "WAV",
    "audio/vnd.wave": "WAV",
    "audio/x-flac": "FLAC",
    "audio/mp4": "M4A",
    "audio/x-m4a": "M4A",
    "audio/aac": "AAC",
    "video/quicktime": "MOV",
    "video/x-matroska": "MKV",
};

export function mediaFormatLabel(mimeType?: string) {
    const normalized = String(mimeType || "").trim().toLowerCase().split(";")[0];
    if (!normalized) return "";
    if (MIME_FORMAT_LABELS[normalized]) return MIME_FORMAT_LABELS[normalized];
    const subtype = normalized.split("/")[1] || "";
    return /^[a-z0-9]{2,5}$/.test(subtype) ? subtype.toUpperCase() : normalized;
}

export function isLosslessAudioMimeType(mimeType?: string) {
    return ["WAV", "FLAC", "AIFF"].includes(mediaFormatLabel(mimeType));
}

export function assetSizeLabel(width: number, height: number) {
    return width > 1 && height > 1 ? `${width}x${height}` : "未知";
}

export function formatAssetClock(durationMs?: number) {
    if (!durationMs || durationMs < 1000) return "";
    const total = Math.round(durationMs / 1000);
    const minutes = Math.floor(total / 60);
    const seconds = total % 60;
    return `${minutes}:${String(seconds).padStart(2, "0")}`;
}

export function formatAssetDateTime(value: string) {
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "-";
    return date.toLocaleString("zh-CN", { year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" });
}
