import { IMAGE_RATIOS, IMAGE_RESOLUTIONS, imagePresetForRatio } from "@/shared/lib/image-size-presets";
import type { ImageResolutionOption } from "@/shared/lib/image-resolution-tiers";

export function protocolImageSizePresets(protocol?: string): ImageResolutionOption[] {
    if (protocol === "openai-image") {
        return IMAGE_RESOLUTIONS.flatMap((tier) => IMAGE_RATIOS.map((ratio) => imagePresetForRatio(tier, ratio)));
    }
    return [];
}
