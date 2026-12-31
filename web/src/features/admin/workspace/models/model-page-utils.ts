import { ADMIN_CAPABILITY_OPTIONS } from "@/features/admin/lib/capability-labels";
import type { RequestProtocol } from "@/features/admin/services/api/request-protocols";

/** 管理端模型页常量、协议发行版派生与健康度格式化辅助。 */
export type CapabilityFilter = "all" | "text" | "image" | "video" | "audio";
export type EnabledFilter = "all" | "enabled" | "disabled";

export const capabilityOptions = ADMIN_CAPABILITY_OPTIONS;

export const capabilityFilterOptions = [
    { label: "全部能力", value: "all" },
    ...capabilityOptions,
];

export const enabledFilterOptions = [
    { label: "全部启停", value: "all" },
    { label: "已启用", value: "enabled" },
    { label: "已停用", value: "disabled" },
];

export const currencyOptions = [
    { label: "算力点", value: "credits" },
    { label: "USD", value: "USD" },
    { label: "CNY", value: "CNY" },
];

export function healthKey(channelId: string, modelKey: string) {
    return `${channelId}::${modelKey}`;
}

export function formatRate(rate: number | null | undefined) {
    if (rate == null || Number.isNaN(rate)) return "—";
    return `${Math.round(rate * 1000) / 10}%`;
}

/** 根据当前选中的调用协议派生插件发行版下拉选项。 */
export function buildProtocolReleaseOptions(watchedProtocol: string, requestProtocols: RequestProtocol[]) {
    if (!watchedProtocol) return [];
    const item = requestProtocols.find((entry) => entry.providerId === watchedProtocol);
    return (item?.releases || []).map((release) => ({
        value: release.sha256,
        label: `v${release.version} · ${release.sha256.slice(0, 12)}${release.current ? "（当前）" : ""}`,
    }));
}
