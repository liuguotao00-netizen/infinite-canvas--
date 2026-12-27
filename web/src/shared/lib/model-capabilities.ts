import { catalogCapabilityConfigForModel } from "@/shared/lib/catalog-capability";
import type { ImageCapabilityConfig } from "@/shared/types/image-capability";
import { type AiConfig } from "@/shared/lib/model-config-pure";

export function modelCapabilityConfigFor(config: AiConfig, model: string, channelId?: string) {
    const cap = catalogCapabilityConfigForModel(config, model, channelId) || {};
    return {
        version: cap.version || 1,
        image: cap.image as ImageCapabilityConfig | undefined,
        video: cap.video,
        text: cap.text as { references?: { maxImages?: number; promptMaxChars?: number }; contextWindowTokens?: number; streaming?: boolean } | undefined,
    };
}





