import { Button, Flex, Form, Input, InputNumber, Typography } from "antd";
import type { FormInstance } from "antd";
import type { PolicyForm } from "./credit-operations-helpers";

/** 算力策略表单：含正数赠送二次确认，保存逻辑由页面回调注入。 */
export function CreditPolicyForm({ form, onSubmit }: { form: FormInstance<PolicyForm>; onSubmit: (values: PolicyForm) => void }) {
    return (
                <Form
                    form={form}
                    layout="vertical"
                    initialValues={{ signupBonus: 0, checkinBonus: 0, defaultMultiplier: 1, overrides: [] }}
                    onFinish={onSubmit}
                >
                    <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
                        <Form.Item name="signupBonus" label="注册赠送算力" rules={[{ required: true, type: "number", min: 0, max: 1_000_000 }]}>
                            <InputNumber className="w-full" min={0} max={1_000_000} precision={6} />
                        </Form.Item>
                        <Form.Item name="checkinBonus" label="每日签到算力" rules={[{ required: true, type: "number", min: 0, max: 100_000 }]}>
                            <InputNumber className="w-full" min={0} max={100_000} precision={6} />
                        </Form.Item>
                        <Form.Item name="defaultMultiplier" label="默认计费倍率" rules={[{ required: true, type: "number", min: 0.0001, max: 100 }]}>
                            <InputNumber className="w-full" min={0.0001} max={100} precision={4} />
                        </Form.Item>
                    </div>
                    <Form.List name="overrides">
                        {(fields, { add, remove }) => (
                            <div className="space-y-2">
                                <Flex justify="space-between" align="center">
                                    <Typography.Text strong>模型独立倍率</Typography.Text>
                                    <Button onClick={() => add({ modelKey: "", multiplier: 1 })}>添加模型</Button>
                                </Flex>
                                {fields.length > 0 ? (
                                    <div className="grid grid-cols-[minmax(0,1fr)_160px_72px] gap-2 text-xs text-neutral-500 dark:text-neutral-400">
                                        <span>模型</span>
                                        <span>倍率</span>
                                        <span className="text-center">操作</span>
                                    </div>
                                ) : (
                                    <Typography.Text type="secondary">暂无模型独立倍率，所有模型使用默认倍率。</Typography.Text>
                                )}
                                {fields.map((field, index) => (
                                    <div key={field.key} className="grid grid-cols-[minmax(0,1fr)_160px_72px] items-start gap-2">
                                        <Form.Item name={[field.name, "modelKey"]} rules={[{ required: true, whitespace: true, message: "请填写模型" }]}>
                                            <Input aria-label={`第 ${index + 1} 行模型`} placeholder="model key" />
                                        </Form.Item>
                                        <Form.Item name={[field.name, "multiplier"]} rules={[{ required: true, type: "number", min: 0.0001, max: 100 }]}>
                                            <InputNumber className="w-full" min={0.0001} max={100} precision={4} />
                                        </Form.Item>
                                        <Button className="w-full" onClick={() => remove(field.name)}>删除</Button>
                                    </div>
                                ))}
                            </div>
                        )}
                    </Form.List>
                </Form>
    );
}
