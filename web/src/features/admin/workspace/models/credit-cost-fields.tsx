import { Button, Flex, Form, InputNumber, Switch, Typography, type FormInstance } from "antd";

import type { EditorForm, TierForm } from "@/features/admin/types/admin-model-editor";

export function CreditCostFields({
    fieldIndex,
    form,
    billingMode,
    isVideo,
    referenceVideoBilling,
}: {
    fieldIndex: number;
    form: FormInstance<EditorForm>;
    billingMode: string;
    isVideo: boolean;
    referenceVideoBilling: boolean;
}) {
    const configured = Form.useWatch(["tiers", fieldIndex, "costConfigured"], form) === true;
    const referenceVideoCost = isVideo && referenceVideoBilling && (billingMode === "per_second" || billingMode === "token");
    const tokenGrid = billingMode === "token" && !isVideo;

    const unitFields: Array<{ name: keyof TierForm; label: string }> =
        billingMode === "token"
            ? isVideo
                ? [
                      { name: "costOutputTokenPrice", label: "积分 / 百万视频 Token" },
                      ...(referenceVideoCost ? [{ name: "costReferenceVideoOutputTokenPrice" as const, label: "带参考视频 积分 / 百万视频 Token" }] : []),
                  ]
                : [
                      { name: "costInputTokenPrice", label: "输入 / 百万 Token" },
                      { name: "costOutputTokenPrice", label: "输出 / 百万 Token" },
                      { name: "costCachedTokenPrice", label: "缓存命中 / 百万 Token" },
                      { name: "costCacheWriteTokenPrice", label: "缓存写入 / 百万 Token" },
                  ]
            : [
                  { name: "costUnitPrice", label: billingMode === "per_second" ? "积分 / 秒" : "积分 / 次" },
                  ...(referenceVideoCost ? [{ name: "costReferenceVideoUnitPrice" as const, label: "带参考视频 积分 / 秒" }] : []),
              ];

    return (
        <section className="mt-3 rounded border border-dashed border-neutral-300 p-3 dark:border-white/15">
            <Flex justify="space-between" align="center" gap={12} wrap="wrap" className="mb-2">
                <div>
                    <Flex align="center" gap={8}>
                        <Typography.Text strong>积分成本</Typography.Text>
                        <Typography.Text type="secondary" className="rounded bg-neutral-100 px-1.5 py-0.5 text-xs dark:bg-white/10">
                            仅管理员可见
                        </Typography.Text>
                    </Flex>
                    <Typography.Paragraph type="secondary" className="!mb-0 text-xs">
                        {referenceVideoCost ? "按当前计费方式填写成本；挂参考视频的请求使用带参考视频成本价。" : "按当前计费方式填写成本，不影响用户售价。"}
                    </Typography.Paragraph>
                </div>
                <Form.Item name={[fieldIndex, "costConfigured"]} valuePropName="checked" className="!mb-0">
                    <Switch aria-label="配置积分成本价" />
                </Form.Item>
            </Flex>
            {configured && billingMode === "image_usage" ? (
                <>
                    <Form.Item name={[fieldIndex, "costImageInputPrice"]} label="图片输入成本" className="min-w-[140px]">
                        <InputNumber min={0} step={0.000001} className="w-full" />
                    </Form.Item>
                    <Form.List name={[fieldIndex, "costImageOutputTiers"]}>
                        {(fields, { add, remove }) => (
                            <div className="space-y-2">
                                <Flex justify="space-between" align="center">
                                    <Typography.Text type="secondary" className="text-xs">
                                        输出像素成本档
                                    </Typography.Text>
                                    <Button type="link" size="small" onClick={() => add({ maxPixels: 1024 * 1024, unitPrice: 0 })}>
                                        添加档位
                                    </Button>
                                </Flex>
                                {fields.map((tierField) => (
                                    <Flex key={tierField.key} gap={8} wrap="wrap" align="end">
                                        <Form.Item name={[tierField.name, "maxPixels"]} label="像素上限" className="min-w-[140px] mb-0">
                                            <InputNumber min={0} step={1} className="w-full" />
                                        </Form.Item>
                                        <Form.Item name={[tierField.name, "unitPrice"]} label="输出成本" className="min-w-[140px] mb-0">
                                            <InputNumber min={0} step={0.000001} className="w-full" />
                                        </Form.Item>
                                        <Button danger type="text" disabled={fields.length <= 1} onClick={() => remove(tierField.name)}>
                                            删除
                                        </Button>
                                    </Flex>
                                ))}
                            </div>
                        )}
                    </Form.List>
                </>
            ) : configured ? (
                <div className={tokenGrid ? "grid grid-cols-1 gap-2 sm:grid-cols-2" : "grid gap-2"}>
                    {unitFields.map((item) => (
                        <Form.Item key={String(item.name)} name={[fieldIndex, item.name]} label={item.label} rules={[{ required: true, message: "请输入积分成本价" }]} className="!mb-0">
                            <InputNumber min={0} step={0.000001} className="w-full" />
                        </Form.Item>
                    ))}
                </div>
            ) : null}
        </section>
    );
}