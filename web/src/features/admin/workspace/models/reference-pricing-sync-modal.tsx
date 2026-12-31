import { Alert, App, Button, Input, InputNumber, Modal, Radio, Space, Table, Tag, Typography, type FormInstance } from "antd";
import type { ColumnsType } from "antd/es/table";
import { RefreshCw } from "lucide-react";
import { useCallback, useEffect, useMemo, useState } from "react";

import { priceCurrencyUnit } from "@/features/admin/lib/channel-model-billing";
import {
    lookupAdminReferencePricing,
    type ReferencePricingResult,
} from "@/features/admin/services/gateway-policy";
import type { EditorForm } from "@/features/admin/types/admin-model-editor";
import { queryErrorMessage } from "@/shared/api/client";

import {
    applyReferencePricingDiff,
    buildReferencePricingDiffRows,
    type ReferencePricingApplyMode,
    type ReferencePricingDiffRow,
} from "./reference-pricing-utils";

type ReferencePricingSyncModalProps = {
    open: boolean;
    onClose: () => void;
    form: FormInstance<EditorForm>;
    capability: string;
    protocol: string;
    priceCurrency: string;
};

/** 成本价永远以算力点落库：默认按 1 CNY ≈ 10 算力点、1 USD ≈ 72 算力点给合理初值。 */
function defaultCostCreditsFactor(refCurrency: string): number {
    const ref = (refCurrency || "USD").toUpperCase();
    return ref === "CNY" ? 10 : 72;
}

/** 外币售价汇率初值（原币 → 售价币种）：同币为 1，跨币按参考汇率预填。 */
function defaultSaleExchangeFactor(refCurrency: string, formCurrency: string): number {
    const ref = (refCurrency || "USD").toUpperCase();
    const cur = (formCurrency || "credits").toUpperCase();
    if (cur === "USD") return ref === "USD" ? 1 : 0.14;
    if (cur === "CNY") return ref === "CNY" ? 1 : 7.2;
    return defaultCostCreditsFactor(ref);
}

