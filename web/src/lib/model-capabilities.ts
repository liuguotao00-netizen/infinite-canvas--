import { catalogCapabilityConfigForModel } from "@/lib/catalog-capability";
import type { AdminImageCapabilityConfig } from "@/lib/admin-image-capability";
import { catalogModelCostFor, type AiConfig } from "@/stores/use-config-store";

export function modelCapabilityConfigFor(config: AiConfig, model: string, channelId?: string) {
    const cap = catalogCapabilityConfigForModel(config, model, channelId) || {};
    return {
        version: cap.version || 1,
        image: cap.image as AdminImageCapabilityConfig | undefined,
        video: cap.video,
        text: cap.text as { references?: { maxImages?: number; promptMaxChars?: number }; contextWindowTokens?: number; streaming?: boolean } | undefined,
    };
}

export { defaultModelCapabilityConfig } from "@/lib/model-capability-defaults";

export const MEDIAKIT_DEPTH_MAX_SOURCE_SECONDS = 600;
export const DEFAULT_VIDEO_PROCESSING_MAX_SOURCE_SECONDS = 180;

export function modelDisplayName(config: AiConfig, model: string) {
    return catalogModelCostFor(config, model)?.displayName || model;
}
