import { CircleHelp, Pencil, Settings } from "lucide-react";
import { Button, Card, Col, Collapse, Divider, Flex, Form, Input, InputNumber, Row, Select, Space, Switch, Tag, Tooltip, Typography } from "antd";
import { useMemo, useState } from "react";

import { AdminSectionTitle } from "@/features/admin/components/admin-settings/admin-section-title";
import { emptySmsAuth } from "@/features/admin/components/admin-settings/sms-auth-defaults";
import type { AdminSmsAuthSetting, AdminSmsVendorSetting } from "@/features/admin";

import { SmsVendorEditModal } from "./sms-vendor-edit-modal";
import { SmsVendorFieldRegistry } from "./sms-vendor-field-registry";
import type { AdminSmsSettingsFormValues } from "./sms-settings-types";
import { DEFAULT_TENCENT_SMS_REGION, SMS_VENDOR_HINTS, SMS_VENDOR_LABELS, isSmsVendorConfigured, type SmsVendorKey } from "./sms-vendor-types";

type SmsSettingsSectionProps = {
    /** 嵌在「登录与注册」分组内时去掉外层 Card。 */
    embedded?: boolean;
    /** 厂商弹窗或「设为当前」后通知父级立即保存。 */
    onRequestSave?: () => void;
};

export function SmsSettingsSection({ embedded = false, onRequestSave }: SmsSettingsSectionProps) {
    const form = Form.useFormInstance<AdminSmsSettingsFormValues>();
    const smsEnabled = Form.useWatch("enabled", form) === true;
    const smsAuth = (Form.useWatch("sms", form) as AdminSmsAuthSetting | undefined) || emptySmsAuth();
    const provider = (smsAuth.provider as SmsVendorKey | undefined) || "aliyun";
    const [editingVendor, setEditingVendor] = useState<SmsVendorKey | null>(null);

    const vendors = useMemo(
        () =>
            (["aliyun", "tencent"] as const).map((key) => ({
                key,
                vendor: smsAuth[key],
                configured: isSmsVendorConfigured(smsAuth[key], key),
                active: provider === key,
            })),
        [provider, smsAuth],
    );

    const setActiveProvider = (key: SmsVendorKey) => {
        const current = (form.getFieldValue("sms") as AdminSmsAuthSetting) || emptySmsAuth();
        form.setFieldValue("sms", { ...current, provider: key });
        onRequestSave?.();
    };

    const saveVendor = (key: SmsVendorKey, values: AdminSmsVendorSetting) => {
        const region = key === "tencent" ? values.region?.trim() || DEFAULT_TENCENT_SMS_REGION : values.region?.trim() || "";
        form.setFieldValue(["sms", key], { ...values, region });
        setEditingVendor(null);
        onRequestSave?.();
    };

    const body = (
        <>
            <SmsVendorFieldRegistry />

            <Form.Item name={["sms", "provider"]} hidden>
                <Input />
            </Form.Item>

            {!embedded ? (
                <>
                    <AdminSectionTitle tooltip="关闭后前端隐藏短信入口，仅账号密码可登录">功能开关</AdminSectionTitle>
                    <Form.Item name="enabled" valuePropName="checked" className="!mb-0">
                        <Switch checkedChildren="已开启" unCheckedChildren="已关闭" />
                    </Form.Item>
                    <Divider className="!my-5" />
                </>
            ) : null}

            <AdminSectionTitle tooltip="验证码写入 Redis 的有效期、同号码同场景冷却时间与全站日发送上限。">发送策略</AdminSectionTitle>
            <Row gutter={[16, 8]}>
                <Col xs={24} sm={8}>
                    <Form.Item name={["sms", "codeTtlSeconds"]} label="验证码有效期" extra="秒">
                        <InputNumber min={60} className="!w-full" disabled={!smsEnabled} />
                    </Form.Item>
                </Col>
                <Col xs={24} sm={8}>
                    <Form.Item name={["sms", "sendIntervalSeconds"]} label="重发冷却" extra="秒 · 按场景隔离">
                        <InputNumber min={30} className="!w-full" disabled={!smsEnabled} />
                    </Form.Item>
                </Col>
                <Col xs={24} sm={8}>
                    <Form.Item name={["sms", "globalDailyLimit"]} label="全站日上限" extra="条">
                        <InputNumber min={1} className="!w-full" disabled={!smsEnabled} />
                    </Form.Item>
                </Col>
            </Row>

            <Divider className="!my-5" />

            <AdminSectionTitle
                tooltip="两家厂商配置可并存，仅「当前使用」的一家参与发送。弹窗确定或切换厂商后会自动写入服务端。"
                extra={
                    smsEnabled ? null : (
                        <Typography.Text type="warning" className="text-xs">
                            请先开启短信登录
                        </Typography.Text>
                    )
                }
            >
                短信厂商
            </AdminSectionTitle>
            <Row gutter={[16, 16]}>
                {vendors.map(({ key, vendor, configured, active }) => (
                    <Col xs={24} md={12} key={key}>
                        <Card
                            size="small"
                            className={active ? "border-blue-400 dark:border-blue-500" : undefined}
                            styles={{ body: { padding: "14px 16px" } }}
                        >
                            <Flex vertical gap={10}>
                                <Flex align="center" justify="space-between" gap={8}>
                                    <Flex vertical gap={2}>
                                        <Typography.Text strong>{SMS_VENDOR_LABELS[key]}</Typography.Text>
                                        <Typography.Text type="secondary" className="text-xs">
                                            {SMS_VENDOR_HINTS[key]}
                                        </Typography.Text>
                                    </Flex>
                                    <Space size={4} wrap>
                                        {active ? <Tag color="blue">当前使用</Tag> : null}
                                        <Tag color={configured ? "success" : "default"}>{configured ? "已配置" : "未配置"}</Tag>
                                    </Space>
                                </Flex>
                                <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-sm">
                                    <dt className="text-zinc-500">签名</dt>
                                    <dd className="m-0 truncate">{vendor?.signName?.trim() || "—"}</dd>
                                    <dt className="text-zinc-500">AccessKey</dt>
                                    <dd className="m-0 truncate">
                                        {vendor?.accessKeyId?.trim()
                                            ? vendor.hasAccessKeySecret === false && !vendor.accessKeySecret?.trim()
                                                ? "已填 ID（未配密钥）"
                                                : "已填写"
                                            : "—"}
                                    </dd>
                                    {key === "tencent" ? (
                                        <>
                                            <dt className="text-zinc-500">地域</dt>
                                            <dd className="m-0 truncate">{vendor?.region?.trim() || DEFAULT_TENCENT_SMS_REGION}</dd>
                                        </>
                                    ) : null}
                                </dl>
                                <Flex gap={8} wrap>
                                    <Button size="small" icon={<Pencil size={14} />} onClick={() => setEditingVendor(key)} disabled={!smsEnabled}>
                                        编辑凭据
                                    </Button>
                                    {!active ? (
                                        <Button size="small" type="primary" ghost disabled={!smsEnabled} onClick={() => setActiveProvider(key)}>
                                            设为当前
                                        </Button>
                                    ) : null}
                                </Flex>
                            </Flex>
                        </Card>
                    </Col>
                ))}
            </Row>

            <Divider className="!my-5" />

            <Collapse
                bordered={false}
                defaultActiveKey={smsEnabled ? ["risk"] : []}
                items={[
                    {
                        key: "risk",
                        label: (
                            <Flex align="center" gap={8}>
                                <Typography.Text strong className="text-[15px]">
                                    限流与黑名单
                                </Typography.Text>
                                <Tooltip title="按手机号、IP 限制发送频率；黑名单内的号码或 IP 将拒绝发码。">
                                    <CircleHelp size={14} className="cursor-help text-zinc-400 hover:text-zinc-600" onClick={(event) => event.stopPropagation()} />
                                </Tooltip>
                            </Flex>
                        ),
                        children: (
                            <Flex vertical gap={4}>
                                <Row gutter={[16, 8]}>
                                    <Col xs={12} sm={6}>
                                        <Form.Item name={["sms", "phoneHourlyLimit"]} label="手机号 / 小时">
                                            <InputNumber min={1} className="!w-full" disabled={!smsEnabled} />
                                        </Form.Item>
                                    </Col>
                                    <Col xs={12} sm={6}>
                                        <Form.Item name={["sms", "phoneDailyLimit"]} label="手机号 / 日">
                                            <InputNumber min={1} className="!w-full" disabled={!smsEnabled} />
                                        </Form.Item>
                                    </Col>
                                    <Col xs={12} sm={6}>
                                        <Form.Item name={["sms", "ipHourlyLimit"]} label="IP / 小时">
                                            <InputNumber min={1} className="!w-full" disabled={!smsEnabled} />
                                        </Form.Item>
                                    </Col>
                                    <Col xs={12} sm={6}>
                                        <Form.Item name={["sms", "ipDailyLimit"]} label="IP / 日">
                                            <InputNumber min={1} className="!w-full" disabled={!smsEnabled} />
                                        </Form.Item>
                                    </Col>
                                </Row>
                                <Row gutter={16}>
                                    <Col xs={24} md={12}>
                                        <Form.Item name={["sms", "phoneBlacklist"]} label="手机号黑名单">
                                            <Select mode="tags" open={false} placeholder="输入后回车添加" disabled={!smsEnabled} />
                                        </Form.Item>
                                    </Col>
                                    <Col xs={24} md={12}>
                                        <Form.Item name={["sms", "ipBlacklist"]} label="IP 黑名单">
                                            <Select mode="tags" open={false} placeholder="输入后回车添加" disabled={!smsEnabled} />
                                        </Form.Item>
                                    </Col>
                                </Row>
                            </Flex>
                        ),
                    },
                ]}
            />

            <SmsVendorEditModal
                open={editingVendor !== null}
                vendor={editingVendor || "aliyun"}
                initialValues={editingVendor ? smsAuth[editingVendor] : emptySmsAuth().aliyun}
                onCancel={() => setEditingVendor(null)}
                onSave={saveVendor}
            />
        </>
    );

    if (embedded) {
        return <div className="aas-sms-body">{body}</div>;
    }

    return (
        <Card
            size="small"
            title={
                <Flex align="center" gap={8}>
                    <Settings size={14} />
                    <span>短信登录</span>
                </Flex>
            }
        >
            {body}
        </Card>
    );
}