"use client";

import { DeleteOutlined } from "@ant-design/icons";
import { Button, Card, Col, Flex, Form, Input, InputNumber, Row, Switch, Typography, type FormInstance, type FormListFieldData } from "antd";

import { formatStorageBytes } from "@/components/admin-settings/settings-normalize";
import type { AdminSettings, AdminStorageProvider } from "@/services/api/admin";

type StorageProviderCardProps = {
    field: FormListFieldData;
    provider: AdminStorageProvider;
    form: FormInstance<AdminSettings>;
    measuring: boolean;
    onMeasure: () => void;
    onRemove: () => void;
};

export function StorageProviderCard({ field, provider, form, measuring, onMeasure, onRemove }: StorageProviderCardProps) {
    const isWebDAV = provider.type === "webdav";
    const weightField = (
        <Col xs={24} md={3}>
            <Form.Item name={[field.name, "weight"]} label="权重">
                <InputNumber min={1} className="!w-full" />
            </Form.Item>
        </Col>
    );

    return (
        <Card
            size="small"
            title={isWebDAV ? "WebDAV" : "S3/R2"}
            extra={
                <Flex gap={8}>
                    <Button size="small" loading={measuring} onClick={onMeasure}>
                        统计容量
                    </Button>
                    <Button danger size="small" icon={<DeleteOutlined />} onClick={onRemove} />
                </Flex>
            }
        >
            <Form.Item name={[field.name, "type"]} hidden>
                <Input />
            </Form.Item>
            <Row gutter={12}>
                <Col xs={24} md={6}>
                    <Form.Item name={[field.name, "name"]} label="名称">
                        <Input placeholder={isWebDAV ? "WebDAV" : "Cloudflare R2"} />
                    </Form.Item>
                </Col>
                <Col xs={24} md={isWebDAV ? 8 : 6}>
                    <Form.Item name={[field.name, "endpoint"]} label={isWebDAV ? "WebDAV 地址" : "Endpoint"}>
                        <Input placeholder={isWebDAV ? "https://dav.example.com/webdav" : "https://<account>.r2.cloudflarestorage.com"} />
                    </Form.Item>
                </Col>
                {isWebDAV && (
                    <Col xs={24} md={3}>
                        <Form.Item name={[field.name, "allowPrivateNetwork"]} label="允许内网" valuePropName="checked">
                            <Switch />
                        </Form.Item>
                    </Col>
                )}
                {!isWebDAV && (
                    <>
                        <Col xs={24} md={3}>
                            <Form.Item name={[field.name, "region"]} label="Region">
                                <Input placeholder="auto" />
                            </Form.Item>
                        </Col>
                        <Col xs={24} md={3}>
                            <Form.Item name={[field.name, "bucket"]} label="Bucket">
                                <Input />
                            </Form.Item>
                        </Col>
                        <Col xs={24} md={3}>
                            <Form.Item name={[field.name, "bucketInHost"]} label="路径 / 子域名" valuePropName="checked">
                                <Switch />
                            </Form.Item>
                        </Col>
                    </>
                )}
                <Col xs={24} md={isWebDAV ? 4 : 3}>
                    <Form.Item name={[field.name, "enabled"]} label="启用" valuePropName="checked">
                        <Switch
                            onChange={(checked) => {
                                if (!checked) return;
                                const providers = form.getFieldValue(["private", "storage", "providers"]) || [];
                                const type = form.getFieldValue(["private", "storage", "providers", field.name, "type"]);
                                providers.forEach((item: AdminStorageProvider, i: number) => {
                                    if (i !== field.name && item.type !== type) {
                                        form.setFieldValue(["private", "storage", "providers", i, "enabled"], false);
                                    }
                                });
                            }}
                        />
                    </Form.Item>
                </Col>
                {isWebDAV && weightField}
                {isWebDAV ? (
                    <>
                        <Col xs={24} md={6}>
                            <Form.Item name={[field.name, "pathPrefix"]} label="远程目录">
                                <Input placeholder="请输入远程目录" />
                            </Form.Item>
                        </Col>
                        <Col xs={24} md={6}>
                            <Form.Item name={[field.name, "username"]} label="用户名">
                                <Input />
                            </Form.Item>
                        </Col>
                        <Col xs={24} md={6}>
                            <Form.Item name={[field.name, "password"]} label="密码 / 应用密码">
                                <Input.Password placeholder="留空沿用已保存密码" />
                            </Form.Item>
                        </Col>
                        <Col xs={0} md={6} />
                    </>
                ) : (
                    <>
                        <Col xs={24} md={6}>
                            <Form.Item name={[field.name, "accessKeyId"]} label="Access Key ID">
                                <Input />
                            </Form.Item>
                        </Col>
                        <Col xs={24} md={6}>
                            <Form.Item name={[field.name, "secretAccessKey"]} label="Secret Access Key">
                                <Input.Password placeholder="留空沿用已保存密钥" />
                            </Form.Item>
                        </Col>
                        <Col xs={24} md={6}>
                            <Form.Item name={[field.name, "publicBaseUrl"]} label="公开访问域名">
                                <Input placeholder="可选，不填则走后端代理读取" />
                            </Form.Item>
                        </Col>
                        <Col xs={24} md={3}>
                            <Form.Item name={[field.name, "pathPrefix"]} label="路径前缀">
                                <Input placeholder="canvas" />
                            </Form.Item>
                        </Col>
                        {weightField}
                    </>
                )}
                <Col xs={24} md={4}>
                    <Form.Item label="已用容量">
                        <Typography.Text>{formatStorageBytes(form.getFieldValue(["private", "storage", "providers", field.name, "capacityBytes"]) || 0)}</Typography.Text>
                    </Form.Item>
                </Col>
                <Col xs={24} md={5}>
                    <Form.Item name={[field.name, "capacityCheckedAt"]} label="统计时间">
                        <Input disabled />
                    </Form.Item>
                </Col>
                <Col xs={24} md={3}>
                    <Form.Item name={[field.name, "capacityExceeded"]} label="超限" valuePropName="checked">
                        <Switch disabled />
                    </Form.Item>
                </Col>
            </Row>
        </Card>
    );
}
