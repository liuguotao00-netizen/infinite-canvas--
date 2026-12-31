import { ADMIN_CAPABILITY_LABELS } from "@/features/admin/lib/capability-labels";
import { bindableProtocolSupportsCapability } from "@/features/admin/lib/channel-model-protocol-options";
import type { AdminCapabilityTemplate } from "@/features/admin/services/api/capability-templates";
import type {
    AdminChannelModelBindableProtocol,
    AdminChannelModelListItem,
    BatchChannelModelChanges,
    BatchChannelModelUpdate,
    BatchModelCapabilityTemplate,
} from "@/features/admin/services/channel-models";

export type BatchModelGroupKey = "text" | "image" | "video" | "audio" | "unset";

type BatchCapabilityTemplateSelection = { saved: AdminCapabilityTemplate };

export type BatchModelGroupDraft = {
    capability?: string;
    protocol?: string;
    capabilityTemplate?: BatchCapabilityTemplateSelection;
};

export type ChannelModelBatchDraft = {
    displayName?: string;
    description?: string;
    enabled?: boolean;
    pricingEnabled?: boolean;
    groups?: Partial<Record<BatchModelGroupKey, BatchModelGroupDraft>>;
};

export const protocolCapabilityLabels: Record<Exclude<BatchModelGroupKey, "unset">, string> = ADMIN_CAPABILITY_LABELS;

export function batchModelGroups(items: AdminChannelModelListItem[]) {
    return ([...Object.entries(protocolCapabilityLabels), ["unset", "未设置类型"]] as Array<[BatchModelGroupKey, string]>)
        .map(([key, label]) => ({
            key,
            label,
            items: items.filter((item) => (item.capability || "unset") === key),
        }))
        .filter((group) => group.items.length > 0);
}

/** 停用和元信息更新不依赖调用协议；调用配置和启用路径必须校验。 */
export function batchDraftRequiresProtocol(draft: ChannelModelBatchDraft | BatchModelGroupDraft): boolean {
    const groupDraft = draft as BatchModelGroupDraft;
    const common = draft as ChannelModelBatchDraft;
    return (
        common.enabled === true ||
        common.pricingEnabled === true ||
        groupDraft.capability !== undefined ||
        groupDraft.protocol !== undefined ||
        Boolean(groupDraft.capabilityTemplate) ||
        Object.values(common.groups || {}).some((group) => group && batchDraftRequiresProtocol(group))
    );
}

export function assertBatchModelSelectionCurrent(items: AdminChannelModelListItem[], current: AdminChannelModelListItem[]) {
    const latest = new Map(current.map((item) => [item.id, item]));
    for (const item of items) {
        const model = latest.get(item.id);
        if (
            !model ||
            model.channelId !== item.channelId ||
            model.priceVersion !== item.priceVersion ||
            (model.capabilityVersion ?? 0) !== (item.capabilityVersion ?? 0) ||
            model.updatedAt !== item.updatedAt
        ) {
            throw new Error("所选模型已变化，请刷新后重新打开批量修改");
        }
    }
}

function protocolExists(protocols: AdminChannelModelBindableProtocol[], protocol: string, capability: string) {
    return protocols.some((item) => item.providerId === protocol && item.enabled === true && bindableProtocolSupportsCapability(item, capability));
}

/** 按能力分组合成变更；只把已选择的字段交给服务端。 */
export function batchChannelModelUpdates(
    items: AdminChannelModelListItem[],
    draft: ChannelModelBatchDraft,
    protocols: AdminChannelModelBindableProtocol[],
): BatchChannelModelUpdate[] {
    if (!items.length || items.length > 100) throw new Error("请选择 1–100 个模型");
    if (new Set(items.map((item) => item.id)).size !== items.length) throw new Error("所选模型存在重复项，请重新选择");
    if (draft.description !== undefined && [...draft.description].length > 500) throw new Error("备注最多 500 字");
    if (draft.displayName !== undefined && [...draft.displayName.trim()].length > 160) throw new Error("展示名最多 160 字");

    const { groups, ...common } = draft;
    const updates = items.flatMap((item) => {
        try {
            const selected = { ...common, ...(groups?.[((item.capability || "unset") as BatchModelGroupKey)] || {}) };
            if (!Object.values(selected).some((value) => value !== undefined)) return [];

            const changes: BatchChannelModelChanges = {};
            if (selected.displayName !== undefined) changes.displayName = selected.displayName.trim() || "未分类";
            if (selected.description !== undefined) changes.description = selected.description.trim();
            if (selected.enabled !== undefined) changes.enabled = selected.enabled;
            if (selected.pricingEnabled !== undefined) changes.pricingEnabled = selected.pricingEnabled;

            const update = (): BatchChannelModelUpdate => ({
                modelId: item.id,
                priceVersion: item.priceVersion,
                capabilityVersion: item.capabilityVersion ?? 0,
                updatedAt: item.updatedAt,
                changes,
            });

            if (!batchDraftRequiresProtocol(selected)) return [update()];

            const capability = selected.capability ?? item.capability;
            if (!capability || !(capability in protocolCapabilityLabels)) throw new Error("请选择模型类型");
            if (item.capability && item.capability !== capability) throw new Error("已有模型类型不能跨类型修改");
            if (selected.capability !== undefined) changes.capability = capability;

            if (selected.protocol !== undefined) {
                if (!protocolExists(protocols, selected.protocol, capability)) {
                    throw new Error("请选择有效的模型请求协议");
                }
                changes.protocol = selected.protocol;
            }

            if (selected.capabilityTemplate) {
                const config = selected.capabilityTemplate.saved.capabilityConfig;
                if (!config || typeof config !== "object") throw new Error("能力模板无效");
                const capabilityTemplate: BatchModelCapabilityTemplate = { capabilityConfig: config };
                changes.capabilityTemplate = capabilityTemplate;
            }

            if ((selected.enabled === true || selected.pricingEnabled === true) && !item.protocol && !selected.protocol) {
                throw new Error("启用前请先选择调用协议");
            }

            return [update()];
        } catch (error) {
            throw new Error(`${item.modelKey}：${error instanceof Error ? error.message : "配置无效"}`);
        }
    });
    if (!updates.length) throw new Error("请勾选或选择要修改的项目");
    return updates;
}
