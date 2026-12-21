/** 管理端模型页常量与健康度/能力配置解析辅助。 */
export type CapabilityFilter = "all" | "text" | "image" | "video";
export type EnabledFilter = "all" | "enabled" | "disabled";

export const capabilityOptions = [
    { label: "文本", value: "text" },
    { label: "图片", value: "image" },
    { label: "视频", value: "video" },
    { label: "音频", value: "audio" },
];

export const capabilityFilterOptions = [
    { label: "全部能力", value: "all" },
    { label: "文本", value: "text" },
    { label: "图片", value: "image" },
    { label: "视频", value: "video" },
];

export const enabledFilterOptions = [
    { label: "全部启停", value: "all" },
    { label: "已启用", value: "enabled" },
    { label: "已停用", value: "disabled" },
];

export const billingModeOptions = [
    { label: "按次", value: "fixed_request" },
    { label: "按秒", value: "per_second" },
    { label: "按 Token", value: "token" },
    { label: "图片用量", value: "image_usage" },
];

export const currencyOptions = [
    { label: "算力点", value: "credits" },
    { label: "USD", value: "USD" },
    { label: "CNY", value: "CNY" },
];

export function healthKey(channelId: string, modelKey: string) {
    return `${channelId}::${modelKey}`;
}

export function parseCapabilityConfig(raw: string): Record<string, unknown> | null {
    try {
        const parsed = JSON.parse(raw || "{}");
        return parsed && typeof parsed === "object" && !Array.isArray(parsed) ? (parsed as Record<string, unknown>) : null;
    } catch {
        return null;
    }
}

export function formatRate(rate: number | null | undefined) {
    if (rate == null || Number.isNaN(rate)) return "—";
    return `${Math.round(rate * 1000) / 10}%`;
}
