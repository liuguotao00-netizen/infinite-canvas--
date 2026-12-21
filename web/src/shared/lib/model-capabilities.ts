import { catalogCapabilityConfigForModel } from "@/shared/lib/catalog-capability";
import type { AdminImageCapabilityConfig } from "@/shared/lib/admin-image-capability";
import { type AiConfig } from "@/shared/lib/model-config-pure";

export function modelCapabilityConfigFor(config: AiConfig, model: string, channelId?: string) {
    const cap = catalogCapabilityConfigForModel(config, model, channelId) || {};
    return {
        version: cap.version || 1,
        image: cap.image as AdminImageCapabilityConfig | undefined,
        video: cap.video,
        text: cap.text as { references?: { maxImages?: number; promptMaxChars?: number }; contextWindowTokens?: number; streaming?: boolean } | undefined,
    };
}





