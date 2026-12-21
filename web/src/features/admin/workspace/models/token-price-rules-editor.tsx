"use client";

import { Button, Checkbox, Collapse, Flex, Form, Input, InputNumber, Switch, Typography, type FormInstance } from "antd";

import type { EditorForm } from "@/shared/types/admin-model-editor";

const weekdayOptions = [
    { label: "一", value: 1 },
    { label: "二", value: 2 },
    { label: "三", value: 3 },
    { label: "四", value: 4 },
    { label: "五", value: 5 },
    { label: "六", value: 6 },
    { label: "日", value: 7 },
];

export function TokenPriceRulesEditor({ form, capability }: { form: FormInstance<EditorForm>; capability: string }) {
    const tiers = Form.useWatch("tiers", form) || [];
    if (capability !== "text") return null;
    const tokenIndexes = tiers.map((tier, index) => (tier?.billingMode === "token" ? index : -1)).filter((index) => index >= 0);
    if (!tokenIndexes.length) return null;
    const tierIndex = tokenIndexes[0];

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
                                <Typography.Paragraph type="secondary" className="!mb-0 text-xs">
                                    规则挂在 Token 价格档「{tiers[tierIndex]?.name || "默认"}」上；未命中时使用基础 Token 单价。
                                </Typography.Paragraph>
                                <Flex align="center" gap={8}>
                                    <span className="text-sm">启用扩展</span>
                                    <Form.Item name={["tiers", tierIndex, "tokenPriceRulesEnabled"]} valuePropName="checked" className="!mb-0">
                                        <Switch />
                                    </Form.Item>
                                </Flex>
                            </Flex>
                            <Form.List name={["tiers", tierIndex, "tokenPriceRules"]}>
                                {(fields, { add, remove }) => (
                                    <Flex vertical gap={8}>
                                        {fields.map((field) => (
                                            <div key={field.key} className="rounded border border-neutral-200 p-3">
                                                <Flex justify="space-between" className="mb-2">
                                                    <Typography.Text>规则 {field.name + 1}</Typography.Text>
                                                    <Button type="text" danger onClick={() => remove(field.name)}>
                                                        删除
                                                    </Button>
                                                </Flex>
                                                <Form.Item name={[field.name, "enabled"]} valuePropName="checked" label="参与计费" className="!mb-2">
                                                    <Switch />
                                                </Form.Item>
                                                <Form.Item name={[field.name, "weekdays"]} label="星期" rules={[{ required: true, type: "array", min: 1 }]}>
                                                    <Checkbox.Group options={weekdayOptions} />
                                                </Form.Item>
                                                <Flex gap={8} wrap="wrap">
                                                    <Form.Item name={[field.name, "start"]} label="开始" rules={[{ required: true }]}>
                                                        <Input placeholder="09:00" className="w-24" />
                                                    </Form.Item>
                                                    <Form.Item name={[field.name, "end"]} label="结束" rules={[{ required: true }]}>
                                                        <Input placeholder="18:00" className="w-24" />
                                                    </Form.Item>
                                                    <Form.Item name={[field.name, "minInputTokens"]} label="最小输入 Token">
                                                        <InputNumber min={0} className="w-full min-w-[120px]" />
                                                    </Form.Item>
                                                    <Form.Item name={[field.name, "maxInputTokens"]} label="最大输入 Token（0=不限）">
                                                        <InputNumber min={0} className="w-full min-w-[120px]" />
                                                    </Form.Item>
                                                </Flex>
                                                <Flex gap={8} wrap="wrap">
                                                    <Form.Item name={[field.name, "inputTokenPrice"]} label="输入价">
                                                        <InputNumber min={0} step={0.000001} className="w-full min-w-[120px]" />
                                                    </Form.Item>
                                                    <Form.Item name={[field.name, "outputTokenPrice"]} label="输出价">
                                                        <InputNumber min={0} step={0.000001} className="w-full min-w-[120px]" />
                                                    </Form.Item>
                                                    <Form.Item name={[field.name, "cachedTokenPrice"]} label="缓存读价">
                                                        <InputNumber min={0} step={0.000001} className="w-full min-w-[120px]" />
                                                    </Form.Item>
                                                    <Form.Item name={[field.name, "cacheWriteTokenPrice"]} label="缓存写价">
                                                        <InputNumber min={0} step={0.000001} className="w-full min-w-[120px]" />
                                                    </Form.Item>
                                                </Flex>
                                            </div>
                                        ))}
                                        <Button type="dashed" onClick={() => add(defaultTokenRule())}>
                                            添加规则
                                        </Button>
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