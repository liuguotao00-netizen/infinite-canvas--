import type { CatalogVideoCapability } from "@/lib/catalog-capability";
import videoModelPresets from "@/lib/video_model_presets.json";

type VideoModelPreset = {
    provider: string;
    models: string[];
    video: CatalogVideoCapability;
};

export function officialVideoCapabilityPreset(protocol?: string, model = ""): CatalogVideoCapability | undefined {
    const lookupProtocol = protocol === "volcengine-ark-agent-plan-video" ? "volcengine-ark-video" : protocol;
    const presets = videoModelPresets as VideoModelPreset[];
    const preset = presets.find((entry) => entry.provider === lookupProtocol && entry.models.includes(model.trim())) ?? presets.find((entry) => entry.provider === lookupProtocol && entry.models.includes("*"));
    if (!preset) return undefined;
    return structuredClone(preset.video);
}
