import { safeLocalStorage } from "@/shared/lib/safe-storage";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import { useUserStore } from "@/shared/stores/use-user-store";

import type { EditorForm, TierForm } from "@/features/admin/types/admin-model-editor";

type PricingSnapshot = Pick<EditorForm, "priceCurrency" | "referenceVideoBilling" | "billingMode" | "tiers">;

export type SavedPricingTemplate = {
    id: string;
    revision: string;
    name: string;
    capability: EditorForm["capability"];
    pricing: PricingSnapshot;
};

export const PRICING_TEMPLATES_CHANGED = "infinite-canvas:pricing-templates-changed";

const STORAGE_PREFIX = "infinite-canvas:pricing-templates";
const MAX_STORAGE = 256_000;

function pricingTemplatesKey(scope: string) {
    return `${STORAGE_PREFIX}:${scope}`;
}

function cloneTier(tier: TierForm): TierForm {
    return {
        ...structuredClone(tier),
        id: undefined,
        providerModelKey: "",
    };
}

function pricingSnapshot(form: EditorForm): PricingSnapshot {
    const tiers = (form.tiers || []).map(cloneTier);
    if (!tiers.length || tiers.length > 48) throw new Error("模板须包含 1–48 个价格档");
    if (!["credits", "USD", "CNY"].includes(form.priceCurrency)) throw new Error("模板币种无效");
    return {
        priceCurrency: form.priceCurrency,
        referenceVideoBilling: form.referenceVideoBilling === true,
        billingMode: form.billingMode,
        tiers,
    };
}

function assertPricingTemplateScope(scope: string) {
    if (scope === "guest" || useUserStore.getState().user?.id !== scope || getActiveUserScope() !== scope) {
        throw new Error("账号已切换，请重新打开积分模板");
    }
}

export function readPricingTemplates(scope: string): SavedPricingTemplate[] {
    const raw = typeof window !== "undefined" ? safeLocalStorage.getItem(pricingTemplatesKey(scope)) : null;
    if (!raw) return [];
    if (raw.length > MAX_STORAGE) throw new Error("本机积分模板数据过大");
    const data = JSON.parse(raw) as { version?: number; templates?: SavedPricingTemplate[] };
    if (data.version !== 1 || !Array.isArray(data.templates) || data.templates.length > 32) throw new Error("模板存储格式无效");
    return data.templates;
}

export function savePricingTemplate(scope: string, name: string, form: EditorForm, previous?: Pick<SavedPricingTemplate, "id" | "revision">) {
    assertPricingTemplateScope(scope);
    const trimmed = name.trim();
    if (!trimmed || trimmed.length > 48) throw new Error("模板名称须为 1–48 个字符");
    const templates = readPricingTemplates(scope);
    if (!previous && templates.length >= 32) throw new Error("最多保存 32 个积分模板");
    if (templates.some((item) => item.id !== previous?.id && item.capability === form.capability && item.name.toLowerCase() === trimmed.toLowerCase())) {
        throw new Error("同能力下模板名称已存在");
    }
    const template: SavedPricingTemplate = {
        id: previous?.id || crypto.randomUUID(),
        revision: crypto.randomUUID(),
        name: trimmed,
        capability: form.capability,
        pricing: pricingSnapshot(form),
    };
    const next = previous ? templates.map((item) => (item.id === previous.id ? template : item)) : [...templates, template];
    const serialized = JSON.stringify({ version: 1, templates: next });
    if (serialized.length > MAX_STORAGE) throw new Error("积分模板存储已满");
    safeLocalStorage.setItem(pricingTemplatesKey(scope), serialized);
    window.dispatchEvent(new CustomEvent(PRICING_TEMPLATES_CHANGED, { detail: scope }));
    return template;
}

export function deletePricingTemplate(scope: string, id: string) {
    assertPricingTemplateScope(scope);
    const next = readPricingTemplates(scope).filter((item) => item.id !== id);
    safeLocalStorage.setItem(pricingTemplatesKey(scope), JSON.stringify({ version: 1, templates: next }));
    window.dispatchEvent(new CustomEvent(PRICING_TEMPLATES_CHANGED, { detail: scope }));
}

export function applyPricingTemplate(form: EditorForm, template: SavedPricingTemplate): Partial<EditorForm> {
    if (template.capability !== form.capability) throw new Error("模板能力与当前模型不一致");
    return {
        priceCurrency: template.pricing.priceCurrency,
        referenceVideoBilling: template.pricing.referenceVideoBilling,
        billingMode: template.pricing.billingMode,
        tiers: template.pricing.tiers.map(cloneTier),
    };
}