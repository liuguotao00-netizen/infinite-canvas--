import type { AdminImageCapabilityConfig } from "@/shared/lib/admin-image-capability";
import { STANDARD_IMAGE_SIZE_VALUES } from "@/shared/lib/image-size-presets";
import type { CatalogVideoCapability } from "@/shared/lib/catalog-capability";

const DEFAULT_VIDEO_PROMPT_MAX_CHARS = 8000;

type DefaultCapabilityBundle = {
    version: number;
    image?: AdminImageCapabilityConfig;
    video?: CatalogVideoCapability;
    text?: { contextWindowTokens?: number; references?: { maxImages?: number; promptMaxChars?: number } };
};

const baseImage = (): AdminImageCapabilityConfig => ({
    references: { promptMaxChars: 32000, maxImages: 14, maxImageBytes: 30 * 1024 * 1024, maskSupported: true },
    size: { parameter: "size", values: [...STANDARD_IMAGE_SIZE_VALUES], default: "1024x1024", allowCustom: true },
    resolution: { supported: false, values: [], default: "auto" },
    quality: { supported: true, values: ["auto", "low", "medium", "high"], default: "auto" },
    transparentBackground: { supported: false, default: false },
    responseFormat: { supported: false },
    outputFormat: { supported: false },
    maxOutputs: 4,
});

const baseVideo = (): CatalogVideoCapability => ({
    references: {
        promptMaxChars: DEFAULT_VIDEO_PROMPT_MAX_CHARS,
        minImages: 0,
        maxImages: 9,
        maxImageBytes: 30 * 1024 * 1024,
        maxVideos: 0,
        maxVideoBytes: 0,
        maxAudios: 0,
        maxAudioBytes: 0,
    },
    duration: { selection: "range", min: 1, max: 15, step: 1, default: 6 },
    ratios: ["16:9", "9:16", "1:1", "4:3", "3:4", "21:9"],
    defaultRatio: "16:9",
    resolutions: ["480p", "720p", "1080p"],
    defaultResolution: "720p",
    generateAudio: { supported: false, default: false },
    watermark: { supported: false, default: false },
    operations: ["text_to_video", "image_to_video"],
    defaultOperation: "text_to_video",
});

/** 无 capabilityConfig 时按协议给创作端合同默认值（硬切：不读历史 JSON）。 */
export function defaultModelCapabilityConfig(protocol?: string, _model = ""): DefaultCapabilityBundle {
    const image = baseImage();
    const video = baseVideo();
  const p = String(protocol || "").trim();
    if (p.includes("seedream") || p.includes("jimeng") || p.includes("kemei")) {
        image.size = { parameter: "aspect_ratio", values: ["1:1", "16:9", "9:16", "4:3", "3:4"], default: "1:1", allowCustom: false };
    }
    if (p === "volcengine-jimeng-video") {
        video.duration = { selection: "enum", values: [5, 10], default: 5 };
        video.resolutions = ["720p"];
    }
    if (p.includes("gemini") && p.includes("veo")) {
        video.duration = { selection: "enum", values: [4, 6, 8], default: 6 };
        video.resolutions = ["720p", "1080p"];
    }
    if (p.includes("seedance") || p === "volcengine-ark-video" || p.includes("ark-video")) {
        video.generateAudio = { supported: true, default: true };
        video.operations = ["text_to_video", "image_to_video", "reference_to_video"];
    }
    return {
        version: 1,
        image,
        video,
        text: { contextWindowTokens: 128_000, references: { maxImages: 0, promptMaxChars: 32000 } },
    };
}