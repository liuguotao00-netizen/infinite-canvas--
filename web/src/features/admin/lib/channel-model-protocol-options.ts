import type { AdminChannelModelBindableProtocol } from "@/features/admin/services/channel-models";

export function bindableProtocolSupportsCapability(item: AdminChannelModelBindableProtocol, capability: string) {
    const cap = capability.trim();
    if (!cap || cap === "all") {
        return true;
    }
    return (item.capabilities || []).includes(cap);
}

function formatBindableProtocolLabel(item: AdminChannelModelBindableProtocol) {
    const caps = Array.from(new Set(item.capabilities || [])).join("/");
    const base = item.label?.trim() || item.providerId;
    if (caps) {
        return `${base} (${item.providerId}) · ${caps}`;
    }
    return `${base} (${item.providerId})`;
}

export function channelModelProtocolSelectOptions(protocols: AdminChannelModelBindableProtocol[], capability?: string) {
    const cap = capability?.trim();
    return protocols
        .filter((item) => bindableProtocolSupportsCapability(item, cap || ""))
        .map((item) => ({
            value: item.providerId,
            label: formatBindableProtocolLabel(item),
            disabled: !item.enabled,
        }));
}