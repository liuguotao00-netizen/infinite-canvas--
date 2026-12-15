import type { AdminChannelModelListItem } from "@/services/api/channel-models";
import type { AdminModelChannel } from "@/services/api/admin";

export type ChannelInventoryEntry = {
    total: number;
    enabled: number;
    modelKeys: string[];
};

export type ChannelInventoryByChannelId = Record<string, ChannelInventoryEntry>;

const emptyEntry = (): ChannelInventoryEntry => ({ total: 0, enabled: 0, modelKeys: [] });

export function buildChannelInventoryByChannelId(rows: AdminChannelModelListItem[]): ChannelInventoryByChannelId {
    const map: ChannelInventoryByChannelId = {};
    for (const row of rows) {
        const channelId = row.channelId?.trim();
        const modelKey = row.modelKey?.trim();
        if (!channelId) continue;
        const entry = map[channelId] ?? emptyEntry();
        entry.total += 1;
        if (row.enabled) entry.enabled += 1;
        if (modelKey) entry.modelKeys.push(modelKey);
        const providerKey = row.providerModelKey?.trim();
        if (providerKey && providerKey !== modelKey) entry.modelKeys.push(providerKey);
        map[channelId] = entry;
    }
    return map;
}

/** 优先用 channel_models 列表聚合；settings 里的统计字段仅作兜底。 */
export function resolveChannelInventory(
    map: ChannelInventoryByChannelId,
    channel: Pick<AdminModelChannel, "id" | "inventoryModelCount" | "enabledModelCount" | "models">,
): ChannelInventoryEntry {
    if (channel.id && map[channel.id]) {
        return map[channel.id];
    }
    const enabled = channel.enabledModelCount ?? channel.models?.length ?? 0;
    const total = channel.inventoryModelCount ?? enabled;
    return { total, enabled, modelKeys: [...(channel.models ?? [])] };
}

export function formatChannelInventoryLabel(entry: ChannelInventoryEntry): string {
    return `库存 ${entry.total} 个（已启用 ${entry.enabled}）· 在「模型管理」配置协议与启停`;
}