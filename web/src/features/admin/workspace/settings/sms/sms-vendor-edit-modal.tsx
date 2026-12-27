import { CircleHelp } from "lucide-react";
import { Col, Form, Input, Modal, Row, Tooltip, Typography } from "antd";
import { useEffect } from "react";

import type { AdminSmsVendorSetting } from "@/features/admin";

import { DEFAULT_TENCENT_SMS_REGION, SMS_VENDOR_LABELS, type SmsVendorKey } from "./sms-vendor-types";

type SmsVendorEditModalProps = {
    open: boolean;
    vendor: SmsVendorKey;
    initialValues: AdminSmsVendorSetting;
    onCancel: () => void;
    onSave: (vendor: SmsVendorKey, values: AdminSmsVendorSetting) => void;
};

export function SmsVendorEditModal({ open, vendor, initialValues, onCancel, onSave }: SmsVendorEditModalProps) {
    const [form] = Form.useForm<AdminSmsVendorSetting>();

    useEffect(() => {
        if (!open) return;
        form.setFieldsValue({
            ...initialValues,
            region: vendor === "tencent" ? initialValues.region?.trim() || DEFAULT_TENCENT_SMS_REGION : initialValues.region?.trim() || "",
        });
    }, [form, initialValues, open, vendor]);

    const submit = async () => {
        const values = await form.validateFields();
        const region = vendor === "tencent" ? values.region?.trim() || DEFAULT_TENCENT_SMS_REGION : values.region?.trim() || "";
        const hasAccessKeySecret = values.accessKeySecret?.trim() ? true : initialValues.hasAccessKeySecret;
        onSave(vendor, {
            ...initialValues,
            ...values,
            region,
            ...(typeof hasAccessKeySecret === "boolean" ? { hasAccessKeySecret } : {}),
        });
    };

    const secretPlaceholder =
        initialValues.hasAccessKeySecret === false && !initialValues.accessKeySecret?.trim()
            ? "请输入 AccessKey Secret"
            : "留空则沿用已保存的密钥";

    return (
        <Modal
            title={
                <span className="inline-flex items-center gap-2">
                    配置{SMS_VENDOR_LABELS[vendor]}短信
                    <Tooltip title="修改后需点击页面右上角「保存短信设置」才会生效；密钥留空表示不修改已保存值。">
                        <CircleHelp size={14} className="cursor-help font-normal text-zinc-400" />
                    </Tooltip>
                </span>
            }
            open={open}
            onCancel={onCancel}
            onOk={() => void submit()}
            destroyOnHidden
            width={560}
            okText="确定"
        >
            <Form form={form} layout="vertical" className="mt-2">
                <Typography.Text strong className="mb-2 block text-sm">
                    接入凭据
                </Typography.Text>
                <Form.Item name="accessKeyId" label="AccessKey ID" rules={[{ required: true, message: "请输入 AccessKey ID" }]}>
                    <Input placeholder="AccessKey / SecretId" />
                </Form.Item>
                <Form.Item name="accessKeySecret" label="AccessKey Secret">
                    <Input.Password placeholder={secretPlaceholder} />
                </Form.Item>
                {vendor === "tencent" ? (
                    <>
                        <Form.Item name="sdkAppId" label="SDK App ID" rules={[{ required: true, message: "请输入 SDK App ID" }]}>
                            <Input />
                        </Form.Item>
                        <Form.Item
                            name="region"
                            label="地域（Region）"
                            extra="腾讯云短信服务地域，默认 ap-guangzhou（如 ap-beijing、ap-nanjing）"
                            rules={[{ required: true, message: "请输入腾讯云地域" }]}
                        >
                            <Input placeholder={DEFAULT_TENCENT_SMS_REGION} />
                        </Form.Item>
                    </>
                ) : null}
                <Form.Item name="signName" label="短信签名" rules={[{ required: true, message: "请输入签名" }]}>
                    <Input />
                </Form.Item>
                <Typography.Text strong className="mb-2 mt-2 block text-sm">
                    场景模板 ID
                </Typography.Text>
                <Row gutter={12}>
                    <Col span={12}>
                        <Form.Item name={["templates", "login"]} label="登录">
                            <Input />
                        </Form.Item>
                    </Col>
                    <Col span={12}>
                        <Form.Item name={["templates", "register"]} label="注册">
                            <Input />
                        </Form.Item>
                    </Col>
                    <Col span={12}>
                        <Form.Item name={["templates", "resetPassword"]} label="找回密码">
                            <Input />
                        </Form.Item>
                    </Col>
                    <Col span={12}>
                        <Form.Item name={["templates", "bind"]} label="换绑手机">
                            <Input />
                        </Form.Item>
                    </Col>
                </Row>
            </Form>
        </Modal>
    );
}