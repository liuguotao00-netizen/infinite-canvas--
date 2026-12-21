import { groupModelsByDisplayName } from "@/shared/lib/model-image-selection";
import { catalogModelCostFor, PUBLIC_LOGICAL_CHANNEL_ID, type AiConfig } from "@/shared/lib/model-config-pure";

export type PickerOptionLike = {
    key: string;
    model: string;
    label?: string;
    channelId?: string;
    channelName: string;
    priceSummary?: string;
    icon?: string;
    protocol?: string;
};

type ModelPickerGroup = {
    key: string;
    label: string;
    kind: "product" | "channel";
    options: PickerOptionLike[];
};

/** 前台模型按展示名聚合；系统/本地渠道按渠道二级分组。 */
export function groupPickerOptions(config: AiConfig, options: PickerOptionLike[]): ModelPickerGroup[] {
    const logical = options.filter((item) => item.channelId === PUBLIC_LOGICAL_CHANNEL_ID);
    const rest = options.filter((item) => item.channelId !== PUBLIC_LOGICAL_CHANNEL_ID);
    const groups: ModelPickerGroup[] = [];
    if (logical.length) {
        const models = logical.map((item) => item.model);
        for (const display of groupModelsByDisplayName(config, models)) {
            const members = logical.filter((item) => display.models.includes(item.model));
            if (!members.length) continue;
            groups.push({
                key: `product:${display.label}`,
                label: display.label,
                kind: "product",
                options: members.map((item) => ({
                    ...item,
                    label: item.label || display.label,
                    channelName: "",
                })),
            });
        }
    }
    const channelMap = new Map<string, PickerOptionLike[]>();
    for (const item of rest) {
        const id = item.channelId || "unknown";
        const list = channelMap.get(id) || [];
        list.push(item);
        channelMap.set(id, list);
    }
    for (const [channelId, members] of channelMap) {
        const title = members[0]?.channelName || members.find((item) => item.channelId === channelId)?.channelName || "模型渠道";
        groups.push({ key: `channel:${channelId}`, label: title || channelId, kind: "channel", options: members });
    }
    return groups;
}

export function pickerOptionDisplayName(config: AiConfig, option: PickerOptionLike) {
    if (option.channelId === PUBLIC_LOGICAL_CHANNEL_ID) {
        return catalogModelCostFor(config, option.model, PUBLIC_LOGICAL_CHANNEL_ID)?.displayName?.trim() || option.label || option.model;
    }
    return option.label || option.model;
}