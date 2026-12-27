import { CircleHelp, Tag, Trash2 } from "lucide-react";
import { Button, Card, Checkbox, Col, Flex, Form, Input, Row, Select, Switch, Tooltip, Typography, type FormInstance, type FormListFieldData } from "antd";
import { formatStorageBytes } from "@/shared/lib/storage-format";
import { BRAND_SLUG } from "@/shared/constant/brand";
import { inferProviderVendor, storageVendorLabel } from "@/features/admin/lib/storage-vendor";
import { accessKeyIdLabel, accessKeySecretLabel, S3_PRESET_HINTS, S3_PRESET_OPTIONS, VOLCENGINE_TOS_REGION_HINT, type S3Preset } from "@/features/admin/lib/storage-vendor-fields";
import type { AdminPrivateStorageSettings, AdminStorageProvider } from "@/features/admin";

type StorageProviderCardProps = {
    field: FormListFieldData;
    provider: AdminStorageProvider;
    form: FormInstance<AdminPrivateStorageSettings>;
    measuring: boolean;
    onMeasure: () => void;
    testing?: boolean;
    onTest?: () => void;
    connectionOk?: boolean;
    connectionMessage?: string;
    onFieldChange?: () => void;
    onRemove?: () => void;
    hideRemove?: boolean;
};

function FieldLabel({ title, tip }: { title: string; tip?: string }) {
    if (!tip) return title;
    return (
        <Flex align="center" gap={6}>
            <span>{title}</span>
            <Tooltip title={tip}>
                <CircleHelp size={14} className="cursor-help font-normal text-zinc-400" aria-label={`${title}说明`} />
            </Tooltip>
        </Flex>
    );
}

