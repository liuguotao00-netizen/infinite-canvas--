import { Alert, App, Button, Checkbox, Drawer, Form, InputNumber, Modal, Popover, Segmented, Select, Switch, Tooltip, type FormInstance } from "antd";
import { CloudDownload, LayoutTemplate, Settings2 } from "lucide-react";
import { memo, useEffect, useMemo, useRef, useState } from "react";

import { billingModeSegmentOptions, priceCurrencyUnit } from "@/features/admin/lib/channel-model-billing";
import { priceSelectorIssueMessages } from "@/features/admin/lib/channel-model-price-selector";
import type { EditorForm, TierForm } from "@/features/admin/types/admin-model-editor";

import { emptyTier } from "./model-editor-form";
import { currencyOptions } from "./model-page-utils";
import { ModelPricingSkuTable } from "./model-pricing-sku-table";
import { PriceTierFields } from "./price-tier-fields";
import { PricingTemplatePanel } from "./pricing-template-panel";
import { ReferencePricingSyncModal } from "./reference-pricing-sync-modal";
import {
    activeSelectorEntries,
    applyBillingModeToTiers,
    buildPricingCatalogPlan,
    classifyPricingTiers,
    compilePricingEditorState,
    formatPricingSkuValue,
    parsePricingEditorState,
    transformPricingEditorDims,
    type PricingDisplayMode,
    type PricingEditorState,
} from "./pricing-sku-utils";
import { TokenPriceRulesEditor } from "./token-price-rules-editor";

type ModelPricingSectionProps = {
    form: FormInstance<EditorForm>;
    saving: boolean;
    capability: string;
    protocol: string;
    capabilityConfig: Record<string, unknown> | null;
    modelUpstream: string;
    capabilityNeedsReview: boolean;
    /** 表单校验失败落在某个价格档时，自动展开对应抽屉定位。 */
    focusedTierIndex?: number | null;
    onFocusedTierHandled?: () => void;
};

function billingPerUnit(mode?: string): string {
    if (mode === "per_second") return "秒";
    if (mode === "token") return "M";
    return "次";
}

