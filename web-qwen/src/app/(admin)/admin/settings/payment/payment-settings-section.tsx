"use client";

import { CopyOutlined, PayCircleOutlined } from "@ant-design/icons";
import { App, Card, Col, Collapse, Divider, Flex, Form, Input, Row, Space, Switch, Tag, Typography } from "antd";

import { AdminSectionTitle } from "@/components/admin-settings/admin-section-title";

function notifyUrlPreview(siteOrigin: string) {
    const origin = siteOrigin?.trim().replace(/\/$/, "");
    if (!origin) return "";
    return `${origin}/api/payment/alipay/notify`;
}

export function PaymentSettingsSection() {
    const { message } = App.useApp();
    const form = Form.useFormInstance();
    const siteOrigin = (Form.useWatch(["private", "payment", "siteOrigin"], form) as string | undefined) || "";
    const alipayEnabled = Form.useWatch(["private", "payment", "alipay", "enabled"], form) === true;
    const sandbox = Form.useWatch(["private", "payment", "alipay", "sandbox"], form) === true;
    const notifyUrl = notifyUrlPreview(siteOrigin);

    const copyNotifyUrl = async () => {
        if (!notifyUrl) return;
        try {
            await navigator.clipboard.writeText(notifyUrl);
            message.success("已复制异步通知地址");
        } catch {
            message.error("复制失败");
        }
    };

    return (
        <Card
            size="small"
            title={
                <Flex align="center" gap={8}>
                    <PayCircleOutlined />
                    <span>算力充值 · 支付宝</span>
                </Flex>
            }
        >
            <Typography.Paragraph type="secondary" className="!mb-5 !text-sm">
                需在支付宝开放平台开通当面付 / 预下单（<code className="text-xs">alipay.trade.precreate</code>
                ）。保存后请重启后端以加载支付路由。
            </Typography.Paragraph>

            <AdminSectionTitle tooltip="关闭后用户无法创建新的充值订单。">功能开关</AdminSectionTitle>
            <Flex align="center" gap={24} wrap>
                <Form.Item name={["private", "payment", "alipay", "enabled"]} label="支付宝充值" valuePropName="checked" className="!mb-0">
                    <Switch checkedChildren="已开启" unCheckedChildren="已关闭" />
                </Form.Item>
                <Form.Item name={["private", "payment", "alipay", "sandbox"]} label="运行环境" valuePropName="checked" className="!mb-0">
                    <Switch checkedChildren="沙箱" unCheckedChildren="正式" disabled={!alipayEnabled} />
                </Form.Item>
                <Space size={8} wrap className="pb-1">
                    <Tag color={alipayEnabled ? "success" : "default"}>{alipayEnabled ? "可被用户下单" : "充值已关闭"}</Tag>
                    {alipayEnabled ? <Tag color={sandbox ? "orange" : "blue"}>{sandbox ? "沙箱环境" : "生产环境"}</Tag> : null}
                </Space>
            </Flex>
            {sandbox && alipayEnabled ? (
                <Typography.Text type="warning" className="mt-2 block text-xs">
                    沙箱模式请使用开放平台沙箱 AppId 与买家账号测试。
                </Typography.Text>
            ) : null}

            <Divider className="!my-5" />

            <AdminSectionTitle tooltip="用户浏览器可访问的 HTTPS 根地址，用于拼出支付回调与回跳链接。">站点与回调</AdminSectionTitle>
            <Row gutter={[16, 8]}>
                <Col xs={24} lg={12}>
                    <Form.Item
                        name={["private", "payment", "siteOrigin"]}
                        label="站点对外 URL"
                        rules={alipayEnabled ? [{ required: true, message: "启用支付宝时请填写站点对外 URL" }] : []}
                        extra="无尾斜杠，例如 https://api.example.com"
                    >
                        <Input placeholder="https://your-domain.com" disabled={!alipayEnabled} />
                    </Form.Item>
                </Col>
                <Col xs={24} lg={12}>
                    <Form.Item
                        name={["private", "payment", "alipay", "returnUrl"]}
                        label="支付完成回跳路径"
                        extra="相对路径，默认 /recharge"
                    >
                        <Input placeholder="/recharge" disabled={!alipayEnabled} />
                    </Form.Item>
                </Col>
                <Col xs={24}>
                    <Form.Item label="异步通知地址" extra="填到支付宝开放平台「应用网关 / 授权回调」；与站点 URL 联动生成">
                        <Input
                            readOnly
                            disabled={!alipayEnabled}
                            value={notifyUrl || ""}
                            placeholder="填写站点 URL 后自动生成"
                            suffix={
                                notifyUrl && alipayEnabled ? (
                                    <CopyOutlined className="cursor-pointer text-stone-400 hover:text-stone-700" onClick={() => void copyNotifyUrl()} />
                                ) : null
                            }
                        />
                    </Form.Item>
                </Col>
            </Row>

            <Divider className="!my-5" />

            <AdminSectionTitle
                tooltip="AppId 与 RSA 密钥来自支付宝开放平台应用详情。"
                extra={
                    !alipayEnabled ? (
                        <Typography.Text type="secondary" className="text-xs">
                            请先开启支付宝充值
                        </Typography.Text>
                    ) : null
                }
            >
                应用与密钥
            </AdminSectionTitle>

            <div className={alipayEnabled ? undefined : "pointer-events-none opacity-50"}>
                <Row gutter={[16, 0]}>
                    <Col xs={24} md={12}>
                        <Form.Item
                            name={["private", "payment", "alipay", "appId"]}
                            label="App ID"
                            rules={alipayEnabled ? [{ required: true, message: "请填写 App ID" }] : []}
                        >
                            <Input placeholder="2021xxxxxxxx" disabled={!alipayEnabled} />
                        </Form.Item>
                    </Col>
                </Row>

                <Collapse
                    bordered={false}
                    defaultActiveKey={alipayEnabled ? ["keys"] : []}
                    className="!bg-stone-50 dark:!bg-white/5"
                    items={[
                        {
                            key: "keys",
                            label: (
                                <Typography.Text strong className="text-sm">
                                    RSA 密钥
                                </Typography.Text>
                            ),
                            children: (
                                <Flex vertical gap={0}>
                                    <Form.Item
                                        name={["private", "payment", "alipay", "privateKey"]}
                                        label="应用私钥"
                                        extra="留空表示不修改已保存的私钥"
                                        className="!mb-4"
                                    >
                                        <Input.TextArea rows={4} placeholder="-----BEGIN RSA PRIVATE KEY-----" disabled={!alipayEnabled} />
                                    </Form.Item>
                                    <Form.Item
                                        name={["private", "payment", "alipay", "alipayPublicKey"]}
                                        label="支付宝公钥"
                                        rules={alipayEnabled ? [{ required: true, message: "请填写支付宝公钥" }] : []}
                                        className="!mb-0"
                                    >
                                        <Input.TextArea rows={4} placeholder="MIGfMA0GCSq..." disabled={!alipayEnabled} />
                                    </Form.Item>
                                </Flex>
                            ),
                        },
                    ]}
                />
            </div>
        </Card>
    );
}