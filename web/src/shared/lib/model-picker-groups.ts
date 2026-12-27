import {
    catalogModelCostFor,
    PUBLIC_LOGICAL_CHANNEL_ID,
    type AiConfig,
} from "@/shared/lib/model-config-pure";
import type {
    PublicCatalogModelTag,
    PublicCatalogPriceTier,
    PublicModelAvailability,
} from "@/shared/types/model-contracts";

export type PickerOptionLike = {
    key: string;
    model: string;
    label?: string;
    displayName?: string;
    channelId?: string;
    channelName: string;
    channelLabel?: string;
    priceSummary?: string;
    icon?: string;
    protocol?: string;
    capability?: string;
    description?: string;
    tags?: PublicCatalogModelTag[];
    sortOrder?: number;
    availability?: PublicModelAvailability;
    priceTiers?: PublicCatalogPriceTier[];
    tokenRuleSummary?: string;
};

export type ModelPickerGroup = {
    key: string;
    label: string;
    icon: string;
    kind: "product" | "logical";
    options: PickerOptionLike[];
    bestAvailability?: PublicModelAvailability;
    highlightTags: PublicCatalogModelTag[];
};

function compareGroupNames(left: string, right: string, orderIndex: Map<string, number>) {
    const leftPos = orderIndex.get(left);
    const rightPos = orderIndex.get(right);
    if (leftPos !== undefined && rightPos !== undefined) return leftPos - rightPos;
    if (leftPos !== undefined) return -1;
    if (rightPos !== undefined) return 1;
    if (left === "未分类" && right !== "未分类") return 1;
    if (right === "未分类" && left !== "未分类") return -1;
    return left.localeCompare(right, "zh-CN");
}

/** 从一组同产品模型线路中挑选最具代表性的 24h 可用率（优先已达样本门槛且成功率最高者）。 */
export function pickBestAvailability(options: PickerOptionLike[]): PublicModelAvailability | undefined {
    let best: PublicModelAvailability | undefined;
    for (const option of options) {
        const av = option.availability;
        if (!av) continue;
        if (!best) {
            best = av;
            continue;
        }
        const avReady = av.dataState === "ready" && typeof av.rate24h === "number";
        const bestReady = best.dataState === "ready" && typeof best.rate24h === "number";
        if (avReady && !bestReady) {
            best = av;
            continue;
        }
        if (avReady && bestReady) {
            if ((av.rate24h ?? 0) > (best.rate24h ?? 0)) {
                best = av;
            } else if (av.rate24h === best.rate24h && av.sampleCount24h > best.sampleCount24h) {
                best = av;
            }
            continue;
        }
        if (!bestReady && av.recentResults.length > best.recentResults.length) {
            best = av;
        }
    }
    return best;
}

function collectHighlightTags(options: PickerOptionLike[]): PublicCatalogModelTag[] {
    const seen = new Set<string>();
    const tags: PublicCatalogModelTag[] = [];
    for (const option of options) {
        for (const tag of option.tags || []) {
            const text = tag.text?.trim();
            if (!text || seen.has(text)) continue;
            seen.add(text);
            tags.push(tag);
            if (tags.length >= 2) return tags;
        }
    }
    return tags;
}

/**
 * 选模器分组聚合：
 * - 系统渠道模式：按 `displayName` 跨渠道聚合为一级产品模型组，按 `config.displayGroupOrder` 排序，二级保留各渠道独立线路；
 * - 逻辑模型模式：保持逻辑模型扁平/按展示名分组，平滑兼容零退化。
 */
export function groupPickerOptions(config: AiConfig, options: PickerOptionLike[]): ModelPickerGroup[] {
    const logical = options.filter((item) => item.channelId === PUBLIC_LOGICAL_CHANNEL_ID);
    const system = options.filter((item) => item.channelId !== PUBLIC_LOGICAL_CHANNEL_ID);
    const order = config.displayGroupOrder || [];
    const orderIndex = new Map(order.map((name, idx) => [name, idx]));
    const groups: ModelPickerGroup[] = [];

    if (system.length > 0) {
        const productMap = new Map<string, PickerOptionLike[]>();
        for (const item of system) {
            const label = (item.displayName || item.label || "").trim() || "未分类";
            const bucket = productMap.get(label) || [];
            bucket.push(item);
            productMap.set(label, bucket);
        }
        const productGroups: ModelPickerGroup[] = [];
        for (const [label, members] of productMap) {
            const sortedMembers = [...members].sort((a, b) => {
                const orderDiff = (a.sortOrder ?? 0) - (b.sortOrder ?? 0);
                if (orderDiff !== 0) return orderDiff;
                const labelDiff = (a.channelLabel || a.model).localeCompare(b.channelLabel || b.model, "zh-CN");
                if (labelDiff !== 0) return labelDiff;
                return a.key.localeCompare(b.key);
            });
            productGroups.push({
                key: `product:${label}`,
                label,
                icon: sortedMembers.find((item) => item.icon)?.icon || "",
                kind: "product",
                options: sortedMembers,
                bestAvailability: pickBestAvailability(sortedMembers),
                highlightTags: collectHighlightTags(sortedMembers),
            });
        }
        productGroups.sort((left, right) => compareGroupNames(left.label, right.label, orderIndex));
        groups.push(...productGroups);
    }

    if (logical.length > 0) {
        groups.push({
            key: "logical:all",
            label: "平台模型",
            icon: logical.find((item) => item.icon)?.icon || "",
            kind: "logical",
            options: logical,
            bestAvailability: undefined,
            highlightTags: [],
        });
    }

    return groups;
}

export function pickerOptionDisplayName(config: AiConfig, option: PickerOptionLike) {
    if (option.channelId === PUBLIC_LOGICAL_CHANNEL_ID) {
        return catalogModelCostFor(config, option.model, PUBLIC_LOGICAL_CHANNEL_ID)?.displayName?.trim() || option.label || option.model;
    }
    return option.displayName?.trim() || option.label || option.model;
}

export function pickerOptionRouteLabel(option: PickerOptionLike) {
    if (option.channelId === PUBLIC_LOGICAL_CHANNEL_ID) {
        return option.label || option.model;
    }
    return option.channelLabel?.trim() || option.model;
}
