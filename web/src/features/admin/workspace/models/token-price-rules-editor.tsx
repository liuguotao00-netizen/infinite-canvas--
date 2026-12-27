import { useState } from "react";
import { Alert, Button, Checkbox, Collapse, Flex, Form, Input, InputNumber, Select, Switch, Typography, type FormInstance } from "antd";

import { findActiveTokenPriceRuleIndex, parseTokenPriceClock, priceCurrencyUnit } from "@/features/admin/lib/channel-model-billing";
import type { EditorForm } from "@/features/admin/types/admin-model-editor";

const weekdayOptions = [
    { label: "一", value: 1 },
    { label: "二", value: 2 },
    { label: "三", value: 3 },
    { label: "四", value: 4 },
    { label: "五", value: 5 },
    { label: "六", value: 6 },
    { label: "日", value: 7 },
];

export function TokenPriceRulesEditor({
    form,
    capability,
    priceCurrency,
}: {
    form: FormInstance<EditorForm>;
    capability: string;
    priceCurrency?: string;
}) {
    const tiers = Form.useWatch("tiers", form) || [];
    const [selectedTierIndex, setSelectedTierIndex] = useState<number>(0);

    if (capability !== "text") return null;
    const tokenIndexes = tiers.map((tier, index) => (tier?.billingMode === "token" ? index : -1)).filter((index) => index >= 0);
    if (!tokenIndexes.length) return null;
    const tierIndex = tokenIndexes.includes(selectedTierIndex) ? selectedTierIndex : tokenIndexes[0];
    const currentTier = tiers[tierIndex];
    const rulesEnabled = currentTier?.tokenPriceRulesEnabled === true;
    const rules = currentTier?.tokenPriceRules || [];
    const activeRuleIndex = rulesEnabled ? findActiveTokenPriceRuleIndex(rules) : -1;
    const unit = priceCurrencyUnit(priceCurrency);

    return (
        <Collapse
            className="mt-3"
            items={[
                {
                    key: "token-rules",
                    label: "分时与上下文 Token 价格（可选）",
                    children: (
                        <Flex vertical gap={12}>
                            <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
                                <Flex align="center" gap={8} wrap="wrap">
                                    <Typography.Text type="secondary" className="text-xs">
                                        挂载目标 Token 档：
                                    </Typography.Text>
                                    {tokenIndexes.length > 1 ? (
                                        <Select
                                            size="small"
                                            value={tierIndex}
                                            className="min-w-[160px]"
                                            options={tokenIndexes.map((idx) => ({
                                                value: idx,
                                                label: tiers[idx]?.name || `价格档 ${idx + 1}`,
                                            }))}
                                            onChange={setSelectedTierIndex}
                                        />
                                    ) : (
                                        <Typography.Text strong className="text-xs">
                                            {currentTier?.name || `价格档 ${tierIndex + 1}`}
                                        </Typography.Text>
                                    )}
                                </Flex>
                                <Flex align="center" gap={8}>
                                    <span className="text-sm">启用扩展</span>
                                    <Form.Item name={["tiers", tierIndex, "tokenPriceRulesEnabled"]} valuePropName="checked" className="!mb-0">
                                        <Switch />
                                    </Form.Item>
                                </Flex>
                            </Flex>
                            {rulesEnabled ? (
                                <Alert
                                    type={activeRuleIndex >= 0 ? "success" : "info"}
                                    showIcon
                                    title={
                                        activeRuleIndex >= 0
                                            ? `按当前北京时间（Asia/Shanghai），当前时段命中第 ${activeRuleIndex + 1} 条规则`
                                            : "按当前北京时间（Asia/Shanghai），当前时段未命中任何分时规则，将使用基础 Token 单价"
                                    }
                                />
                            ) : null}
                            <Form.List name={["tiers", tierIndex, "tokenPriceRules"]}>
                                {(fields, { add, remove }) => (
                                    <Flex vertical gap={8}>
                                        {fields.map((field) => (
                                            <div key={field.key} className="rounded border border-neutral-200 p-3 dark:border-white/10">
                                                <Flex justify="space-between" className="mb-2">
                                                    <Typography.Text>规则 {field.name + 1}</Typography.Text>
                                                    <Button type="text" danger onClick={() => remove(field.name)}>
                                                        删除
                                                    </Button>
                                                </Flex>
                                                <Form.Item name={[field.name, "enabled"]} valuePropName="checked" label="参与计费" className="!mb-2">
                                                    <Switch />
                                                </Form.Item>
                                                <Form.Item name={[field.name, "weekdays"]} label="星期" rules={[{ required: true, type: "array", min: 1, message: "至少选择一天" }]}>
                                                    <Checkbox.Group options={weekdayOptions} />
                                                </Form.Item>
                                                <Flex gap={8} wrap="wrap">
                                                    <Form.Item
                                                        name={[field.name, "start"]}
                                                        label="开始（HH:MM）"
                                                        rules={[
                                                            { required: true, message: "请输入开始时间" },
                                                            {
                                                                validator: async (_, value) => {
                                                                    if (!value) return;
                                                                    if (parseTokenPriceClock(String(value), false) === null) {
                                                                        throw new Error("格式须为 HH:MM（00:00–23:59）");
                                                                    }
                                                                },
                                                            },
                                                        ]}
                                                    >
                                                        <Input placeholder="09:00" className="w-24" />
                                                    </Form.Item>
                                                    <Form.Item
                                                        name={[field.name, "end"]}
                                                        label="结束（HH:MM）"
                                                        dependencies={[["tiers", tierIndex, "tokenPriceRules", field.name, "start"]]}
                                                        rules={[
                                                            { required: true, message: "请输入结束时间" },
                                                            {
                                                                validator: async (_, value) => {
                                                                    if (!value) return;
                                                                    const end = parseTokenPriceClock(String(value), true);
                                                                    if (end === null) throw new Error("格式须为 HH:MM（00:01–24:00）");
                                                                    const startRaw = form.getFieldValue(["tiers", tierIndex, "tokenPriceRules", field.name, "start"]);
                                                                    const start = parseTokenPriceClock(String(startRaw || ""), false);
                                                                    if (start !== null && end <= start) {
                                                                        throw new Error("结束时间须晚于开始时间（不可跨零点）");
                                                                    }
                                                                },
                                                            },
                                                        ]}
                                                    >
                                                        <Input placeholder="18:00" className="w-24" />
                                                    </Form.Item>
                                                    <Form.Item
                                                        name={[field.name, "minInputTokens"]}
                                                        label="最小输入 Token（≥）"
                                                        rules={[
                                                            {
                                                                validator: async (_, value) => {
                                                                    if (value == null || value === "") return;
                                                                    const min = Number(value);
                                                                    if (!Number.isFinite(min) || min < 0) throw new Error("最小输入 Token 不能小于 0");
                                                                },
                                                            },
                                                        ]}
                                                    >
                                                        <InputNumber min={0} precision={0} className="w-full min-w-[120px]" />
                                                    </Form.Item>
                                                    <Form.Item
                                                        name={[field.name, "maxInputTokens"]}
                                                        label="最大输入 Token（<，0=不限）"
                                                        dependencies={[["tiers", tierIndex, "tokenPriceRules", field.name, "minInputTokens"]]}
                                                        rules={[
                                                            {
                                                                validator: async (_, value) => {
                                                                    if (value == null || value === "") return;
                                                                    const max = Number(value);
                                                                    if (!Number.isFinite(max) || max < 0) throw new Error("最大输入 Token 不能小于 0");
                                                                    const min = Number(form.getFieldValue(["tiers", tierIndex, "tokenPriceRules", field.name, "minInputTokens"]) || 0);
                                                                    if (max > 0 && max <= min) throw new Error("最大输入 Token 须大于最小输入 Token（0 表示不限）");
                                                                },
                                                            },
                                                        ]}
                                                    >
                                                        <InputNumber min={0} precision={0} className="w-full min-w-[120px]" />
                                                    </Form.Item>
                                                </Flex>
                                                <Flex gap={8} wrap="wrap">
                                                    <Form.Item name={[field.name, "inputTokenPrice"]} label={`输入价（${unit}/百万）`}>
                                                        <InputNumber min={0} step={0.000001} className="w-full min-w-[120px]" />
                                                    </Form.Item>
                                                    <Form.Item name={[field.name, "outputTokenPrice"]} label={`输出价（${unit}/百万）`}>
                                                        <InputNumber min={0} step={0.000001} className="w-full min-w-[120px]" />
                                                    </Form.Item>
                                                    <Form.Item name={[field.name, "cachedTokenPrice"]} label={`缓存读价（${unit}/百万）`}>
                                                        <InputNumber min={0} step={0.000001} className="w-full min-w-[120px]" />
                                                    </Form.Item>
                                                    <Form.Item name={[field.name, "cacheWriteTokenPrice"]} label={`缓存写价（${unit}/百万）`}>
                                                        <InputNumber min={0} step={0.000001} className="w-full min-w-[120px]" />
                                                    </Form.Item>
                                                </Flex>
                                            </div>
                                        ))}
                                        <Button type="dashed" disabled={fields.length >= 48} onClick={() => add(defaultTokenRule())}>
                                            添加规则
                                        </Button>
                                        <Typography.Text type="secondary" className="text-xs">
                                            最多 48 条分时规则；同一条规则内开始时间须早于结束时间（不可跨零点），时间按北京时间（Asia/Shanghai）生效。
                                        </Typography.Text>
                                    </Flex>
                                )}
                            </Form.List>
                        </Flex>
                    ),
                },
            ]}
        />
    );
}

function defaultTokenRule() {
    return {
        enabled: true,
        weekdays: [1, 2, 3, 4, 5],
        start: "00:00",
        end: "24:00",
        minInputTokens: 0,
        maxInputTokens: 0,
        inputTokenPrice: 0,
        outputTokenPrice: 0,
        cachedTokenPrice: 0,
        cacheWriteTokenPrice: 0,
    };
}