/** 区块 4：定价与成本面板（基于显式正交 PricingEditorState，顶层计费方式全局驱动一口价与 SKU 矩阵）。 */
export const ModelPricingSection = memo(function ModelPricingSection({
    form,
    saving,
    capability,
    protocol,
    capabilityConfig,
    modelUpstream,
    capabilityNeedsReview,
    focusedTierIndex,
    onFocusedTierHandled,
}: ModelPricingSectionProps) {
    const { modal } = App.useApp();
    const priceCurrency = Form.useWatch("priceCurrency", { form, preserve: true }) || "credits";
    const billingMode = Form.useWatch("billingMode", { form, preserve: true }) || "fixed_request";
    const referenceVideoBilling = Form.useWatch("referenceVideoBilling", { form, preserve: true }) === true;
    const watchedTiers = Form.useWatch("tiers", { form, preserve: true });
    const safeTiers = useMemo(() => (Array.isArray(watchedTiers) ? watchedTiers : []), [watchedTiers]);
    const priceSelectorIssues = useMemo(
        () =>
            priceSelectorIssueMessages({
                capability,
                capabilityConfig,
                tiers: safeTiers,
            }),
        [capability, capabilityConfig, safeTiers],
    );

    const catalogPlan = useMemo(
        () => buildPricingCatalogPlan(capability, capabilityConfig, safeTiers),
        [capability, capabilityConfig, safeTiers],
    );
    const availableDims = catalogPlan.dims;
    const supportsSku = availableDims.length > 0;

    // 顶层计费方式按能力与协议精准过滤，杜绝非法计费模式误选。
    const topBillingModeOptions = useMemo(
        () => billingModeSegmentOptions(capability, protocol),
        [capability, protocol],
    );

    const [modeOverride, setModeOverride] = useState<PricingDisplayMode | null>(null);
    const [selectedDimKeysOverride, setSelectedDimKeysOverride] = useState<string[] | null>(null);
    const [activeTierIndex, setActiveTierIndex] = useState<number | null>(null);
    const [templateModalOpen, setTemplateModalOpen] = useState(false);
    const [referenceSyncOpen, setReferenceSyncOpen] = useState(false);
    const [batchOpen, setBatchOpen] = useState(false);
    const [batchPrice, setBatchPrice] = useState<number | null>(null);
    const [batchCost, setBatchCost] = useState<number | null>(null);
    const prevCapabilityRef = useRef(capability);

    useEffect(() => {
        if (prevCapabilityRef.current !== capability) {
            prevCapabilityRef.current = capability;
            setModeOverride(null);
            setSelectedDimKeysOverride(null);
            setBatchOpen(false);
        }
    }, [capability]);

    useEffect(() => {
        if (focusedTierIndex != null) {
            setActiveTierIndex(focusedTierIndex);
            onFocusedTierHandled?.();
        }
    }, [focusedTierIndex, onFocusedTierHandled]);

    // 一次性解析显式正交定价状态。
    const editorState: PricingEditorState = useMemo(
        () =>
            parsePricingEditorState({
                capability,
                capabilityConfig,
                plan: catalogPlan,
                billingMode,
                priceCurrency,
                tiers: safeTiers,
                modeOverride,
                activeDimKeysOverride: selectedDimKeysOverride,
            }),
        [billingMode, capability, capabilityConfig, catalogPlan, modeOverride, priceCurrency, safeTiers, selectedDimKeysOverride],
    );

    const displayMode: PricingDisplayMode = editorState.mode;
    const isSku = supportsSku && displayMode === "sku";
    const activeDimKeys = editorState.activeDims;

    const classified = useMemo(
        () => classifyPricingTiers(capability, capabilityConfig, catalogPlan, activeDimKeys, safeTiers),
        [activeDimKeys, capability, capabilityConfig, catalogPlan, safeTiers],
    );

    const coupledSizeActive = Boolean(catalogPlan.coupledSizePresets.length > 0 && activeDimKeys.includes("size"));
    const unit = priceCurrencyUnit(priceCurrency);
    const unitPer = billingPerUnit(billingMode);
    const showRefVideoCol = capability === "video" && referenceVideoBilling && (billingMode === "per_second" || billingMode === "token");

    /** 顶层计费方式变更时全局驱动所有档位 billingMode，确保界面输入框与保存契约一致。 */
    const handleTopBillingModeChange = (nextMode: string) => {
        form.setFieldValue("billingMode", nextMode);
        form.setFieldValue("tiers", applyBillingModeToTiers(safeTiers, nextMode));
    };

    /** 更新指定档位字段；若历史模型尚无价档记录，先以 emptyTier(billingMode) 补齐默认结构再写入，防止丢失 priceConfigured/enabled/billingMode。 */
    const patchTierAt = (index: number, patch: Partial<TierForm>) => {
        const currentTiers = Array.isArray(form.getFieldValue("tiers"))
            ? (form.getFieldValue("tiers") as TierForm[])
            : [];
        const nextTiers = currentTiers.slice();
        const baseTier = nextTiers[index] ?? emptyTier(billingMode);
        nextTiers[index] = {
            ...baseTier,
            ...patch,
        };
        form.setFieldValue("tiers", nextTiers);
    };

    const setTierField = (
        index: number,
        key: "unitPrice" | "referenceVideoUnitPrice" | "inputTokenPrice" | "outputTokenPrice" | "referenceVideoOutputTokenPrice" | "enabled",
        value: number | boolean,
    ) => {
        if (key === "enabled") {
            patchTierAt(index, { enabled: value as boolean });
            return;
        }
        const current = safeTiers[index];
        const priceConfiguredPatch = current?.priceConfigured === false ? {} : { priceConfigured: true };
        patchTierAt(index, { [key]: value as number, ...priceConfiguredPatch } as Partial<TierForm>);
    };

    const updateCostSimple = (index: number, key: "costUnitPrice" | "costOutputTokenPrice", value: number | null) => {
        patchTierAt(index, {
            [key]: value ?? undefined,
            costConfigured: value != null,
        } as Partial<TierForm>);
    };

    const updateCostPairToken = (index: number, key: "costInputTokenPrice" | "costOutputTokenPrice", value: number | null) => {
        const tier = safeTiers[index];
        const otherVal = key === "costInputTokenPrice" ? tier?.costOutputTokenPrice : tier?.costInputTokenPrice;
        patchTierAt(index, {
            [key]: value ?? undefined,
            costConfigured: value != null || otherVal != null,
        } as Partial<TierForm>);
    };

    const applySwitchToFlat = () => {
        setModeOverride("flat");
        setSelectedDimKeysOverride([]);
        setBatchOpen(false);
        const nextState = transformPricingEditorDims({
            state: editorState,
            capability,
            capabilityConfig,
            plan: catalogPlan,
            nextDims: [],
        });
        form.setFieldValue(
            "tiers",
            compilePricingEditorState(nextState, { capability, capabilityConfig, plan: catalogPlan }),
        );
    };

    const handleSwitchMode = (nextMode: PricingDisplayMode) => {
        if (nextMode === displayMode) return;
        setBatchOpen(false);
        if (nextMode === "flat") {
            const hasMultiOrScopedTiers =
                safeTiers.length > 1 || safeTiers.some((t) => activeSelectorEntries(t.selector).length > 0);
            if (hasMultiOrScopedTiers) {
                modal.confirm({
                    title: "确认切换为一口价？",
                    content: `当前已配置 ${safeTiers.length} 个价格档位，切换为一口价后将合并为单一默认价格并清除规格矩阵与特例条件。`,
                    okText: "确认切换",
                    okButtonProps: { danger: true },
                    cancelText: "保留当前规格",
                    onOk: applySwitchToFlat,
                });
                return;
            }
            applySwitchToFlat();
            return;
        }

        setModeOverride("sku");
        const candidateDims = activeDimKeys.length > 0 ? activeDimKeys : availableDims[0] ? [availableDims[0].key] : [];
        if (candidateDims.length > 0) {
            setSelectedDimKeysOverride(candidateDims);
            const nextState = transformPricingEditorDims({
                state: editorState,
                capability,
                capabilityConfig,
                plan: catalogPlan,
                nextDims: candidateDims,
                keepFallback: true,
            });
            form.setFieldValue(
                "tiers",
                compilePricingEditorState(nextState, { capability, capabilityConfig, plan: catalogPlan }),
            );
        }
    };

    const handleToggleDim = (dimKey: string, checked: boolean) => {
        const nextKeys = checked
            ? availableDims.map((d) => d.key).filter((k) => activeDimKeys.includes(k) || k === dimKey)
            : activeDimKeys.filter((k) => k !== dimKey);

        const nextState = transformPricingEditorDims({
            state: editorState,
            capability,
            capabilityConfig,
            plan: catalogPlan,
            nextDims: nextKeys,
            keepFallback: Boolean(editorState.fallback),
        });

        // 取消最后一个维度时自动收敛回一口价基础定价，避免残留空表。
        setModeOverride(nextState.mode);
        setSelectedDimKeysOverride(nextState.activeDims);
        form.setFieldValue(
            "tiers",
            compilePricingEditorState(nextState, { capability, capabilityConfig, plan: catalogPlan }),
        );
    };

    const handleToggleFallback = (checked: boolean) => {
        if (checked) {
            if (classified.fallbackItem) return;
            const seed = safeTiers[0] || emptyTier(billingMode);
            form.setFieldValue("tiers", [
                ...safeTiers,
                {
                    ...emptyTier(billingMode || seed.billingMode),
                    name: "默认兜底",
                    selector: {},
                    unitPrice: seed.unitPrice ?? 0,
                    referenceVideoUnitPrice: seed.referenceVideoUnitPrice,
                    inputTokenPrice: seed.inputTokenPrice ?? 0,
                    outputTokenPrice: seed.outputTokenPrice ?? 0,
                    referenceVideoOutputTokenPrice: seed.referenceVideoOutputTokenPrice,
                    costConfigured: seed.costConfigured,
                    costUnitPrice: seed.costUnitPrice,
                    costInputTokenPrice: seed.costInputTokenPrice,
                    costOutputTokenPrice: seed.costOutputTokenPrice,
                    enabled: true,
                },
            ]);
        } else if (classified.fallbackItem && safeTiers.length > 1) {
            form.setFieldValue(
                "tiers",
                safeTiers.filter((_, idx) => idx !== classified.fallbackItem!.tierIndex),
            );
        }
    };

    const handleApplyBatch = () => {
        if (batchPrice == null && batchCost == null) {
            setBatchOpen(false);
            return;
        }
        const matrixIdxSet = new Set(classified.matrixItems.map((item) => item.tierIndex));
        const targetAll = matrixIdxSet.size === 0;
        const nextTiers = safeTiers.map((tier, idx) => {
            if (!targetAll && !matrixIdxSet.has(idx)) return tier;
            const mode = tier.billingMode || billingMode || "fixed_request";
            const updated: TierForm = { ...tier };
            if (batchPrice != null && tier.priceConfigured !== false) {
                if (mode === "token" && capability === "video") updated.outputTokenPrice = batchPrice;
                else if (mode === "token") {
                    updated.inputTokenPrice = batchPrice;
                    updated.outputTokenPrice = batchPrice;
                } else if (mode !== "image_usage") {
                    updated.unitPrice = batchPrice;
                }
            }
            if (batchCost != null) {
                if (mode === "token" && capability === "video") {
                    updated.costOutputTokenPrice = batchCost;
                    updated.costConfigured = true;
                } else if (mode === "token") {
                    updated.costInputTokenPrice = batchCost;
                    updated.costOutputTokenPrice = batchCost;
                    updated.costConfigured = true;
                } else if (mode !== "image_usage") {
                    updated.costUnitPrice = batchCost;
                    updated.costConfigured = true;
                }
            }
            return updated;
        });
        form.setFieldValue("tiers", nextTiers);
        setBatchPrice(null);
        setBatchCost(null);
        setBatchOpen(false);
    };

    const flatTier = safeTiers[0] || emptyTier(billingMode);
    const flatMode = flatTier.billingMode || billingMode || "fixed_request";
    const flatUnitPer = billingPerUnit(flatMode);
    const isFlatPairToken = flatMode === "token" && (capability === "text" || capability === "audio");
    const batchTargetCount = classified.matrixItems.length || safeTiers.length;

    const batchPopoverContent = (
        <div className="w-[248px] space-y-3">
            <div className="space-y-1">
                <div className="text-xs text-neutral-500">
                    统一售价（{unit}/{unitPer}）
                </div>
                <InputNumber size="small" controls={false} min={0} step={0.1} className="w-full" placeholder="留空不改" value={batchPrice} onChange={setBatchPrice} />
            </div>
            <div className="space-y-1">
                <div className="text-xs text-neutral-500">统一成本（算力点）</div>
                <InputNumber size="small" controls={false} min={0} step={0.1} className="w-full" placeholder="留空不改" value={batchCost} onChange={setBatchCost} />
            </div>
            <div className="flex justify-end gap-2">
                <Button size="small" onClick={() => setBatchOpen(false)}>
                    取消
                </Button>
                <Button size="small" type="primary" onClick={handleApplyBatch}>
                    应用到 {batchTargetCount} 项
                </Button>
            </div>
        </div>
    );

    const activeTierIsMatrix = useMemo(
        () => activeTierIndex !== null && classified.matrixItems.some((m) => m.tierIndex === activeTierIndex),
        [activeTierIndex, classified.matrixItems],
    );

    return (
        <section id="sec-pricing" className="amd-panel is-overflow-visible" data-sec="pricing">
            <div className="amd-panel-head">
                <h2 className="amd-panel-title">定价与成本</h2>
                <div className="amd-panel-tools">
                    {isSku && safeTiers.length > 0 && billingMode !== "image_usage" ? (
                        <Popover trigger="click" placement="bottomRight" open={batchOpen} onOpenChange={setBatchOpen} content={batchPopoverContent}>
                            <Button size="small" disabled={saving}>
                                批量填价
                            </Button>
                        </Popover>
                    ) : null}
                    <Button size="small" icon={<CloudDownload size={12} />} disabled={saving} onClick={() => setReferenceSyncOpen(true)}>
                        同步官方基准价
                    </Button>
                    <Button size="small" icon={<LayoutTemplate size={12} />} disabled={saving} onClick={() => setTemplateModalOpen(true)}>
                        定价模板
                    </Button>
                </div>
            </div>

            {priceSelectorIssues.length || capabilityNeedsReview ? (
                <div className="space-y-3 px-5 pt-4">
                    {priceSelectorIssues.length ? (
                        <Alert type="error" showIcon title="价档条件存在问题（请修正后再保存）" description={priceSelectorIssues[0]} />
                    ) : null}
                    {capabilityNeedsReview ? (
                        <Alert type="warning" showIcon title="请核对定价" description="能力或协议已变更，请重新检查规格条件、计费方式和金额。" />
                    ) : null}
                </div>
            ) : null}

            <div className="amd-rows">
                <div className="amd-row">
                    <span className="amd-row-k">计费方式</span>
                    <div className="amd-row-v">
                        <Form.Item name="priceCurrency" rules={[{ required: true }]} className="!mb-0">
                            <Segmented
                                size="small"
                                disabled={saving}
                                options={currencyOptions.map((opt) => ({
                                    label: opt.value === "credits" ? "算力点" : opt.value,
                                    value: opt.value,
                                }))}
                            />
                        </Form.Item>
                        <Form.Item name="billingMode" rules={[{ required: true }]} className="!mb-0">
                            <Select
                                size="small"
                                style={{ width: 132 }}
                                disabled={saving}
                                options={topBillingModeOptions}
                                onChange={(val) => handleTopBillingModeChange(String(val))}
                            />
                        </Form.Item>
                        {capability === "video" ? (
                            <>
                                <span className="amd-sep-dot">·</span>
                                <span className="amd-inline-kv">
                                    <Tooltip title="开启后，按秒 / 视频 Token 档需另填带参考视频价格。">
                                        <span>参考视频独立计费</span>
                                    </Tooltip>
                                    <Form.Item name="referenceVideoBilling" valuePropName="checked" className="!mb-0">
                                        <Switch size="small" disabled={saving} />
                                    </Form.Item>
                                </span>
                            </>
                        ) : null}
                    </div>
                </div>

                {supportsSku ? (
                    <div className="amd-row">
                        <span className="amd-row-k">定价模式</span>
                        <div className="amd-row-v">
                            <Segmented
                                size="small"
                                disabled={saving}
                                value={displayMode}
                                options={[
                                    { label: "一口价", value: "flat" },
                                    { label: "按规格定价", value: "sku" },
                                ]}
                                onChange={(val) => handleSwitchMode(val as PricingDisplayMode)}
                            />
                            {isSku && availableDims.length > 0 ? (
                                <>
                                    <span className="amd-sep-dot">·</span>
                                    {availableDims.map((dim) => {
                                        const autoIncluded = dim.key === "imageResolution" && coupledSizeActive;
                                        const checked = autoIncluded || activeDimKeys.includes(dim.key);
                                        return (
                                            <Tooltip key={dim.key} title={autoIncluded ? "像素尺寸已自动关联对应 K 档，无需重复相乘" : undefined}>
                                                <Checkbox disabled={saving || autoIncluded} checked={checked} onChange={(e) => handleToggleDim(dim.key, e.target.checked)}>
                                                    {dim.label}
                                                </Checkbox>
                                            </Tooltip>
                                        );
                                    })}
                                </>
                            ) : null}
                        </div>
                    </div>
                ) : null}

                {!isSku ? (
                    <>
                        <div className="amd-row">
                            <span className="amd-row-k">
                                用户售价（{unit}/{flatUnitPer}）
                            </span>
                            <div className="amd-row-v">
                                {flatTier.priceConfigured === false ? (
                                    <span className="text-xs opacity-60">仅成本档（可在高级规则中切换）</span>
                                ) : isFlatPairToken ? (
                                    <>
                                        <span className="amd-inline-kv">
                                            输入
                                            <InputNumber size="small" controls={false} min={0} style={{ width: 88 }} disabled={saving} aria-label="输入 Token 售价" value={flatTier.inputTokenPrice ?? null} onChange={(v) => setTierField(0, "inputTokenPrice", v ?? 0)} />
                                        </span>
                                        <span className="amd-sep-dot">·</span>
                                        <span className="amd-inline-kv">
                                            输出
                                            <InputNumber size="small" controls={false} min={0} style={{ width: 88 }} disabled={saving} aria-label="输出 Token 售价" value={flatTier.outputTokenPrice ?? null} onChange={(v) => setTierField(0, "outputTokenPrice", v ?? 0)} />
                                        </span>
                                    </>
                                ) : flatMode === "token" && capability === "video" ? (
                                    <>
                                        <InputNumber size="small" controls={false} min={0} style={{ width: 96 }} disabled={saving} value={flatTier.outputTokenPrice ?? null} onChange={(v) => setTierField(0, "outputTokenPrice", v ?? 0)} />
                                        {showRefVideoCol ? (
                                            <>
                                                <span className="amd-sep-dot">·</span>
                                                <span className="amd-inline-kv">
                                                    带参考视频
                                                    <InputNumber size="small" controls={false} min={0} style={{ width: 96 }} disabled={saving} value={flatTier.referenceVideoOutputTokenPrice ?? null} onChange={(v) => setTierField(0, "referenceVideoOutputTokenPrice", v ?? 0)} />
                                                </span>
                                            </>
                                        ) : null}
                                    </>
                                ) : flatMode === "image_usage" ? (
                                    <span className="text-xs">
                                        输入 {flatTier.imageInputPrice ?? 0} + {flatTier.imageOutputTiers?.length || 0} 档输出（点高级规则配置）
                                    </span>
                                ) : (
                                    <>
                                        <InputNumber size="small" controls={false} min={0} step={0.1} style={{ width: 96 }} disabled={saving} aria-label="一口价用户售价" value={flatTier.unitPrice ?? null} onChange={(v) => setTierField(0, "unitPrice", v ?? 0)} />
                                        {showRefVideoCol ? (
                                            <>
                                                <span className="amd-sep-dot">·</span>
                                                <span className="amd-inline-kv">
                                                    带参考视频
                                                    <InputNumber size="small" controls={false} min={0} step={0.1} style={{ width: 96 }} disabled={saving} value={flatTier.referenceVideoUnitPrice ?? null} onChange={(v) => setTierField(0, "referenceVideoUnitPrice", v ?? 0)} />
                                                </span>
                                            </>
                                        ) : null}
                                    </>
                                )}
                            </div>
                        </div>

                        <div className="amd-row">
                            <span className="amd-row-k">
                                积分成本（算力点/{flatUnitPer}）
                            </span>
                            <div className="amd-row-v">
                                {isFlatPairToken ? (
                                    <>
                                        <span className="amd-inline-kv">
                                            输入
                                            <InputNumber size="small" controls={false} min={0} style={{ width: 88 }} disabled={saving} placeholder="—" aria-label="输入 Token 成本" value={flatTier.costConfigured ? (flatTier.costInputTokenPrice ?? null) : null} onChange={(v) => updateCostPairToken(0, "costInputTokenPrice", v)} />
                                        </span>
                                        <span className="amd-sep-dot">·</span>
                                        <span className="amd-inline-kv">
                                            输出
                                            <InputNumber size="small" controls={false} min={0} style={{ width: 88 }} disabled={saving} placeholder="—" aria-label="输出 Token 成本" value={flatTier.costConfigured ? (flatTier.costOutputTokenPrice ?? null) : null} onChange={(v) => updateCostPairToken(0, "costOutputTokenPrice", v)} />
                                        </span>
                                    </>
                                ) : flatMode === "token" && capability === "video" ? (
                                    <InputNumber size="small" controls={false} min={0} style={{ width: 96 }} disabled={saving} placeholder="留空不记" value={flatTier.costConfigured ? (flatTier.costOutputTokenPrice ?? null) : null} onChange={(v) => updateCostSimple(0, "costOutputTokenPrice", v)} />
                                ) : flatMode === "image_usage" ? (
                                    <span className="text-xs opacity-60">{flatTier.costConfigured ? `输入 ${flatTier.costImageInputPrice ?? 0}` : "未配置"}</span>
                                ) : (
                                    <InputNumber size="small" controls={false} min={0} step={0.1} style={{ width: 96 }} disabled={saving} aria-label="一口价积分成本" placeholder="留空不记" value={flatTier.costConfigured ? (flatTier.costUnitPrice ?? null) : null} onChange={(v) => updateCostSimple(0, "costUnitPrice", v)} />
                                )}
                                <span className="amd-sep-dot">·</span>
                                <Button size="small" icon={<Settings2 size={12} />} disabled={saving} onClick={() => setActiveTierIndex(0)}>
                                    高级规则{flatTier.providerModelKey?.trim() ? " · ID" : ""}
                                </Button>
                            </div>
                        </div>
                    </>
                ) : null}
            </div>

            <Form.List name="tiers">
                {(fields, { remove }) => {
                    const safeActiveIdx = activeTierIndex !== null && activeTierIndex < fields.length ? activeTierIndex : null;
                    return (
                        <>
                            {isSku ? (
                                <ModelPricingSkuTable
                                    capability={capability}
                                    capabilityConfig={capabilityConfig}
                                    billingMode={billingMode}
                                    unit={unit}
                                    unitPer={unitPer}
                                    showRefVideoCol={showRefVideoCol}
                                    saving={saving}
                                    safeTiers={safeTiers}
                                    fieldCount={fields.length}
                                    catalogPlan={catalogPlan}
                                    classified={classified}
                                    onSetTierField={setTierField}
                                    onUpdateCostSimple={updateCostSimple}
                                    onUpdateCostToken={updateCostPairToken}
                                    onReplaceTiers={(nextTiers) => form.setFieldValue("tiers", nextTiers)}
                                    onRemoveTier={(idx) => {
                                        if (activeTierIndex === idx) setActiveTierIndex(null);
                                        else if (activeTierIndex !== null && activeTierIndex > idx) setActiveTierIndex(activeTierIndex - 1);
                                        remove(idx);
                                    }}
                                    onToggleFallback={handleToggleFallback}
                                    onOpenAdvanced={setActiveTierIndex}
                                />
                            ) : null}

                            <Drawer
                                title={
                                    safeActiveIdx !== null
                                        ? `高级规则 · ${(() => {
                                              const t = safeTiers[safeActiveIdx];
                                              const entries = activeSelectorEntries(t?.selector);
                                              if (entries.length) return entries.map(([k, v]) => formatPricingSkuValue(capability, k, v)).join(" · ");
                                              return t?.name || `价格档 ${safeActiveIdx + 1}`;
                                          })()}`
                                        : "高级规则"
                                }
                                destroyOnHidden
                                open={safeActiveIdx !== null}
                                width={560}
                                onClose={() => setActiveTierIndex(null)}
                                footer={
                                    <div className="flex justify-end">
                                        <Button type="primary" onClick={() => setActiveTierIndex(null)}>
                                            完成
                                        </Button>
                                    </div>
                                }
                            >
                                {safeActiveIdx !== null && fields[safeActiveIdx] ? (
                                    <PriceTierFields
                                        key={fields[safeActiveIdx]!.key}
                                        field={fields[safeActiveIdx]!}
                                        form={form}
                                        capability={capability}
                                        protocol={protocol}
                                        priceCurrency={priceCurrency}
                                        referenceVideoBilling={referenceVideoBilling}
                                        capabilityConfig={capabilityConfig}
                                        modelUpstream={modelUpstream}
                                        managedDimKeys={activeTierIsMatrix ? classified.effectiveMatrixKeys : []}
                                    />
                                ) : null}
                            </Drawer>
                        </>
                    );
                }}
            </Form.List>

            {capability === "text" ? (
                <div className="border-t border-[var(--amd-border)] px-5 py-4">
                    <TokenPriceRulesEditor form={form} capability={capability} priceCurrency={priceCurrency} />
                </div>
            ) : null}

            <Modal title="定价模板" open={templateModalOpen} onCancel={() => setTemplateModalOpen(false)} footer={null} width={620} destroyOnHidden>
                <PricingTemplatePanel form={form} disabled={saving} />
            </Modal>

            {referenceSyncOpen ? (
                <ReferencePricingSyncModal
                    open={referenceSyncOpen}
                    onClose={() => setReferenceSyncOpen(false)}
                    form={form}
                    capability={capability}
                    protocol={protocol}
                    priceCurrency={priceCurrency}
                />
            ) : null}
        </section>
    );
});
