import type { ReferencePriceTier } from "@/features/admin/services/gateway-policy";
import type { TierForm } from "@/features/admin/types/admin-model-editor";

export type ReferencePricingApplyMode = "cost_only" | "cost_and_price";

export type ReferencePricingDiffRow = {
    key: string;
    name: string;
    selector: Record<string, string>;
    billingMode: string;
    currency: string;
    matchedTierIndex: number | null;
    action: "update" | "append";
    currentCostLabel: string;
    referenceCostLabel: string;
    convertedCostUnit?: number;
    convertedSaleUnit?: number;
    convertedInputCost?: number;
    convertedOutputCost?: number;
    convertedCachedCost?: number;
    convertedCacheWriteCost?: number;
    convertedInputSale?: number;
    convertedOutputSale?: number;
    convertedCachedSale?: number;
    convertedCacheWriteSale?: number;
    rawTier: ReferencePriceTier;
};

function roundPrice(value: number): number {
    if (!Number.isFinite(value) || value < 0) return 0;
    return Math.round(value * 10000) / 10000;
}

/** 将后端基准计费方式归一化为前端表单使用的 billingMode 枚举值。 */
function normalizeReferenceBillingMode(mode?: string): string {
    const m = (mode || "").trim().toLowerCase();
    if (m === "per_token" || m === "token") return "token";
    if (m === "per_second") return "per_second";
    return "fixed_request";
}

/** 构造用于精确对齐 SKU 档位的稳定 selector 键（统一过滤通配符 `*` 与空值）。 */
function canonicalSelectorKey(selector?: Record<string, string>): string {
    if (!selector) return "";
    const entries = Object.entries(selector)
        .map(([k, v]) => [k.trim(), String(v ?? "").trim()] as const)
        .filter(([k, v]) => k !== "" && v !== "" && v !== "*")
        .sort(([a], [b]) => a.localeCompare(b));
    return entries.map(([k, v]) => `${k}=${v}`).join("&");
}

function formatCurrentCost(tier: TierForm | undefined, isToken: boolean): string {
    if (!tier || !tier.costConfigured) return "未配置";
    if (isToken) {
        return `入 ${tier.costInputTokenPrice ?? 0} / 出 ${tier.costOutputTokenPrice ?? 0}`;
    }
    return String(tier.costUnitPrice ?? 0);
}

function formatReferenceCost(ref: ReferencePriceTier, isToken: boolean): string {
    const cur = (ref.currency || "USD").toUpperCase();
    if (isToken) {
        const parts = [`入 ${ref.inputTokenCost ?? 0}`, `出 ${ref.outputTokenCost ?? 0}`];
        if ((ref.cachedTokenCost ?? 0) > 0) parts.push(`缓读 ${ref.cachedTokenCost}`);
        if ((ref.cacheWriteTokenCost ?? 0) > 0) parts.push(`缓写 ${ref.cacheWriteTokenCost}`);
        return `${cur} ${parts.join(" / ")} /1M`;
    }
    const per = normalizeReferenceBillingMode(ref.billingMode) === "per_second" ? "/秒" : "/次";
    return `${cur} ${ref.unitCost ?? 0}${per}`;
}

/**
 * 计算官方参考基准价与当前表单 SKU 档位的差异对比行：
 * - `currencyFactor`：成本折算系数（1 单位官方原币换算为算力点的系数，成本价永远以算力点落库，如 USD->算力点可填 72）；
 * - `saleFactor`：售价折算系数（1 单位官方原币换算为售价币种的汇率系数；外币售价时与成本系数独立，未传时回退为 `currencyFactor`）；
 * - `marginMultiplier`：仅在 `cost_and_price` 模式下生效的售价毛利倍率（如 1.5 表示基准售价 × 1.5）。
 */
