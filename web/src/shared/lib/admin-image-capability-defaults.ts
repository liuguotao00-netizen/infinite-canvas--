import type { AdminImageCapabilityConfig } from "@/shared/lib/admin-image-capability";

export function emptyAdminImageCapability(): AdminImageCapabilityConfig {
    return {
        references: { promptMaxChars: 32000, maxImages: 16, maxImageBytes: 30 * 1024 * 1024, maskSupported: true },
        size: { parameter: "size", values: [], default: "auto", allowCustom: false },
        resolution: { supported: false, values: [], default: "auto" },
        quality: { supported: true, values: [], default: "auto" },
        transparentBackground: { supported: false, default: false },
        responseFormat: { supported: false },
        outputFormat: { supported: false },
        maxOutputs: 1,
    };
}
