import { CHANNEL_MODEL_TAG_COLORS } from "@/features/admin/services/channel-models";
import type { SaveAdminChannelModelBody } from "@/features/admin/services/channel-models";
import type { EditorForm } from "@/features/admin/types/admin-model-editor";

/** 将模型编辑表单值组装为后端保存/测试请求体（价格档与标签在调用方预处理）。 */
export function buildSaveBody(values: EditorForm, capabilityConfig: Record<string, unknown> | null, priceTiers: SaveAdminChannelModelBody["priceTiers"]): SaveAdminChannelModelBody {
        const tagColor = CHANNEL_MODEL_TAG_COLORS.includes((values.tagColor || "blue") as (typeof CHANNEL_MODEL_TAG_COLORS)[number])
            ? (values.tagColor || "blue")
            : "blue";
        const tags = (values.tagLabels || [])
            .map((text) => text.trim())
            .filter(Boolean)
            .slice(0, 5)
            .map((text) => ({ text, color: tagColor }));
        return {
            ...(values.modelKey?.trim() ? { modelKey: values.modelKey.trim() } : {}),
            displayName: values.displayName,
            description: values.description,
            providerModelKey: values.providerModelKey,
            channelLabel: values.channelLabel,
            icon: values.icon,
            sortOrder: Number(values.sortOrder) || 0,
            tags,
            capability: values.capability,
            protocol: values.protocol,
            protocolRelease: values.protocolRelease,
            enabled: values.enabled,
            referenceVideoBilling: values.capability === "video" && values.referenceVideoBilling === true,
            priceCurrency: values.priceCurrency,
            billingMode: values.billingMode,
            capabilityConfig,
            priceTiers,
        };
    };
