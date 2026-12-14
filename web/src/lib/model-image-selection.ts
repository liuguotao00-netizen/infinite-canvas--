import type { AdminImageCapabilityConfig } from "@/lib/admin-image-capability";
import { STANDARD_IMAGE_SIZE_VALUES, imageSizePresets } from "@/lib/image-size-presets";
import { catalogImageProfile } from "@/lib/model-image-capability";
import { catalogModelCostFor, normalizeLocalChannels, selectableModelsByCapability, type AiConfig } from "@/stores/use-config-store";

export type DisplayModelGroup = { key: string; label: string; models: string[] };

function channelForModel(config: AiConfig, model: string, channelId?: string) {
    const channels = [...(config.publicChannels || []), ...normalizeLocalChannels(config)];
    if (channelId) {
        const preferred = channels.find((channel) => channel.id === channelId);
        if (preferred?.models?.includes(model)) return preferred;
    }
    return channels.find((channel) => channel.models?.includes(model));
}

function configuredModelDisplayName(config: AiConfig, model: string, channelId?: string) {
    return catalogModelCostFor(config, model, channelId)?.displayName?.trim() || model;
}

/** 同展示名模型族（同渠道）；用于合并尺寸选项。 */
export function groupModelsByDisplayName(config: AiConfig, models: string[]): DisplayModelGroup[] {
    const groups = new Map<string, DisplayModelGroup>();
    for (const model of models) {
        const channel = channelForModel(config, model, config.imageChannelId);
        const label = configuredModelDisplayName(config, model, channel?.id);
        const key = channel?.id ? `${channel.id}\u0000${label.toLocaleLowerCase()}` : model;
        const current = groups.get(key);
        if (current) current.models.push(model);
        else groups.set(key, { key, label, models: [model] });
    }
    return Array.from(groups.values());
}

/** 展示用图片能力：同族合并 size/presets，其余字段取当前选中模型。无合同时 null。 */
export function mergedImageCapabilityConfig(config: AiConfig, selected: string): AdminImageCapabilityConfig | null {
    const model = String(selected || "").trim() || config.imageModel || config.model;
    if (!model) return null;
    const selectedProfile = catalogImageProfile(config, model, config.imageChannelId);
    if (!selectedProfile) return null;

    const options = selectableModelsByCapability(config, "image");
    const group = options.length ? groupModelsByDisplayName(config, options).find((item) => item.models.includes(model)) : undefined;
    const models = group?.models.length ? group.models : [model];
    const profiles = models.map((item) => catalogImageProfile(config, item, config.imageChannelId)).filter((item): item is AdminImageCapabilityConfig => Boolean(item));
    if (profiles.length <= 1) return selectedProfile;

    const concreteValues = Array.from(new Set(profiles.flatMap((profile) => profile.size.values).filter((value) => value !== "*")));
    const allowCustom = profiles.some((profile) => profile.size.allowCustom || profile.size.values.includes("*"));
    const values = concreteValues.length ? concreteValues : allowCustom ? [...STANDARD_IMAGE_SIZE_VALUES] : selectedProfile.size.values;
    const presets = profiles.some((profile) => profile.size.presets?.length)
        ? [...new Map(profiles.flatMap((profile) => imageSizePresets(profile)).map((preset) => [`${preset.tier}:${preset.ratio}:${preset.size}`, preset])).values()]
        : selectedProfile.size.presets;
    return { ...selectedProfile, size: { ...selectedProfile.size, values, allowCustom: allowCustom || selectedProfile.size.allowCustom, presets } };
}