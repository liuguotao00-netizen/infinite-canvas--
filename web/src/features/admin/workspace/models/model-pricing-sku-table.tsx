import { Button, InputNumber, Popover, Select, Switch, Tooltip } from "antd";
import { Plus, Settings2 } from "lucide-react";
import { useState } from "react";

import { priceSelectorIssueMessages } from "@/features/admin/lib/channel-model-price-selector";
import type { TierForm } from "@/features/admin/types/admin-model-editor";

import { emptyTier } from "./model-editor-form";
import {
    formatPricingSkuValue,
    type classifyPricingTiers,
    type PricingCatalogPlan,
} from "./pricing-sku-utils";

type ClassifiedRows = ReturnType<typeof classifyPricingTiers>;

type ModelPricingSkuTableProps = {
    capability: string;
    capabilityConfig: Record<string, unknown> | null;
    billingMode: string;
    unit: string;
    unitPer: string;
    showRefVideoCol: boolean;
    saving: boolean;
    safeTiers: TierForm[];
    fieldCount: number;
    catalogPlan: PricingCatalogPlan;
    classified: ClassifiedRows;
    onSetTierField: (
        index: number,
        key: "unitPrice" | "referenceVideoUnitPrice" | "inputTokenPrice" | "outputTokenPrice" | "referenceVideoOutputTokenPrice" | "enabled",
        value: number | boolean,
    ) => void;
    onUpdateCostSimple: (index: number, key: "costUnitPrice" | "costOutputTokenPrice", value: number | null) => void;
    onUpdateCostToken: (index: number, key: "costInputTokenPrice" | "costOutputTokenPrice", value: number | null) => void;
    onReplaceTiers: (nextTiers: TierForm[]) => void;
    onRemoveTier: (index: number) => void;
    onToggleFallback: (checked: boolean) => void;
    onOpenAdvanced: (index: number) => void;
};

