import { Form, Input } from "antd";

import type { SmsVendorKey } from "./sms-vendor-types";

const VENDOR_KEYS: SmsVendorKey[] = ["aliyun", "tencent"];
const TEMPLATE_SCENES = ["login", "register", "resetPassword", "bind"] as const;

/** 无渲染透传字段桥接组件，保留 boolean | undefined 类型避免被 Input 强转字符串。 */
function PassThroughField(_props: { value?: boolean; onChange?: (value: boolean | undefined) => void }) {
    return null;
}

/**
 * 在短信独占 Form 中注册厂商字段，保证弹窗 setFieldValue 与提交收集走同一条数据流。
 */
export function SmsVendorFieldRegistry() {
    return (
        <div className="hidden" aria-hidden>
            {VENDOR_KEYS.map((vendor) => {
                const base = ["sms", vendor] as const;
                return (
                    <div key={vendor}>
                        <Form.Item name={[...base, "accessKeyId"]} preserve>
                            <Input />
                        </Form.Item>
                        <Form.Item name={[...base, "accessKeySecret"]} preserve>
                            <Input />
                        </Form.Item>
                        <Form.Item name={[...base, "hasAccessKeySecret"]} preserve>
                            <PassThroughField />
                        </Form.Item>
                        <Form.Item name={[...base, "signName"]} preserve>
                            <Input />
                        </Form.Item>
                        <Form.Item name={[...base, "sdkAppId"]} preserve>
                            <Input />
                        </Form.Item>
                        <Form.Item name={[...base, "region"]} preserve>
                            <Input />
                        </Form.Item>
                        {TEMPLATE_SCENES.map((scene) => (
                            <Form.Item key={scene} name={[...base, "templates", scene]} preserve>
                                <Input />
                            </Form.Item>
                        ))}
                    </div>
                );
            })}
        </div>
    );
}