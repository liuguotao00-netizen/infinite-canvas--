import { Plus, RefreshCw, Trash2 } from "lucide-react";
import { Alert, Button, Checkbox, Col, Collapse, Drawer, Flex, Form, Input, InputNumber, Modal, Popconfirm, Row, Select, Space, Switch, Tag, Typography } from "antd";
import { useState } from "react";

import { emptyChannel } from "@/features/admin/components/admin-settings/settings-constants";
import type { ChannelAPIFormat } from "@/features/admin";

import { ChannelMediaTransportFields } from "./channel-media-transport-fields";
import type { ChannelSettingsState } from "./use-channel-settings";

const apiFormatOptions: { value: ChannelAPIFormat; label: string }[] = [
    { value: "openai", label: "OpenAI /models" },
    { value: "gemini", label: "Gemini /v1beta/models" },
];

type ChannelEditorDrawerProps = {
    state: ChannelSettingsState;
};

export function ChannelEditorDrawer({ state }: ChannelEditorDrawerProps) {
    const {
        channelForm,
        editingChannel,
        editingChannelId,
        isChannelDrawerOpen,
        conflictMessage,
        baseUrlChanged,
        comfyBridges,
        isLoadingComfyBridges,
        isRegisteringComfyBridge,
        isDeletingComfyBridge,
        lastRegisteredBridge,
        clearLastRegisteredBridge,
        registerComfyBridge,
        deleteComfyBridge,
        refreshComfyBridges,
        isSaving,
        reloadEditingChannel,
        closeChannelDrawer,
        saveChannel,
    } = state;

    const [registerBridgeOpen, setRegisterBridgeOpen] = useState(false);
    const [newBridgeName, setNewBridgeName] = useState("");
    const [advancedExpanded, setAdvancedExpanded] = useState(false);

    const isEditing = Boolean(editingChannelId);
    const hasSavedApiKey = Boolean(editingChannel?.hasApiKey);
    const hasSavedUploadApiKey = Boolean(editingChannel?.hasUploadApiKey);
    const clearApiKey = Form.useWatch("clearApiKey", channelForm) === true;
    const clearUploadApiKey = Form.useWatch("clearUploadApiKey", channelForm) === true;
    const watchedTimeout = Form.useWatch("timeout", channelForm);
    const watchedBridgeId = Form.useWatch("bridgeId", channelForm);
    const watchedMediaTransport = Form.useWatch("mediaTransport", channelForm);

    const hasCustomMediaTransport = Boolean(
        watchedMediaTransport &&
            ((watchedMediaTransport.image && watchedMediaTransport.image !== "protocol") ||
                (watchedMediaTransport.video && watchedMediaTransport.video !== "protocol") ||
                (watchedMediaTransport.audio && watchedMediaTransport.audio !== "protocol")),
    );
    const hasAdvancedConfig = Boolean(
        hasSavedUploadApiKey ||
            (typeof watchedBridgeId === "string" && watchedBridgeId.trim() !== "") ||
            (typeof watchedTimeout === "number" && watchedTimeout !== 600) ||
            hasCustomMediaTransport,
    );
    // 修改接口地址且存在已保存上传密钥时强制展开高级区，确保校验提示可见。
    const forceExpandAdvanced = Boolean(isEditing && baseUrlChanged && hasSavedUploadApiKey) || Boolean(lastRegisteredBridge);
    const advancedActiveKeys = advancedExpanded || forceExpandAdvanced ? ["advanced"] : [];

    const handleRegisterBridge = async () => {
        const trimmed = newBridgeName.trim();
        if (!trimmed) return;
        try {
            await registerComfyBridge(trimmed);
            setNewBridgeName("");
            setRegisterBridgeOpen(false);
        } catch {
            // 错误已由 registerComfyBridgeMutation.onError 提示。
        }
    };

    const bridgeOptions = comfyBridges.map((bridge) => ({
        value: bridge.id,
        label: `${bridge.name} (${bridge.online ? "在线" : "离线"}) · ${bridge.id}`,
    }));

    return (
        <>
            <Drawer
                title={isEditing ? "编辑渠道" : "新增渠道"}
                open={isChannelDrawerOpen}
                size="min(760px, 92vw)"
                onClose={() => {
                    setAdvancedExpanded(false);
                    closeChannelDrawer();
                }}
                destroyOnHidden
                extra={
                    <Space>
                        <Button
                            onClick={() => {
                                setAdvancedExpanded(false);
                                closeChannelDrawer();
                            }}
                        >
                            取消
                        </Button>
                        <Button type="primary" loading={isSaving} onClick={() => void saveChannel().catch(() => undefined)}>
                            保存
                        </Button>
                    </Space>
                }
            >
                {conflictMessage ? (
                    <Alert
                        type="warning"
                        showIcon
                        className="mb-4"
                        title="编辑版本冲突（409）"
                        description={conflictMessage}
                        action={
                            <Button size="small" type="primary" onClick={() => void reloadEditingChannel()}>
                                刷新最新数据
                            </Button>
                        }
                    />
                ) : null}
                <Form
                    form={channelForm}
                    layout="vertical"
                    requiredMark={false}
                    initialValues={{ ...emptyChannel, clearApiKey: false, clearUploadApiKey: false }}
                >
                    <Form.Item name="id" hidden>
                        <Input />
                    </Form.Item>
                    <Form.Item name="updatedAt" hidden>
                        <Input />
                    </Form.Item>
                    <Row gutter={16}>
                        <Col span={12}>
                            <Form.Item name="name" label="渠道名称" rules={[{ required: true, message: "请输入渠道名称" }]}>
                                <Input placeholder="例如：OpenAI 官方渠道" />
                            </Form.Item>
                        </Col>
                        <Col span={12}>
                            <Form.Item
                                name="apiFormat"
                                label="模型目录格式"
                                extra="仅用于拉取上游 /models；执行协议在模型管理里绑定到渠道模型"
                                rules={[{ required: true, message: "请选择目录格式" }]}
                            >
                                <Select options={apiFormatOptions} />
                            </Form.Item>
                        </Col>
                        <Col span={24}>
                            <Form.Item name="baseUrl" label="接口地址" rules={[{ required: true, message: "请输入接口地址" }]}>
                                <Input placeholder="https://api.example.com" />
                            </Form.Item>
                        </Col>
                        <Col span={24}>
                            <Form.Item
                                name="apiKey"
                                label={
                                    <Space size={8}>
                                        <span>API Key（可选）</span>
                                        {hasSavedApiKey ? <Tag color="success">已保存</Tag> : <Tag>未设置</Tag>}
                                    </Space>
                                }
                                extra={
                                    isEditing && baseUrlChanged && hasSavedApiKey
                                        ? "安全规则：修改接口地址后不能继承原加密密钥，请填写新 API Key 或勾选下方清空密钥。"
                                        : hasSavedApiKey
                                          ? "接口地址未变更时留空即沿用原加密密钥。"
                                          : "支持免密钥新建（如内网网关或 Comfy Bridge 渠道），也可稍后补填。"
                                }
                                rules={
                                    isEditing && baseUrlChanged && hasSavedApiKey && !clearApiKey
                                        ? [{ required: true, message: "修改接口地址时请填写新的 API Key，或勾选清空密钥" }]
                                        : []
                                }
                            >
                                <Input.Password
                                    autoComplete="new-password"
                                    disabled={clearApiKey}
                                    placeholder={
                                        baseUrlChanged && hasSavedApiKey
                                            ? "接口地址已变更，请重新输入新 API Key"
                                            : hasSavedApiKey
                                              ? "留空则沿用已保存的 API Key"
                                              : "可选：留空即免密钥创建"
                                    }
                                />
                            </Form.Item>
                            {isEditing && hasSavedApiKey ? (
                                <Form.Item name="clearApiKey" valuePropName="checked" className="-mt-3 mb-4">
                                    <Checkbox>显式清空已保存的 API Key</Checkbox>
                                </Form.Item>
                            ) : null}
                        </Col>
                        <Col span={12}>
                            <Form.Item name="enabled" label="启用" valuePropName="checked">
                                <Switch />
                            </Form.Item>
                        </Col>
                        <Col span={24}>
                            <Form.Item name="remark" label="备注">
                                <Input.TextArea rows={2} placeholder="可选：渠道用途、账号归属或限流说明" />
                            </Form.Item>
                        </Col>
                        <Col span={24} className="mb-4">
                            <Collapse
                                activeKey={advancedActiveKeys}
                                onChange={(keys) => {
                                    const list = Array.isArray(keys) ? keys : [keys];
                                    setAdvancedExpanded(list.includes("advanced"));
                                }}
                                items={[
                                    {
                                        key: "advanced",
                                        forceRender: true,
                                        label: (
                                            <Space size={8}>
                                                <span className="font-medium">高级配置</span>
                                                <Typography.Text type="secondary" className="text-xs">
                                                    超时、参考素材发送方式、上传专用密钥、Comfy Bridge
                                                </Typography.Text>
                                                {hasAdvancedConfig ? <Tag color="blue">已配置</Tag> : null}
                                            </Space>
                                        ),
                                        children: (
                                            <Row gutter={16}>
                                                <Col span={12}>
                                                    <Form.Item name="timeout" label="请求超时（秒）" extra="用于后台代理请求、模型列表读取和渠道测试">
                                                        <InputNumber min={1} step={30} className="!w-full" />
                                                    </Form.Item>
                                                </Col>
                                                <Col span={24}>
                                                    <Form.Item name="mediaTransport" label="参考素材发送方式">
                                                        <ChannelMediaTransportFields />
                                                    </Form.Item>
                                                </Col>
                                                <Col span={24}>
                                                    <Form.Item
                                                        name="uploadApiKey"
                                                        label={
                                                            <Space size={8}>
                                                                <span>上传专用 API Key（可选）</span>
                                                                {hasSavedUploadApiKey ? <Tag color="success">已保存</Tag> : <Tag>未设置</Tag>}
                                                            </Space>
                                                        }
                                                        extra={
                                                            isEditing && baseUrlChanged && hasSavedUploadApiKey
                                                                ? "安全规则：修改接口地址后不能继承原上传密钥，请重新填写或勾选下方清空上传密钥。"
                                                                : hasSavedUploadApiKey
                                                                  ? "用于素材上传与文件托管鉴权；留空即沿用已保存上传密钥。"
                                                                  : "仅部分需要独立上传凭据的渠道需要填写，一般可留空。"
                                                        }
                                                        rules={
                                                            isEditing && baseUrlChanged && hasSavedUploadApiKey && !clearUploadApiKey
                                                                ? [{ required: true, message: "修改接口地址时请填写新的上传 API Key，或勾选清空上传密钥" }]
                                                                : []
                                                        }
                                                    >
                                                        <Input.Password
                                                            autoComplete="new-password"
                                                            disabled={clearUploadApiKey}
                                                            placeholder={
                                                                baseUrlChanged && hasSavedUploadApiKey
                                                                    ? "接口地址已变更，请重新输入新的上传 API Key"
                                                                    : hasSavedUploadApiKey
                                                                      ? "留空则沿用已保存的上传 API Key"
                                                                      : "可选：独立上传鉴权密钥"
                                                            }
                                                        />
                                                    </Form.Item>
                                                    {isEditing && hasSavedUploadApiKey ? (
                                                        <Form.Item name="clearUploadApiKey" valuePropName="checked" className="-mt-3 mb-4">
                                                            <Checkbox>显式清空已保存的上传 API Key</Checkbox>
                                                        </Form.Item>
                                                    ) : null}
                                                </Col>
                                                <Col span={24}>
                                                    <Form.Item
                                                        label="关联 Comfy Bridge（可选）"
                                                        extra="仅 ComfyUI 工作流渠道需要；选择已注册的系统 Comfy Bridge 或点击右侧注册新 Bridge，留空表示不绑定。"
                                                    >
                                                        <Flex gap={8} align="center">
                                                            <Form.Item name="bridgeId" noStyle>
                                                                <Select
                                                                    allowClear
                                                                    showSearch
                                                                    optionFilterProp="label"
                                                                    loading={isLoadingComfyBridges}
                                                                    placeholder="选择系统 Comfy Bridge（留空不绑定）"
                                                                    options={bridgeOptions}
                                                                    className="min-w-0 flex-1"
                                                                />
                                                            </Form.Item>
                                                            <Button
                                                                icon={<RefreshCw size={14} />}
                                                                loading={isLoadingComfyBridges}
                                                                aria-label="刷新 Bridge 列表"
                                                                onClick={() => void refreshComfyBridges()}
                                                            />
                                                            <Button icon={<Plus size={14} />} onClick={() => setRegisterBridgeOpen(true)}>
                                                                注册 Bridge
                                                            </Button>
                                                        </Flex>
                                                    </Form.Item>
                                                    {lastRegisteredBridge ? (
                                                        <Alert
                                                            type="success"
                                                            showIcon
                                                            closable
                                                            onClose={clearLastRegisteredBridge}
                                                            className="mb-4"
                                                            title={`已注册 Comfy Bridge「${lastRegisteredBridge.bridge.name}」（仅本次展示连接 Token）`}
                                                            description={
                                                                <Typography.Text copyable code>
                                                                    {lastRegisteredBridge.token}
                                                                </Typography.Text>
                                                            }
                                                        />
                                                    ) : null}
                                                    {comfyBridges.length > 0 ? (
                                                        <div className="space-y-1.5 rounded border border-border/70 p-2.5">
                                                            <Typography.Text type="secondary" className="block text-xs">
                                                                已注册系统 Comfy Bridge（{comfyBridges.length}）
                                                            </Typography.Text>
                                                            <div className="space-y-1">
                                                                {comfyBridges.map((bridge) => (
                                                                    <Flex
                                                                        key={bridge.id}
                                                                        align="center"
                                                                        justify="space-between"
                                                                        gap={8}
                                                                        className="rounded px-1.5 py-1 hover:bg-muted/40"
                                                                    >
                                                                        <Space size={6} wrap className="min-w-0">
                                                                            <span className="truncate text-xs font-medium">{bridge.name}</span>
                                                                            <Tag color={bridge.online ? "success" : "default"} className="!m-0">
                                                                                {bridge.online ? "在线" : "离线"}
                                                                            </Tag>
                                                                            <Typography.Text type="secondary" className="font-mono text-[11px]">
                                                                                {bridge.id}
                                                                            </Typography.Text>
                                                                        </Space>
                                                                        <Popconfirm
                                                                            title={`确认删除 Comfy Bridge「${bridge.name}」？`}
                                                                            description="删除后该 Bridge Token 将立即失效，已绑定它的渠道需重新选择 Bridge。"
                                                                            okText="确认删除"
                                                                            cancelText="取消"
                                                                            okButtonProps={{ danger: true, loading: isDeletingComfyBridge }}
                                                                            onConfirm={() => void deleteComfyBridge(bridge.id).catch(() => undefined)}
                                                                        >
                                                                            <Button
                                                                                type="text"
                                                                                danger
                                                                                size="small"
                                                                                icon={<Trash2 size={13} />}
                                                                                aria-label={`删除 Comfy Bridge ${bridge.name}`}
                                                                            >
                                                                                删除
                                                                            </Button>
                                                                        </Popconfirm>
                                                                    </Flex>
                                                                ))}
                                                            </div>
                                                        </div>
                                                    ) : null}
                                                </Col>
                                            </Row>
                                        ),
                                    },
                                ]}
                            />
                        </Col>
                        <Col span={24}>
                            <Space split="·" className="text-xs text-muted-foreground">
                                <Typography.Text type="secondary" className="text-xs">
                                    渠道 ID：{editingChannel?.id || "保存后分配"}
                                </Typography.Text>
                                {editingChannel?.updatedAt ? (
                                    <Typography.Text type="secondary" className="text-xs">
                                        乐观锁版本：{editingChannel.updatedAt}
                                    </Typography.Text>
                                ) : null}
                            </Space>
                        </Col>
                    </Row>
                </Form>
            </Drawer>
            <Modal
                title="注册系统 Comfy Bridge"
                open={registerBridgeOpen}
                onCancel={() => {
                    setRegisterBridgeOpen(false);
                    setNewBridgeName("");
                }}
                okText="注册并绑定"
                cancelText="取消"
                confirmLoading={isRegisteringComfyBridge}
                okButtonProps={{ disabled: !newBridgeName.trim() }}
                onOk={() => void handleRegisterBridge()}
                destroyOnHidden
            >
                <div className="space-y-2 py-2">
                    <Typography.Paragraph type="secondary" className="!mb-0 text-xs">
                        注册后会生成一次性 Bridge Token，请复制到 Comfy Bridge 客户端配置中。
                    </Typography.Paragraph>
                    <Input
                        placeholder="输入 Bridge 名称（如 GPU-Node-01）"
                        value={newBridgeName}
                        onChange={(event) => setNewBridgeName(event.target.value)}
                        onPressEnter={() => void handleRegisterBridge()}
                    />
                </div>
            </Modal>
        </>
    );
}
