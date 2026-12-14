import type { AdminImageCapabilityConfig } from "@/lib/admin-image-capability";

/** 读时投影：不把 quality 里的历史分辨率档位写回库；仅 grok/agnes 等已知协议。 */
export function normalizeLegacyImageResolutionConfig(protocol: string | undefined, image: AdminImageCapabilityConfig): AdminImageCapabilityConfig {
    if (image.parameters?.length) return image;
    const next = { ...image, resolutionUsesQuality: protocol === "gemini-image" ? true : image.resolutionUsesQuality };
    if (protocol === "km-kemei-seedream") {
        return {
            ...next,
            resolution: {
                supported: true,
                values: ["1k", "2k"],
                default: next.resolution?.supported && ["1k", "2k"].includes(next.resolution.default) ? next.resolution.default : "2k",
            },
            quality: { supported: false, values: [], default: "auto" },
        };
    }
    if (next.resolution.supported || !next.quality.supported) return next;
    const allowed = protocol === "grok-image" ? new Set(["1k", "2k"]) : protocol === "agnes-image" ? new Set(["1k", "2k", "4k"]) : undefined;
    if (!allowed) return next;
    const values = next.quality.values.map((value) => value.trim().toLowerCase());
    const defaultValue = next.quality.default.trim().toLowerCase();
    if (!values.length || values.some((value) => !allowed.has(value)) || !allowed.has(defaultValue) || !values.includes(defaultValue)) return next;
    return { ...next, resolution: { supported: true, values, default: defaultValue }, quality: { supported: false, values: [], default: "auto" } };
}