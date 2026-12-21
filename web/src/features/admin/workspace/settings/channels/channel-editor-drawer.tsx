"use client";

import { Button, Col, Drawer, Form, Input, InputNumber, Row, Select, Space, Switch, Typography } from "antd";
import type { FormInstance } from "antd";

import { emptyChannel } from "@/features/admin/components/admin-settings/settings-constants";
import { ChannelModelSelectorModal } from "@/shared/components/workbench/channel-model-selector-modal";
import type { AdminSettings, ChannelAPIFormat } from "@/features/admin";

import { ChannelMediaTransportFields } from "./channel-media-transport-fields";
import type { ChannelSettingsState } from "./use-channel-settings";

const apiFormatOptions: { value: ChannelAPIFormat; label: string }[] = [
    { value: "openai", label: "OpenAI /models" },
    { value: "gemini", label: "Gemini /v1beta/models" },
];

type ChannelEditorDrawerProps = {
    state: ChannelSettingsState;
    form: FormInstance<AdminSettings>;
};

export function ChannelEditorDrawer({ state }: ChannelEditorDrawerProps) {
    const {
        channelForm,
        editingChannelIndex,
        isChannelDrawerOpen,
        isModelSelectorOpen,
        openChannelModelSelector,
        closeChannelModelSelector,
        confirmChannelModelSelector,
        fetchChannelModelList,
        fetchedCatalogModelIds,
        catalogDiff,
        existingImportKeys,
        closeChannelDrawer,
        saveChannel,
    } = state;

    return (
        <>
            <Drawer
                title={editingChannelIndex === null ? "新增渠道" : "编辑渠道"}
                open={isChannelDrawerOpen}
                size="min(880px, 92vw)"
                onClose={closeChannelDrawer}
                destroyOnHidden
                extra={
                    <Space>
                        <Button onClick={closeChannelDrawer}>取消</Button>
                        <Button type="primary" onClick={() => void saveChannel()}>
                            保存
                        </Button>
                    </Space>
                }
            >
                <Form form={channelForm} layout="vertical" requiredMark={false} initialValues={emptyChannel}>
                    <Row gutter={16}>
                        <Col span={12}>
                            <Form.Item name="name" label="渠道名称" rules={[{ required: true, message: "请输入渠道名称" }]}>
                                <Input />
                            </Form.Item>
                        </Col>
                        <Col span={12}>
                            <Form.Item name="protocol" hidden>
                                <Input />
                            </Form.Item>
                            <Form.Item
                                name="apiFormat"
                                label="模型目录格式"
                                extra="仅用于拉取上游 /models；执行协议在模型管理里绑定到渠道模型"
                                rules={[{ required: true, message: "请选择目录格式" }]}
                            >
                                <Select options={apiFormatOptions} />
                            </Form.Item>
                        </Col>
                        <Col span={12}>
                            <Form.Item name="timeout" label="请求超时（秒）" extra="用于后台代理请求、模型列表读取和渠道测试">
                                <InputNumber min={1} step={30} className="!w-full" />
                            </Form.Item>
                        </Col>
                        <Col span={12}>
                            <Form.Item name="enabled" label="启用" valuePropName="checked">
                                <Switch />
                            </Form.Item>
                        </Col>
                        <Col span={24}>
                            <Form.Item name="baseUrl" label="接口地址" rules={[{ required: true, message: "请输入接口地址" }]}>
                                <Input />
                            </Form.Item>
                        </Col>
                        <Col span={24}>
                            <Form.Item name="apiKey" label="API Key" rules={editingChannelIndex === null ? [{ required: true, message: "请输入 API Key" }] : []}>
                                <Input.Password placeholder={editingChannelIndex === null ? "" : "留空则沿用已保存的 API Key"} />
                            </Form.Item>
                        </Col>
                        <Col span={24}>
                            <Form.Item
                                label="拉取模型目录"
                                extra="读取上游目录写入快照并展示 diff；勾选后导入缺行（默认停用，不覆盖已有协议/价档）。启停与合同在「模型管理」配置。"
                            >
                                <Button onClick={() => openChannelModelSelector()}>读取模型目录</Button>
                            </Form.Item>
                        </Col>
                        <Col span={24}>
                            <Form.Item name="mediaTransport" label="参考素材发送方式">
                                <ChannelMediaTransportFields />
                            </Form.Item>
                        </Col>
                        <Col span={24}>
                            <Form.Item
                                name="retiredModels"
                                label="退役上游 SKU"
                                extra="标记后拉取目录与导入会跳过这些上游模型名；不会删除已有库存行。"
                            >
                                <Select mode="tags" tokenSeparators={[",", " "]} placeholder="输入上游模型 ID 后回车" />
                            </Form.Item>
                        </Col>
                        <Col span={24}>
                            <Form.Item name="remark" label="备注">
                                <Input.TextArea rows={3} />
                            </Form.Item>
                        </Col>
                        <Col span={24}>
                            <Typography.Text type="secondary" className="text-xs">
                                渠道 ID（只读）：{channelForm.getFieldValue("id") || "保存后分配"}
                            </Typography.Text>
                        </Col>
                    </Row>
                </Form>
            </Drawer>
            {isModelSelectorOpen ? (
                <ChannelModelSelectorModal
                    channel={channelForm.getFieldsValue(true)}
                    models={channelForm.getFieldValue("models") || []}
                    variant="admin"
                    sourceModels={fetchedCatalogModelIds}
                    catalogDiff={catalogDiff}
                    existingImportKeys={existingImportKeys}
                    onCancel={closeChannelModelSelector}
                    onConfirm={(models) => void confirmChannelModelSelector(models)}
                    onFetchModels={fetchChannelModelList}
                />
            ) : null}
        </>
    );
}
