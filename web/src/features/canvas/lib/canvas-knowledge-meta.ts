import type { KnowledgePreset, KnowledgeScope } from "@/shared/types/knowledge";

export const KNOWLEDGE_PRESET_OPTIONS: ReadonlyArray<{
    value: KnowledgePreset;
    label: string;
}> = [
    { value: "auto", label: "智能自动" },
    { value: "ecommerce_main", label: "电商主图" },
    { value: "ecommerce_detail", label: "详情长图" },
    { value: "short_drama", label: "短剧分镜" },
];

/** 返回快捷场景预设对应的中文标签。 */
export function knowledgePresetLabel(preset: KnowledgePreset): string {
    return KNOWLEDGE_PRESET_OPTIONS.find((item) => item.value === preset)?.label ?? "智能自动";
}

/** 按领域关键词与归属作用域映射柔和色点（严守浅/深色画布对比度，单一权威）。 */
export function knowledgeDomainDotColor(
    domainOrLabel: string | undefined,
    scope: KnowledgeScope | undefined,
    isDark: boolean,
): string {
    const raw = (domainOrLabel || "").toLowerCase();
    if (scope === "user" && !raw) {
        return isDark ? "#818cf8" : "#6366f1";
    }
    if (/(short_drama|drama|story|短剧|分镜|剧本|角色|设定)/.test(raw)) {
        return isDark ? "#fbbf24" : "#d97706";
    }
    if (/(photo|sku|product|摄影|商品|参数|材质|事实|ecommerce_detail)/.test(raw)) {
        return isDark ? "#34d399" : "#10b981";
    }
    if (/(brand|vi|design|品牌|视觉|我的知识库)/.test(raw) || scope === "user") {
        return isDark ? "#818cf8" : "#6366f1";
    }
    return isDark ? "#60a5fa" : "#2563eb";
}
