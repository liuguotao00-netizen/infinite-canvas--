import type { AdminReferenceMediaTransport } from "@/features/admin/services";

export type ReferenceMediaTransport = AdminReferenceMediaTransport;

const MODE_LABELS: Record<string, string> = {
    protocol: "协议默认",
    url: "URL",
    base64: "Base64",
    inherit: "跟随上级",
};

export function mediaTransportLabel(mode?: string) {
    const key = (mode || "").trim().toLowerCase();
    if (!key || key === "inherit") return "协议默认";
    return MODE_LABELS[key] || key;
}

export function emptyReferenceMediaTransport(): ReferenceMediaTransport {
    return { image: "protocol", video: "protocol", audio: "protocol" };
}

export function normalizeReferenceMediaTransport(value?: ReferenceMediaTransport | null): ReferenceMediaTransport {
    const base = emptyReferenceMediaTransport();
    if (!value) return base;
    return {
        image: value.image?.trim() || base.image,
        video: value.video?.trim() || base.video,
        audio: value.audio?.trim() || base.audio,
    };
}