/** 按规格定价的三层 SKU 表格（主矩阵行 + 高优先级特例行 + 默认兜底行）及表底扩展栏。 */
export function ModelPricingSkuTable({
    capability,
    capabilityConfig,
    billingMode,
    unit,
    unitPer,
    showRefVideoCol,
    saving,
    safeTiers,
    fieldCount,
    catalogPlan,
    classified,
    onSetTierField,
    onUpdateCostSimple,
    onUpdateCostToken,
    onReplaceTiers,
    onRemoveTier,
    onToggleFallback,
    onOpenAdvanced,
}: ModelPricingSkuTableProps) {
    const [exOpen, setExOpen] = useState(false);
    const [exSelectorDraft, setExSelectorDraft] = useState<Record<string, string>>({});
    const [exPrice, setExPrice] = useState<number | null>(null);
    const [exCost, setExCost] = useState<number | null>(null);
    const [exError, setExError] = useState("");

    const specColCount = Math.max(1, classified.cols.length);
    const hasAnySkuRows =
        classified.matrixItems.length > 0 ||
        classified.exceptionItems.length > 0 ||
        Boolean(classified.fallbackItem);

    const handleOpenExceptionPopover = (open: boolean) => {
        setExOpen(open);
        if (open) {
            setExError("");
            const seed = safeTiers[0] || emptyTier(billingMode);
            setExPrice(seed.unitPrice ?? 0);
            setExCost(seed.costConfigured ? (seed.costUnitPrice ?? null) : null);
            setExSelectorDraft({});
        }
    };

    const handleAddException = () => {
        const cleanSelector: Record<string, string> = {};
        for (const [k, v] of Object.entries(exSelectorDraft)) {
            const trimmed = String(v ?? "").trim();
            if (trimmed && trimmed !== "*") cleanSelector[k] = trimmed;
        }
        const keyCount = Object.keys(cleanSelector).length;
        if (keyCount === 0) {
            setExError("请至少选择 1 个特例条件");
            return;
        }
        if (classified.effectiveMatrixKeys.length > 0 && keyCount <= classified.effectiveMatrixKeys.length) {
            setExError(`特例条件数（当前 ${keyCount} 项）须多于主矩阵维度（${classified.effectiveMatrixKeys.length} 项）才能优先命中`);
            return;
        }
        const seed = safeTiers[0] || emptyTier(billingMode);
        const mode = billingMode || seed.billingMode || "fixed_request";
        const label = Object.entries(cleanSelector)
            .map(([k, v]) => formatPricingSkuValue(capability, k, v))
            .join(" · ");
        const isPairToken = mode === "token" && capability !== "video";
        const candidateTier: TierForm = {
            ...emptyTier(mode),
            name: label || "特例规格",
            selector: cleanSelector,
            unitPrice: exPrice ?? seed.unitPrice ?? 0,
            referenceVideoUnitPrice: seed.referenceVideoUnitPrice,
            inputTokenPrice: isPairToken ? (exPrice ?? seed.inputTokenPrice ?? 0) : (seed.inputTokenPrice ?? 0),
            outputTokenPrice: exPrice ?? seed.outputTokenPrice ?? 0,
            referenceVideoOutputTokenPrice: seed.referenceVideoOutputTokenPrice,
            costConfigured: exCost != null,
            costUnitPrice: exCost ?? undefined,
            costInputTokenPrice: isPairToken ? (exCost ?? undefined) : undefined,
            costOutputTokenPrice: mode === "token" ? (exCost ?? undefined) : undefined,
            enabled: true,
        };

        const nextTiers = [...safeTiers];
        if (classified.fallbackItem) {
            nextTiers.splice(classified.fallbackItem.tierIndex, 0, candidateTier);
        } else {
            nextTiers.push(candidateTier);
        }
        const issues = priceSelectorIssueMessages({
            capability,
            capabilityConfig,
            tiers: nextTiers,
        });
        if (issues.length > 0) {
            setExError(issues[0]!);
            return;
        }
        onReplaceTiers(nextTiers);
        setExOpen(false);
        setExError("");
    };

    const renderPriceCells = (tierIndex: number, tier: TierForm) => {
        const mode = tier.billingMode || billingMode || "fixed_request";
        const enabled = tier.enabled !== false;
        const isPairToken = mode === "token" && capability !== "video";
        return (
            <>
                <td className="amd-num">
                    {tier.priceConfigured === false ? (
                        <span className="text-xs opacity-60">仅成本</span>
                    ) : mode === "image_usage" ? (
                        <span className="text-xs">
                            输入 {tier.imageInputPrice ?? 0} + {tier.imageOutputTiers?.length || 0} 档
                        </span>
                    ) : isPairToken ? (
                        <div className="inline-flex items-center gap-1.5">
                            <InputNumber
                                size="small"
                                controls={false}
                                min={0}
                                style={{ width: 72 }}
                                disabled={saving}
                                placeholder="输入"
                                aria-label="输入 Token 售价"
                                value={tier.inputTokenPrice ?? null}
                                onChange={(v) => onSetTierField(tierIndex, "inputTokenPrice", v ?? 0)}
                            />
                            <span className="opacity-45">/</span>
                            <InputNumber
                                size="small"
                                controls={false}
                                min={0}
                                style={{ width: 72 }}
                                disabled={saving}
                                placeholder="输出"
                                aria-label="输出 Token 售价"
                                value={tier.outputTokenPrice ?? null}
                                onChange={(v) => onSetTierField(tierIndex, "outputTokenPrice", v ?? 0)}
                            />
                        </div>
                    ) : mode === "token" && capability === "video" ? (
                        <InputNumber
                            size="small"
                            controls={false}
                            min={0}
                            style={{ width: 86 }}
                            disabled={saving}
                            value={tier.outputTokenPrice ?? null}
                            onChange={(v) => onSetTierField(tierIndex, "outputTokenPrice", v ?? 0)}
                        />
                    ) : (
                        <InputNumber
                            size="small"
                            controls={false}
                            min={0}
                            step={0.1}
                            style={{ width: 86 }}
                            disabled={saving}
                            value={tier.unitPrice ?? null}
                            onChange={(v) => onSetTierField(tierIndex, "unitPrice", v ?? 0)}
                        />
                    )}
                </td>

                {showRefVideoCol ? (
                    <td className="amd-num">
                        {mode === "token" ? (
                            <InputNumber
                                size="small"
                                controls={false}
                                min={0}
                                style={{ width: 86 }}
                                disabled={saving}
                                value={tier.referenceVideoOutputTokenPrice ?? null}
                                onChange={(v) => onSetTierField(tierIndex, "referenceVideoOutputTokenPrice", v ?? 0)}
                            />
                        ) : (
                            <InputNumber
                                size="small"
                                controls={false}
                                min={0}
                                step={0.1}
                                style={{ width: 86 }}
                                disabled={saving}
                                value={tier.referenceVideoUnitPrice ?? null}
                                onChange={(v) => onSetTierField(tierIndex, "referenceVideoUnitPrice", v ?? 0)}
                            />
                        )}
                    </td>
                ) : null}

                <td className="amd-num">
                    {mode === "image_usage" ? (
                        <span className="text-xs opacity-60">{tier.costConfigured ? `${tier.costImageInputPrice ?? 0}` : "—"}</span>
                    ) : isPairToken ? (
                        <div className="inline-flex items-center gap-1.5">
                            <InputNumber
                                size="small"
                                controls={false}
                                min={0}
                                style={{ width: 72 }}
                                disabled={saving}
                                placeholder="入—"
                                aria-label="输入 Token 成本"
                                value={tier.costConfigured ? (tier.costInputTokenPrice ?? null) : null}
                                onChange={(v) => onUpdateCostToken(tierIndex, "costInputTokenPrice", v)}
                            />
                            <span className="opacity-45">/</span>
                            <InputNumber
                                size="small"
                                controls={false}
                                min={0}
                                style={{ width: 72 }}
                                disabled={saving}
                                placeholder="出—"
                                aria-label="输出 Token 成本"
                                value={tier.costConfigured ? (tier.costOutputTokenPrice ?? null) : null}
                                onChange={(v) => onUpdateCostToken(tierIndex, "costOutputTokenPrice", v)}
                            />
                        </div>
                    ) : mode === "token" && capability === "video" ? (
                        <InputNumber
                            size="small"
                            controls={false}
                            min={0}
                            style={{ width: 86 }}
                            disabled={saving}
                            placeholder="—"
                            value={tier.costConfigured ? (tier.costOutputTokenPrice ?? null) : null}
                            onChange={(v) => onUpdateCostSimple(tierIndex, "costOutputTokenPrice", v)}
                        />
                    ) : (
                        <InputNumber
                            size="small"
                            controls={false}
                            min={0}
                            step={0.1}
                            style={{ width: 86 }}
                            disabled={saving}
                            placeholder="—"
                            value={tier.costConfigured ? (tier.costUnitPrice ?? null) : null}
                            onChange={(v) => onUpdateCostSimple(tierIndex, "costUnitPrice", v)}
                        />
                    )}
                </td>

                <td>
                    <Switch
                        size="small"
                        checked={enabled}
                        disabled={saving}
                        onChange={(checked) => onSetTierField(tierIndex, "enabled", checked)}
                    />
                </td>
            </>
        );
    };

    const exceptionPopoverContent = (
        <div className="w-[320px] space-y-3">
            <div className="text-xs text-neutral-500">
                选择多于主矩阵维度的具体规格组合，命中时将自动优先于常规行结算：
            </div>
            <div className="grid grid-cols-2 gap-2">
                {catalogPlan.exceptionDims.map((dim) => (
                    <div key={dim.key} className="space-y-1">
                        <div className="text-xs text-neutral-500">{dim.label}</div>
                        <Select
                            size="small"
                            className="w-full"
                            allowClear
                            placeholder="不限"
                            value={exSelectorDraft[dim.key] || undefined}
                            options={dim.options.map((o) => ({ label: o.label, value: o.value }))}
                            onChange={(val) => {
                                setExError("");
                                setExSelectorDraft((prev) => ({ ...prev, [dim.key]: val || "" }));
                            }}
                        />
                    </div>
                ))}
            </div>
            <div className="grid grid-cols-2 gap-2 border-t border-[var(--amd-border)] pt-2.5">
                <div className="space-y-1">
                    <div className="text-xs text-neutral-500">
                        售价（{unit}/{unitPer}）
                    </div>
                    <InputNumber
                        size="small"
                        controls={false}
                        min={0}
                        step={0.1}
                        className="w-full"
                        value={exPrice}
                        onChange={setExPrice}
                    />
                </div>
                <div className="space-y-1">
                    <div className="text-xs text-neutral-500">成本（算力点）</div>
                    <InputNumber
                        size="small"
                        controls={false}
                        min={0}
                        step={0.1}
                        className="w-full"
                        placeholder="可选"
                        value={exCost}
                        onChange={setExCost}
                    />
                </div>
            </div>
            {exError ? <div className="text-xs text-red-500">{exError}</div> : null}
            <div className="flex justify-end gap-2">
                <Button size="small" onClick={() => setExOpen(false)}>
                    取消
                </Button>
                <Button size="small" type="primary" onClick={handleAddException}>
                    添加特例
                </Button>
            </div>
        </div>
    );

    return (
        <div className="amd-table-wrap border-t border-[var(--amd-border)]">
            <table className="amd-table">
                <thead>
                    <tr>
                        {classified.cols.length > 0 ? (
                            classified.cols.map((col) => <th key={col.key}>{col.label}</th>)
                        ) : (
                            <th>规格</th>
                        )}
                        <th>
                            用户售价（{unit}/{unitPer}）
                        </th>
                        {showRefVideoCol ? (
                            <th>
                                带参考视频（{unit}/{unitPer}）
                            </th>
                        ) : null}
                        <th>积分成本（算力点）</th>
                        <th style={{ width: 68 }}>启用</th>
                        <th className="is-right" style={{ width: 148 }}>
                            操作
                        </th>
                    </tr>
                </thead>
                <tbody>
                    {hasAnySkuRows ? (
                        <>
                            {classified.matrixItems.map(({ tierIndex, tier, cells }) => {
                                const hasUpstream = Boolean(tier.providerModelKey?.trim());
                                return (
                                    <tr key={`m-${tierIndex}`}>
                                        {classified.cols.map((col, idx) => (
                                            <td key={col.key} className={idx === 0 ? "font-medium" : ""}>
                                                {cells[col.key]}
                                            </td>
                                        ))}
                                        {renderPriceCells(tierIndex, tier)}
                                        <td className="is-right whitespace-nowrap">
                                            <Tooltip title={hasUpstream ? `独立上游 ID：${tier.providerModelKey}` : undefined}>
                                                <Button
                                                    size="small"
                                                    icon={<Settings2 size={12} />}
                                                    disabled={saving}
                                                    onClick={() => onOpenAdvanced(tierIndex)}
                                                >
                                                    高级{hasUpstream ? " · ID" : ""}
                                                </Button>
                                            </Tooltip>
                                        </td>
                                    </tr>
                                );
                            })}

                            {classified.exceptionItems.map(({ tierIndex, tier, summary }) => {
                                const hasUpstream = Boolean(tier.providerModelKey?.trim());
                                return (
                                    <tr key={`ex-${tierIndex}`}>
                                        <td colSpan={specColCount} className="font-medium">
                                            <Tooltip title="命中条件更具体，优先于上方常规矩阵行结算">
                                                <span className="amd-mini-badge">特例优先</span>
                                            </Tooltip>
                                            <span>{summary}</span>
                                        </td>
                                        {renderPriceCells(tierIndex, tier)}
                                        <td className="is-right whitespace-nowrap">
                                            <span className="inline-flex items-center gap-1.5">
                                                <Button
                                                    size="small"
                                                    icon={<Settings2 size={12} />}
                                                    disabled={saving}
                                                    onClick={() => onOpenAdvanced(tierIndex)}
                                                >
                                                    高级{hasUpstream ? " · ID" : ""}
                                                </Button>
                                                {fieldCount > 1 ? (
                                                    <Button
                                                        size="small"
                                                        danger
                                                        disabled={saving}
                                                        onClick={() => onRemoveTier(tierIndex)}
                                                    >
                                                        移除
                                                    </Button>
                                                ) : null}
                                            </span>
                                        </td>
                                    </tr>
                                );
                            })}

                            {classified.fallbackItem ? (
                                <tr key={`fb-${classified.fallbackItem.tierIndex}`}>
                                    <td colSpan={specColCount} className="text-neutral-500">
                                        <Tooltip title="未命中上方具体规格时的保底价格（selector 为空）">
                                            <span className="amd-mini-badge">默认兜底</span>
                                        </Tooltip>
                                        <span>其余未列出的规格</span>
                                    </td>
                                    {renderPriceCells(classified.fallbackItem.tierIndex, classified.fallbackItem.tier)}
                                    <td className="is-right whitespace-nowrap">
                                        <Button
                                            size="small"
                                            icon={<Settings2 size={12} />}
                                            disabled={saving}
                                            onClick={() => onOpenAdvanced(classified.fallbackItem!.tierIndex)}
                                        >
                                            高级{classified.fallbackItem.tier.providerModelKey?.trim() ? " · ID" : ""}
                                        </Button>
                                    </td>
                                </tr>
                            ) : null}
                        </>
                    ) : (
                        <tr>
                            <td colSpan={specColCount + (showRefVideoCol ? 5 : 4)} className="py-6 text-center text-xs text-neutral-400">
                                请勾选至少 1 个规格维度，或切换为「一口价」
                            </td>
                        </tr>
                    )}
                </tbody>
            </table>

            <div className="amd-sku-foot">
                <div className="flex flex-wrap items-center gap-2">
                    {catalogPlan.exceptionDims.length > 1 ? (
                        <Popover
                            trigger="click"
                            placement="topLeft"
                            open={exOpen}
                            onOpenChange={handleOpenExceptionPopover}
                            content={exceptionPopoverContent}
                        >
                            <Button size="small" icon={<Plus size={12} />} disabled={saving}>
                                添加特例规格
                            </Button>
                        </Popover>
                    ) : null}
                </div>
                <span className="amd-inline-kv">
                    <span>保留默认兜底价</span>
                    <Switch
                        size="small"
                        checked={Boolean(classified.fallbackItem)}
                        disabled={
                            saving ||
                            (Boolean(classified.fallbackItem) &&
                                classified.matrixItems.length === 0 &&
                                classified.exceptionItems.length === 0)
                        }
                        onChange={onToggleFallback}
                    />
                </span>
            </div>
        </div>
    );
}