export function buildReferencePricingDiffRows(params: {
    currentTiers: TierForm[];
    referenceTiers: ReferencePriceTier[];
    currencyFactor: number;
    saleFactor?: number;
    marginMultiplier: number;
}): ReferencePricingDiffRow[] {
    const costFactor = Number.isFinite(params.currencyFactor) && params.currencyFactor > 0 ? params.currencyFactor : 1;
    const saleFactor =
        params.saleFactor != null && Number.isFinite(params.saleFactor) && params.saleFactor > 0
            ? params.saleFactor
            : costFactor;
    const margin = Number.isFinite(params.marginMultiplier) && params.marginMultiplier > 0 ? params.marginMultiplier : 1;

    const existingBySelector = new Map<string, number>();
    params.currentTiers.forEach((tier, index) => {
        const key = canonicalSelectorKey(tier.selector);
        if (!existingBySelector.has(key)) {
            existingBySelector.set(key, index);
        }
    });

    return params.referenceTiers.map((ref, idx) => {
        const sel = ref.selector ?? {};
        const key = canonicalSelectorKey(sel);
        const mode = normalizeReferenceBillingMode(ref.billingMode);
        const isToken = mode === "token";
        // 若表单只有 1 条默认档位且参考也只有 1 条空 selector 档，直接原地更新该条。
        let matchedIndex: number | null = existingBySelector.has(key) ? (existingBySelector.get(key) ?? null) : null;
        if (matchedIndex === null && key === "" && params.currentTiers.length === 1) {
            matchedIndex = 0;
        }
        const existing = matchedIndex !== null ? params.currentTiers[matchedIndex] : undefined;

        const row: ReferencePricingDiffRow = {
            key: `${idx}:${key || "default"}`,
            name: ref.name || "默认规格",
            selector: sel,
            billingMode: mode,
            currency: (ref.currency || "USD").toUpperCase(),
            matchedTierIndex: matchedIndex,
            action: matchedIndex !== null ? "update" : "append",
            currentCostLabel: formatCurrentCost(existing, isToken),
            referenceCostLabel: formatReferenceCost(ref, isToken),
            rawTier: ref,
        };

        if (isToken) {
            row.convertedInputCost = roundPrice((ref.inputTokenCost ?? 0) * costFactor);
            row.convertedOutputCost = roundPrice((ref.outputTokenCost ?? 0) * costFactor);
            row.convertedCachedCost = roundPrice((ref.cachedTokenCost ?? 0) * costFactor);
            row.convertedCacheWriteCost = roundPrice((ref.cacheWriteTokenCost ?? 0) * costFactor);
            row.convertedInputSale = roundPrice((ref.inputTokenCost ?? 0) * saleFactor * margin);
            row.convertedOutputSale = roundPrice((ref.outputTokenCost ?? 0) * saleFactor * margin);
            row.convertedCachedSale = roundPrice((ref.cachedTokenCost ?? 0) * saleFactor * margin);
            row.convertedCacheWriteSale = roundPrice((ref.cacheWriteTokenCost ?? 0) * saleFactor * margin);
        } else {
            row.convertedCostUnit = roundPrice((ref.unitCost ?? 0) * costFactor);
            row.convertedSaleUnit = roundPrice((ref.unitCost ?? 0) * saleFactor * margin);
        }
        return row;
    });
}

/** 将差异对比结果不可变地应用到当前表单 `tiers`，支持仅写成本或同步写成本与售价。 */
export function applyReferencePricingDiff(params: {
    currentTiers: TierForm[];
    diffRows: ReferencePricingDiffRow[];
    applyMode: ReferencePricingApplyMode;
}): TierForm[] {
    const next = params.currentTiers.map((tier) => ({ ...tier }));
    for (const row of params.diffRows) {
        const isToken = row.billingMode === "token";
        const applyFields = (target: TierForm): TierForm => {
            const updated: TierForm = {
                ...target,
                billingMode: row.billingMode,
                costConfigured: true,
            };
            if (isToken) {
                updated.costInputTokenPrice = row.convertedInputCost ?? 0;
                updated.costOutputTokenPrice = row.convertedOutputCost ?? 0;
                updated.costCachedTokenPrice = row.convertedCachedCost ?? 0;
                updated.costCacheWriteTokenPrice = row.convertedCacheWriteCost ?? 0;
                if (params.applyMode === "cost_and_price") {
                    updated.inputTokenPrice = row.convertedInputSale ?? 0;
                    updated.outputTokenPrice = row.convertedOutputSale ?? 0;
                    updated.cachedTokenPrice = row.convertedCachedSale ?? 0;
                    updated.cacheWriteTokenPrice = row.convertedCacheWriteSale ?? 0;
                    updated.priceConfigured = true;
                }
            } else {
                updated.costUnitPrice = row.convertedCostUnit ?? 0;
                if (params.applyMode === "cost_and_price") {
                    updated.unitPrice = row.convertedSaleUnit ?? 0;
                    updated.priceConfigured = true;
                }
            }
            return updated;
        };

        if (row.matchedTierIndex !== null && next[row.matchedTierIndex]) {
            next[row.matchedTierIndex] = applyFields(next[row.matchedTierIndex]);
        } else {
            const created: TierForm = {
                name: row.name,
                selector: { ...row.selector },
                billingMode: row.billingMode,
                unitPrice: 0,
                enabled: true,
                priceConfigured: params.applyMode === "cost_and_price",
                costConfigured: true,
            };
            next.push(applyFields(created));
        }
    }
    return next;
}