/** 官方基准价一键同步 Diff 预览弹窗（成本汇率与外币售价系数彻底分离）。 */
export function ReferencePricingSyncModal({
    open,
    onClose,
    form,
    capability,
    protocol,
    priceCurrency,
}: ReferencePricingSyncModalProps) {
    const { message } = App.useApp();
    const [loading, setLoading] = useState(false);
    const [errorText, setErrorText] = useState("");
    const [searchKey, setSearchKey] = useState("");
    const [result, setResult] = useState<ReferencePricingResult | null>(null);
    const [applyMode, setApplyMode] = useState<ReferencePricingApplyMode>("cost_only");
    const [costFactor, setCostFactor] = useState<number>(72);
    const [saleFactor, setSaleFactor] = useState<number>(1);
    const [marginMultiplier, setMarginMultiplier] = useState<number>(1.5);

    const normalizedCurrency = (priceCurrency || "credits").toUpperCase();
    const isForeignSaleCurrency = normalizedCurrency === "USD" || normalizedCurrency === "CNY";

    const runLookup = useCallback(
        async (overrideKey?: string) => {
            const rawModelKey = String(form.getFieldValue("modelKey") ?? "").trim();
            const rawProviderKey = String(form.getFieldValue("providerModelKey") ?? "").trim();
            const targetKey = (overrideKey ?? "").trim();
            setLoading(true);
            setErrorText("");
            try {
                const res = await lookupAdminReferencePricing({
                    capability,
                    modelKey: targetKey || rawModelKey,
                    providerModelKey: targetKey || rawProviderKey || rawModelKey,
                    protocol,
                });
                setResult(res);
                if (res.matched) {
                    const refCur = res.currency || "USD";
                    setCostFactor(defaultCostCreditsFactor(refCur));
                    setSaleFactor(defaultSaleExchangeFactor(refCur, priceCurrency));
                }
            } catch (err) {
                setErrorText(queryErrorMessage(err, "查询官方基准价失败"));
            } finally {
                setLoading(false);
            }
        },
        [capability, form, priceCurrency, protocol],
    );

    useEffect(() => {
        if (!open) return;
        const initialKey = String(form.getFieldValue("providerModelKey") ?? form.getFieldValue("modelKey") ?? "").trim();
        setSearchKey(initialKey);
        void runLookup(initialKey);
    }, [form, open, runLookup]);

    const currentTiers = useMemo(() => {
        const tiers = form.getFieldValue("tiers");
        return Array.isArray(tiers) ? tiers : [];
    }, [form, open, result]);

    const diffRows = useMemo(() => {
        if (!result?.matched || !result.tiers?.length) return [];
        return buildReferencePricingDiffRows({
            currentTiers,
            referenceTiers: result.tiers,
            currencyFactor: costFactor,
            saleFactor: isForeignSaleCurrency ? saleFactor : costFactor,
            marginMultiplier,
        });
    }, [costFactor, currentTiers, isForeignSaleCurrency, marginMultiplier, result, saleFactor]);

    const unit = priceCurrencyUnit(priceCurrency);

    const columns: ColumnsType<ReferencePricingDiffRow> = useMemo(
        () => [
            {
                title: "动作",
                dataIndex: "action",
                width: 72,
                render: (action: "update" | "append") =>
                    action === "update" ? <Tag color="blue">更新</Tag> : <Tag color="green">新增</Tag>,
            },
            {
                title: "规格档位",
                dataIndex: "name",
                width: 170,
            },
            {
                title: "当前成本（算力点）",
                dataIndex: "currentCostLabel",
                width: 150,
                render: (v: string) => <span className="font-mono text-xs text-zinc-500">{v}</span>,
            },
            {
                title: "官方原始基准价",
                dataIndex: "referenceCostLabel",
                width: 185,
                render: (v: string) => <span className="font-mono text-xs">{v}</span>,
            },
            {
                title: "写入成本（算力点）",
                key: "convertedCost",
                width: 155,
                render: (_, row) =>
                    row.billingMode === "token" ? (
                        <span className="font-mono text-xs">
                            入 {row.convertedInputCost} / 出 {row.convertedOutputCost}
                        </span>
                    ) : (
                        <span className="font-mono text-xs">{row.convertedCostUnit}</span>
                    ),
            },
            ...(applyMode === "cost_and_price"
                ? [
                      {
                          title: `写入售价（${unit}）`,
                          key: "convertedSale",
                          width: 155,
                          render: (_: unknown, row: ReferencePricingDiffRow) =>
                              row.billingMode === "token" ? (
                                  <span className="font-mono text-xs text-emerald-600 dark:text-emerald-400">
                                      入 {row.convertedInputSale} / 出 {row.convertedOutputSale}
                                  </span>
                              ) : (
                                  <span className="font-mono text-xs text-emerald-600 dark:text-emerald-400">
                                      {row.convertedSaleUnit}
                                  </span>
                              ),
                      },
                  ]
                : []),
        ],
        [applyMode, unit],
    );

    const handleConfirmApply = () => {
        if (diffRows.length === 0) return;
        const nextTiers = applyReferencePricingDiff({
            currentTiers,
            diffRows,
            applyMode,
        });
        form.setFieldValue("tiers", nextTiers);
        if (diffRows[0]?.billingMode && currentTiers.length <= 1) {
            form.setFieldValue("billingMode", diffRows[0].billingMode);
        }
        message.success(`已将 ${diffRows.length} 项官方参考价填入表单，请核对后点击底部「保存修改」生效`);
        onClose();
    };

    return (
        <Modal
            title="同步官方参考基准价"
            open={open}
            onCancel={onClose}
            width={920}
            destroyOnHidden
            footer={
                <div className="flex items-center justify-between">
                    <Typography.Text type="secondary" className="text-xs">
                        仅写入当前编辑表单，点击页面底部「保存修改」后才会正式落库。
                    </Typography.Text>
                    <Space>
                        <Button onClick={onClose}>取消</Button>
                        <Button type="primary" disabled={diffRows.length === 0} onClick={handleConfirmApply}>
                            应用 {diffRows.length} 条基准价到表单
                        </Button>
                    </Space>
                </div>
            }
        >
            <div className="space-y-4">
                <div className="flex flex-wrap items-center gap-2">
                    <Input
                        className="min-w-[260px] flex-1"
                        value={searchKey}
                        onChange={(e) => setSearchKey(e.target.value)}
                        onPressEnter={() => void runLookup(searchKey)}
                        placeholder="输入上游模型 ID 或型号关键词，例如 claude-sonnet-4 / doubao-seedance-2-5"
                    />
                    <Button icon={<RefreshCw size={13} />} loading={loading} onClick={() => void runLookup(searchKey)}>
                        重新匹配
                    </Button>
                </div>

                {errorText ? <Alert type="error" showIcon title={errorText} /> : null}

                {result?.matched ? (
                    <>
                        <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-zinc-200 bg-zinc-50 px-3.5 py-2.5 text-xs dark:border-zinc-800 dark:bg-zinc-900">
                            <Space wrap>
                                <Tag color="blue">{result.sourceLabel || result.source}</Tag>
                                <span className="font-medium">{result.providerName}</span>
                                <span className="font-mono text-zinc-500">{result.matchedModelId}</span>
                                <Tag>{result.currency}</Tag>
                            </Space>
                            {result.note ? <span className="text-zinc-500">{result.note}</span> : null}
                        </div>

                        <div className={`grid grid-cols-1 gap-3 rounded-lg border border-zinc-200 p-3 dark:border-zinc-800 ${isForeignSaleCurrency ? "md:grid-cols-4" : "md:grid-cols-3"}`}>
                            <div>
                                <div className="mb-1 text-xs text-zinc-500">写入模式</div>
                                <Radio.Group
                                    size="small"
                                    value={applyMode}
                                    onChange={(e) => setApplyMode(e.target.value as ReferencePricingApplyMode)}
                                >
                                    <Radio.Button value="cost_only">仅填成本价</Radio.Button>
                                    <Radio.Button value="cost_and_price">成本 + 换算售价</Radio.Button>
                                </Radio.Group>
                            </div>
                            <div>
                                <div className="mb-1 text-xs text-zinc-500">
                                    成本折算系数（1 {result.currency} = ? 算力点）
                                </div>
                                <InputNumber
                                    size="small"
                                    min={0.0001}
                                    step={0.5}
                                    value={costFactor}
                                    onChange={(v) => setCostFactor(Number(v) || 1)}
                                    className="w-full"
                                />
                            </div>
                            {isForeignSaleCurrency ? (
                                <div>
                                    <div className="mb-1 text-xs text-zinc-500">
                                        售价汇率系数（1 {result.currency} = ? {unit}）
                                    </div>
                                    <InputNumber
                                        size="small"
                                        min={0.0001}
                                        step={0.1}
                                        disabled={applyMode !== "cost_and_price"}
                                        value={saleFactor}
                                        onChange={(v) => setSaleFactor(Number(v) || 1)}
                                        className="w-full"
                                    />
                                </div>
                            ) : null}
                            <div>
                                <div className="mb-1 text-xs text-zinc-500">售价毛利倍率（仅换算售价时生效）</div>
                                <InputNumber
                                    size="small"
                                    min={1}
                                    step={0.1}
                                    disabled={applyMode !== "cost_and_price"}
                                    value={marginMultiplier}
                                    onChange={(v) => setMarginMultiplier(Number(v) || 1)}
                                    className="w-full"
                                    suffix="x"
                                />
                            </div>
                        </div>

                        <Table<ReferencePricingDiffRow>
                            size="small"
                            rowKey="key"
                            dataSource={diffRows}
                            columns={columns}
                            pagination={false}
                            scroll={{ x: 760 }}
                        />
                    </>
                ) : result && !loading ? (
                    <div className="space-y-3">
                        <Alert
                            type="info"
                            showIcon
                            title="未在官方基准库中找到精确匹配"
                            description="你可以修改上方模型型号关键词重试，或直接点选下方同能力官方参考条目："
                        />
                        {result.candidates?.length ? (
                            <div className="flex flex-wrap gap-2">
                                {result.candidates.map((cand) => (
                                    <Button
                                        key={cand.modelId}
                                        size="small"
                                        onClick={() => {
                                            setSearchKey(cand.modelId);
                                            void runLookup(cand.modelId);
                                        }}
                                    >
                                        {cand.providerName} · {cand.modelId} ({cand.currency})
                                    </Button>
                                ))}
                            </div>
                        ) : null}
                    </div>
                ) : null}
            </div>
        </Modal>
    );
}