export function StorageProviderCard({
    field,
    provider,
    form,
    measuring,
    onMeasure,
    testing,
    onTest,
    connectionOk,
    connectionMessage,
    onFieldChange,
    onRemove,
    hideRemove,
}: StorageProviderCardProps) {
    const vendor = inferProviderVendor(provider) || "s3";
    const cardTitle = storageVendorLabel(vendor);
    const item = (key: keyof AdminStorageProvider): (string | number)[] => ["providers", field.name, key];
    const s3Preset = ((Form.useWatch(item("s3Preset"), form) as S3Preset | undefined) || provider.s3Preset || "custom") as S3Preset;
    const watchedPathPrefix = (Form.useWatch(item("pathPrefix"), form) as string | undefined) ?? provider.pathPrefix ?? "";
    const endpointLabel = vendor === "qiniu" ? "S3 兼容 Endpoint" : "Endpoint";
    const endpointPlaceholder =
        vendor === "s3"
            ? S3_PRESET_HINTS[s3Preset].endpoint
            : vendor === "tencent"
              ? "https://cos.ap-guangzhou.myqcloud.com"
              : vendor === "qiniu"
                ? "https://s3.cn-east-1.qiniucs.com"
                : vendor === "volcengine"
                  ? "https://tos-cn-beijing.volces.com"
                  : "https://oss-cn-hangzhou.aliyuncs.com";
    const regionTip =
        vendor === "volcengine"
            ? `Endpoint 留空时由 Region 自动生成。可选地域：${VOLCENGINE_TOS_REGION_HINT}。`
            : vendor === "tencent"
              ? "Endpoint 留空时由 Region 自动生成。"
              : vendor === "qiniu"
                ? "填写七牛云 S3 兼容区域（如 cn-east-1），Endpoint 留空时自动生成。"
                : undefined;
    const endpointTip =
        vendor === "tencent"
            ? "可留空并由 Region 生成，也可填写完整 COS Endpoint。"
            : vendor === "volcengine"
              ? `可留空并由 Region 生成。可选地域：${VOLCENGINE_TOS_REGION_HINT}。`
              : vendor === "qiniu"
                ? "填写七牛云 S3 兼容 Endpoint（如 https://s3.cn-east-1.qiniucs.com）。"
                : vendor === "s3"
                  ? S3_PRESET_HINTS[s3Preset].help
                  : "必须填写完整的 http/https 服务根地址。";
    const hasSavedSecret = Boolean(provider.hasSecretAccessKey);
    const hasSavedSessionToken = Boolean(provider.hasSessionToken);
    const clearSessionToken = Form.useWatch(item("clearSessionToken"), form) === true;
    const supportsSessionToken =
        vendor === "s3" || vendor === "aliyun" || vendor === "tencent" || vendor === "volcengine" || hasSavedSessionToken;

    return (
        <Card
            size="small"
            title={cardTitle}
            extra={
                <Flex gap={8} wrap>
                    {onTest ? (
                        <Button size="small" type={connectionOk ? "default" : "primary"} loading={testing} onClick={onTest}>
                            {connectionOk ? "重新测试" : "连接测试"}
                        </Button>
                    ) : null}
                    <Button size="small" loading={measuring} onClick={onMeasure}>
                        统计容量
                    </Button>
                    {!hideRemove && onRemove ? <Button danger size="small" icon={<Trash2 size={14} />} onClick={onRemove} /> : null}
                </Flex>
            }
        >
            {connectionMessage ? (
                <Typography.Paragraph className="!mb-3 text-sm" type={connectionOk ? "success" : "secondary"}>
                    {connectionMessage}
                    {connectionOk ? " · 保存后生效" : ""}
                </Typography.Paragraph>
            ) : (
                <Typography.Paragraph type="secondary" className="!mb-3 text-sm">
                    保存前须通过连接测试（写入 → Range 读取 → 删除探针；测试不保存配置）。
                </Typography.Paragraph>
            )}
            <Form.Item name={item("type")} hidden>
                <Input />
            </Form.Item>
            <Form.Item name={item("vendor")} hidden>
                <Input />
            </Form.Item>
            <Row gutter={12}>
                {vendor === "s3" ? (
                    <Col xs={24} md={6}>
                        <Form.Item name={item("s3Preset")} label={<FieldLabel title="S3 预设" tip={S3_PRESET_HINTS[s3Preset].help} />}>
                            <Select
                                options={S3_PRESET_OPTIONS}
                                onChange={(preset: S3Preset) => {
                                    const hints = S3_PRESET_HINTS[preset];
                                    form.setFieldValue(item("region") as never, hints.region);
                                    form.setFieldValue(item("endpoint") as never, hints.endpoint);
                                    onFieldChange?.();
                                }}
                            />
                        </Form.Item>
                    </Col>
                ) : null}
                <Col xs={24} md={6}>
                    <Form.Item name={item("name")} label="名称">
                        <Input placeholder={cardTitle} />
                    </Form.Item>
                </Col>
                <Col xs={24} md={6}>
                    <Form.Item name={item("region")} label={<FieldLabel title="Region" tip={regionTip} />}>
                        <Input placeholder={vendor === "s3" ? S3_PRESET_HINTS[s3Preset].region : vendor === "volcengine" ? "cn-beijing" : vendor === "tencent" ? "ap-guangzhou" : vendor === "qiniu" ? "cn-east-1" : "oss-cn-hangzhou"} />
                    </Form.Item>
                </Col>
                <Col xs={24} md={6}>
                    <Form.Item name={item("bucket")} label="Bucket">
                        <Input placeholder={vendor === "qiniu" ? "七牛云存储空间名称" : "对象存储 Bucket"} />
                    </Form.Item>
                </Col>
                <Col xs={24} md={12}>
                    <Form.Item name={item("endpoint")} label={<FieldLabel title={endpointLabel} tip={endpointTip} />}>
                        <Input placeholder={endpointPlaceholder} />
                    </Form.Item>
                </Col>
                {vendor === "s3" ? (
                    <Col xs={24} md={4}>
                        <Form.Item name={item("pathStyle")} label={<FieldLabel title="Path Style" tip="开启后强制 path-style。" />} valuePropName="checked">
                            <Switch checkedChildren="强制" unCheckedChildren="自动" />
                        </Form.Item>
                    </Col>
                ) : (
                    <Col xs={24} md={4}>
                        <Form.Item name={item("bucketInHost")} label="路径 / 子域名" valuePropName="checked">
                            <Switch disabled={vendor === "volcengine" || vendor === "aliyun"} />
                        </Form.Item>
                    </Col>
                )}
                <Col xs={24} md={4}>
                    <Form.Item name={item("enabled")} label="启用" valuePropName="checked">
                        <Switch disabled />
                    </Form.Item>
                </Col>
                <Col xs={24} md={6}>
                    <Form.Item name={item("accessKeyId")} label={accessKeyIdLabel(vendor)}>
                        <Input autoComplete="off" />
                    </Form.Item>
                </Col>
                <Col xs={24} md={6}>
                    <Form.Item
                        name={item("secretAccessKey")}
                        label={<FieldLabel title={hasSavedSecret ? `${accessKeySecretLabel(vendor)}（已保存）` : accessKeySecretLabel(vendor)} tip="只在新增或替换当前厂商密钥时填写。" />}
                    >
                        <Input.Password autoComplete="new-password" placeholder={hasSavedSecret ? "留空沿用已保存密钥" : accessKeySecretLabel(vendor)} />
                    </Form.Item>
                </Col>
                {supportsSessionToken ? (
                    <Col xs={24} md={6}>
                        <Form.Item
                            name={item("sessionToken")}
                            label={
                                <FieldLabel
                                    title={hasSavedSessionToken ? "Session Token（已保存）" : "Session Token（可选）"}
                                    tip="使用 STS 临时凭证时填写；切回永久 AK/SK 时可勾选下方清空。"
                                />
                            }
                        >
                            <Input.Password
                                autoComplete="new-password"
                                disabled={clearSessionToken}
                                placeholder={hasSavedSessionToken ? "留空沿用已保存令牌" : "临时凭证 Session Token"}
                            />
                        </Form.Item>
                        {hasSavedSessionToken ? (
                            <Form.Item name={item("clearSessionToken")} valuePropName="checked" className="-mt-3 mb-2">
                                <Checkbox onChange={() => onFieldChange?.()}>清空已保存的 Session Token</Checkbox>
                            </Form.Item>
                        ) : null}
                    </Col>
                ) : null}
                <Col xs={24} md={6}>
                    <Form.Item label={<FieldLabel title="路径前缀" tip="新对象写入的目录前缀。" />}>
                        <Flex gap={8}>
                            <Form.Item name={item("pathPrefix")} noStyle>
                                <Input placeholder={BRAND_SLUG} />
                            </Form.Item>
                            <Button
                                icon={<Tag size={14} />}
                                disabled={watchedPathPrefix === BRAND_SLUG}
                                onClick={() => {
                                    form.setFieldValue(item("pathPrefix") as never, BRAND_SLUG);
                                    onFieldChange?.();
                                }}
                            >
                                使用品牌标识
                            </Button>
                        </Flex>
                    </Form.Item>
                </Col>
                <Col xs={24} md={4}>
                    <Form.Item label="已用容量">
                        <Typography.Text>{formatStorageBytes(form.getFieldValue(item("capacityBytes") as never) || 0)}</Typography.Text>
                    </Form.Item>
                </Col>
                <Col xs={24} md={5}>
                    <Form.Item name={item("capacityCheckedAt")} label="统计时间">
                        <Input disabled />
                    </Form.Item>
                </Col>
                <Col xs={24} md={3}>
                    <Form.Item name={item("capacityExceeded")} label="超限" valuePropName="checked">
                        <Switch disabled />
                    </Form.Item>
                </Col>
            </Row>
        </Card>
    );
}
