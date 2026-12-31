import { Plus, RefreshCw, Trash2 } from "lucide-react";
import { Alert, Button, Checkbox, Col, Collapse, Flex, Form, Input, InputNumber, Popconfirm, Row, Select, Space, Switch, Tag, Typography } from "antd";

import { AdminProtocolIcon } from "@/features/admin/components/admin-protocol-icon";
import type { AdminComfyBridgeRegistration, AdminComfyBridgeSummary, AdminModelChannel, ChannelAPIFormat } from "@/features/admin";

import { ChannelMediaTransportFields } from "./channel-media-transport-fields";
import type { ChannelVendorPreset } from "./channel-vendor-presets";

const MAX_BATCH_API_KEYS = 100;

function countNonEmptyKeyLines(raw?: string): number {
    return String(raw || "")
        .split(/\r?\n/)
        .map((line) => line.trim())
        .filter(Boolean).length;
}

const apiFormatOptions: { value: ChannelAPIFormat; label: string }[] = [
    { value: "openai", label: "OpenAI /models" },
    { value: "gemini", label: "Gemini /v1beta/models" },
];

type ChannelBasicFormProps = {
    isCreateMode: boolean;
    selectedVendor: ChannelVendorPreset;
    activeChannel: AdminModelChannel | null;
    editingChannelId: string | null;
    baseUrlChanged: boolean;
    hasSavedApiKey: boolean;
    hasSavedUploadApiKey: boolean;
    clearApiKey: boolean;
    clearUploadApiKey: boolean;
    akInput: string;
    skInput: string;
    onChangeAk: (val: string) => void;
    onChangeSk: (val: string) => void;
    probeNotice: { ok: boolean; text: string } | null;
    advancedActiveKeys: string[];
    hasAdvancedConfig: boolean;
    onAdvancedChange: (expanded: boolean) => void;
    comfyBridges: AdminComfyBridgeSummary[];
    isLoadingComfyBridges: boolean;
    isDeletingComfyBridge: boolean;
    lastRegisteredBridge: AdminComfyBridgeRegistration | null;
    onClearLastRegisteredBridge: () => void;
    onRefreshComfyBridges: () => void;
    onOpenRegisterBridge: () => void;
    onDeleteComfyBridge: (id: string) => void;
    onChangeVendor?: () => void;
};

/**
 * 渠道基础连接与高级配置表单字段组（复用于「新增向导第 2 步」与「已有渠道 · 基础与连接 Tab」）。
 * 注意：外层由 ChannelEditorDrawer 的唯一 <Form form={channelForm}> 包裹，确保跨 Tab 共享状态。
 */
export function ChannelBasicForm({
    isCreateMode,
    selectedVendor,
    activeChannel,
    editingChannelId,
    baseUrlChanged,
    hasSavedApiKey,
    hasSavedUploadApiKey,
    clearApiKey,
    clearUploadApiKey,
    akInput,
    skInput,
    onChangeAk,
    onChangeSk,
    probeNotice,
    advancedActiveKeys,
    hasAdvancedConfig,
    onAdvancedChange,
    comfyBridges,
    isLoadingComfyBridges,
    isDeletingComfyBridge,
    lastRegisteredBridge,
    onClearLastRegisteredBridge,
    onRefreshComfyBridges,
    onOpenRegisterBridge,
    onDeleteComfyBridge,
    onChangeVendor,
}: ChannelBasicFormProps) {
    const bridgeOptions = comfyBridges.map((bridge) => {
        const comfyReady = bridge.capabilities?.comfyOnline === true;
        const statusText = !bridge.online ? "离线" : comfyReady ? "在线 · ComfyUI 就绪" : "在线 · ComfyUI 未就绪";
        return {
            value: bridge.id,
            label: `${bridge.name} (${statusText}) · ${bridge.id}`,
        };
    });

    const serverOrigin = typeof window !== "undefined" ? window.location.origin : "https://your-server.example.com";
    const buildWorkerCommand = (tokenText: string) =>
        `mfn comfy-worker --server ${serverOrigin} --token ${tokenText} --comfy http://127.0.0.1:8188`;

    const showCredentialInput = isCreateMode || !activeChannel || baseUrlChanged;

    return (
        <div>
            {isCreateMode ? (
                <div className="mb-4 flex items-center justify-between gap-3 rounded-lg border border-[var(--ant-color-border-secondary)] bg-[var(--ant-color-fill-quaternary)] px-3.5 py-2.5">
                    <div className="flex min-w-0 items-center gap-2.5">
                        <AdminProtocolIcon id={selectedVendor.id} name={selectedVendor.name} size="md" />
                        <div className="min-w-0">
                            <div className="truncate text-[13.5px] font-semibold">{selectedVendor.name}</div>
                            <div className="truncate text-xs text-[var(--ant-color-text-secondary)]">{selectedVendor.description}</div>
                        </div>
                    </div>
                    {!activeChannel && onChangeVendor ? (
                        <Button size="small" onClick={onChangeVendor}>
                            更换提供商
                        </Button>
                    ) : null}
                </div>
            ) : null}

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
                        extra="仅用于拉取上游 /models；执行协议在模型管理里绑定"
                        rules={[{ required: true, message: "请选择目录格式" }]}
                    >
                        <Select options={apiFormatOptions} />
                    </Form.Item>
                </Col>

                <Col span={24}>
                    <Form.Item name="baseUrl" label="接口地址（Base URL）" rules={[{ required: true, message: "请输入接口地址" }]}>
                        <Input className="font-mono" placeholder="https://api.example.com" />
                    </Form.Item>
                </Col>

                {selectedVendor.authMode === "bridge" ? (
                    <>
                        <Col span={24}>
                            <Form.Item label="关联 Comfy Bridge" extra="工作流通过系统 Comfy Bridge 安全隧道转发执行。">
                                <Flex gap={8} align="center">
                                    <Form.Item name="bridgeId" noStyle>
                                        <Select
                                            allowClear
                                            showSearch
                                            optionFilterProp="label"
                                            loading={isLoadingComfyBridges}
                                            placeholder="选择系统 Comfy Bridge"
                                            options={bridgeOptions}
                                            className="min-w-0 flex-1"
                                        />
                                    </Form.Item>
                                    <Button icon={<RefreshCw size={14} />} loading={isLoadingComfyBridges} onClick={onRefreshComfyBridges} />
                                    <Button icon={<Plus size={14} />} onClick={onOpenRegisterBridge}>
                                        注册 Bridge
                                    </Button>
                                </Flex>
                            </Form.Item>
                        </Col>
                        {editingChannelId && baseUrlChanged && hasSavedApiKey ? (
                            <Col span={24}>
                                <Alert
                                    type="warning"
                                    showIcon
                                    className="mb-3"
                                    title="接口地址已变更，原密钥不可沿用"
                                    description="为防止凭据泄露至新地址，请重新填写新 API Key（将覆写替换旧密钥）或勾选下方清空已有密钥。"
                                />
                                <Form.Item
                                    name="apiKey"
                                    label={
                                        <Space size={8}>
                                            <span>新 API Key（可选，每行一把）</span>
                                            <Tag color="success">已保存旧密钥</Tag>
                                        </Space>
                                    }
                                    rules={[
                                        ...(!clearApiKey
                                            ? [{ required: true, message: "修改接口地址时请填写新 API Key，或勾选清空密钥" }]
                                            : []),
                                        {
                                            validator: (_, value?: string) =>
                                                countNonEmptyKeyLines(value) <= MAX_BATCH_API_KEYS
                                                    ? Promise.resolve()
                                                    : Promise.reject(new Error(`单次最多提交 ${MAX_BATCH_API_KEYS} 把 API Key`)),
                                        },
                                    ]}
                                >
                                    <Input.TextArea
                                        rows={2}
                                        disabled={clearApiKey}
                                        className="font-mono text-xs"
                                        placeholder="输入新 API Key，或勾选下方清空"
                                    />
                                </Form.Item>
                                <Form.Item name="clearApiKey" valuePropName="checked" className="-mt-3 mb-4">
                                    <Checkbox>显式清空已保存的全部 API Key</Checkbox>
                                </Form.Item>
                            </Col>
                        ) : null}
                    </>
                ) : !showCredentialInput ? null : selectedVendor.authMode === "aksk" ? (
                    <>
                        {editingChannelId && baseUrlChanged && hasSavedApiKey ? (
                            <Col span={24}>
                                <Alert
                                    type="warning"
                                    showIcon
                                    className="mb-3"
                                    title="接口地址已变更，原双密钥凭据不可沿用"
                                    description={`安全规则：修改接口地址后无法复用旧凭据，请重新填写 ${selectedVendor.akLabel || "Access Key"} 与 ${selectedVendor.skLabel || "Secret Key"}（将覆写替换），或勾选下方清空凭据。`}
                                />
                            </Col>
                        ) : null}
                        <Col span={12}>
                            <Form.Item
                                label={
                                    <Space size={6}>
                                        <span>{selectedVendor.akLabel || "Access Key"}</span>
                                        {hasSavedApiKey ? <Tag color="success">已保存</Tag> : null}
                                    </Space>
                                }
                            >
                                <Input.Password
                                    autoComplete="new-password"
                                    disabled={clearApiKey}
                                    value={akInput}
                                    onChange={(e) => onChangeAk(e.target.value)}
                                    placeholder={hasSavedApiKey ? "接口地址已变更，请重填" : `填写 ${selectedVendor.akLabel || "Access Key"}`}
                                />
                            </Form.Item>
                        </Col>
                        <Col span={12}>
                            <Form.Item
                                label={selectedVendor.skLabel || "Secret Key"}
                                extra="双密钥加密落库，请求时由后端自动完成签名鉴权。"
                            >
                                <Input.Password
                                    autoComplete="new-password"
                                    disabled={clearApiKey}
                                    value={skInput}
                                    onChange={(e) => onChangeSk(e.target.value)}
                                    placeholder={hasSavedApiKey ? "接口地址已变更，请重填" : `填写 ${selectedVendor.skLabel || "Secret Key"}`}
                                />
                            </Form.Item>
                        </Col>
                        {activeChannel && hasSavedApiKey ? (
                            <Col span={24}>
                                <Form.Item name="clearApiKey" valuePropName="checked" className="-mt-3 mb-4">
                                    <Checkbox>显式清空已保存的双密钥凭据</Checkbox>
                                </Form.Item>
                            </Col>
                        ) : null}
                    </>
                ) : selectedVendor.authMode === "none" && !hasSavedApiKey ? (
                    <Col span={24}>
                        <Alert
                            type="info"
                            showIcon
                            className="mb-4"
                            title="免密钥本地服务"
                            description="默认无需填写 API Key，下一步可直接读取本地已安装模型；如配有反代鉴权可在创建后前往密钥池补充。"
                        />
                    </Col>
                ) : (
                    <Col span={24}>
                        {editingChannelId && baseUrlChanged && hasSavedApiKey ? (
                            <Alert
                                type="warning"
                                showIcon
                                className="mb-3"
                                title="注意：填写新密钥将覆写替换该渠道原有全部 API Key"
                                description="修改接口地址后原加密密钥池将被清空。如有多把密钥，请按每行一把完整粘贴（最多 100 行），或勾选下方清空密钥后前往「密钥池」逐条维护。"
                            />
                        ) : null}
                        <Form.Item
                            name="apiKey"
                            label={
                                <Space size={8}>
                                    <span>{isCreateMode ? "初始 API Key（可选，支持每行一把，最多 100 行）" : "新 API Key（覆写原池，每行一把，最多 100 行）"}</span>
                                    {hasSavedApiKey ? <Tag color="success">已保存</Tag> : <Tag>未设置</Tag>}
                                </Space>
                            }
                            extra={
                                editingChannelId && baseUrlChanged && hasSavedApiKey
                                    ? "安全规则：修改接口地址后不能继承原加密密钥，请填写新 API Key（支持多行覆写）或勾选下方清空密钥。"
                                    : "留空可先创建渠道；多把 Key 分发策略与余额预警默认自动配置，创建后可在「密钥池」精细调整。"
                            }
                            rules={[
                                ...(editingChannelId && baseUrlChanged && hasSavedApiKey && !clearApiKey
                                    ? [{ required: true, message: "修改接口地址时请填写新的 API Key，或勾选清空密钥" }]
                                    : []),
                                {
                                    validator: (_, value?: string) =>
                                        countNonEmptyKeyLines(value) <= MAX_BATCH_API_KEYS
                                            ? Promise.resolve()
                                            : Promise.reject(new Error(`单次最多提交 ${MAX_BATCH_API_KEYS} 把 API Key`)),
                                },
                            ]}
                        >
                            <Input.TextArea
                                rows={2}
                                disabled={clearApiKey}
                                className="font-mono text-xs"
                                placeholder={
                                    baseUrlChanged && hasSavedApiKey
                                        ? "接口地址已变更，请重新输入新 API Key（每行一把，最多 100 行）"
                                        : selectedVendor.keyPlaceholder || "可选：留空即免密钥创建，或每行粘贴一把 API Key"
                                }
                            />
                        </Form.Item>
                        {activeChannel && hasSavedApiKey && baseUrlChanged ? (
                            <Form.Item name="clearApiKey" valuePropName="checked" className="-mt-3 mb-4">
                                <Checkbox>显式清空已保存的全部 API Key</Checkbox>
                            </Form.Item>
                        ) : null}
                    </Col>
                )}

                {probeNotice ? (
                    <Col span={24} className="mb-4">
                        <Alert type={probeNotice.ok ? "success" : "error"} showIcon title={probeNotice.text} />
                    </Col>
                ) : null}

                <Col span={12}>
                    <Form.Item name="timeout" label="请求超时（秒）" extra="用于后台代理请求、目录读取和测试">
                        <InputNumber min={1} step={30} className="!w-full" />
                    </Form.Item>
                </Col>
                <Col span={12}>
                    <Form.Item name="enabled" label="启用渠道" valuePropName="checked">
                        <Switch />
                    </Form.Item>
                </Col>
                <Col span={24}>
                    <Form.Item name="remark" label="备注">
                        <Input.TextArea rows={2} placeholder="可选：渠道用途、账号归属或限流说明" />
                    </Form.Item>
                </Col>

                <Col span={24} className="mb-2">
                    <Collapse
                        activeKey={advancedActiveKeys}
                        onChange={(keys) => {
                            const list = Array.isArray(keys) ? keys : [keys];
                            onAdvancedChange(list.includes("advanced"));
                        }}
                        items={[
                            {
                                key: "advanced",
                                forceRender: true,
                                label: (
                                    <Space size={8}>
                                        <span className="font-medium">高级配置</span>
                                        <Typography.Text type="secondary" className="text-xs">
                                            参考素材发送方式、上传专用密钥、Comfy Bridge
                                        </Typography.Text>
                                        {hasAdvancedConfig ? <Tag color="blue">已配置</Tag> : null}
                                    </Space>
                                ),
                                children: (
                                    <Row gutter={16}>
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
                                                    editingChannelId && baseUrlChanged && hasSavedUploadApiKey
                                                        ? "安全规则：修改接口地址后不能继承原上传密钥，请重新填写或勾选下方清空上传密钥。"
                                                        : "仅部分需要独立上传凭据的渠道需要填写，一般可留空。"
                                                }
                                                rules={
                                                    editingChannelId && baseUrlChanged && hasSavedUploadApiKey && !clearUploadApiKey
                                                        ? [{ required: true, message: "修改接口地址时请填写新的上传 API Key，或勾选清空上传密钥" }]
                                                        : []
                                                }
                                            >
                                                <Input.Password
                                                    autoComplete="new-password"
                                                    disabled={clearUploadApiKey}
                                                    placeholder="可选：独立上传鉴权密钥"
                                                />
                                            </Form.Item>
                                            {activeChannel && hasSavedUploadApiKey ? (
                                                <Form.Item name="clearUploadApiKey" valuePropName="checked" className="-mt-3 mb-4">
                                                    <Checkbox>显式清空已保存的上传 API Key</Checkbox>
                                                </Form.Item>
                                            ) : null}
                                        </Col>
                                        {selectedVendor.authMode !== "bridge" ? (
                                            <Col span={24}>
                                                <Form.Item
                                                    label="关联 Comfy Bridge（可选）"
                                                    extra="仅 ComfyUI 工作流渠道需要，留空表示不绑定。"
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
                                                            onClick={onRefreshComfyBridges}
                                                        />
                                                        <Button icon={<Plus size={14} />} onClick={onOpenRegisterBridge}>
                                                            注册 Bridge
                                                        </Button>
                                                    </Flex>
                                                </Form.Item>
                                            </Col>
                                        ) : null}
                                        {lastRegisteredBridge ? (
                                            <Col span={24}>
                                                <Alert
                                                    type="success"
                                                    showIcon
                                                    closable
                                                    onClose={onClearLastRegisteredBridge}
                                                    className="mb-3"
                                                    title={`已注册 Comfy Bridge「${lastRegisteredBridge.bridge.name}」（仅本次展示连接 Token）`}
                                                    description={
                                                        <Space orientation="vertical" size={6} className="w-full">
                                                            <div>
                                                                <Typography.Text type="secondary" className="mr-1.5 text-xs">
                                                                    连接 Token：
                                                                </Typography.Text>
                                                                <Typography.Text copyable code>
                                                                    {lastRegisteredBridge.token}
                                                                </Typography.Text>
                                                            </div>
                                                            <div>
                                                                <Typography.Text type="secondary" className="block text-xs">
                                                                    在 ComfyUI 宿主机运行以下命令接入系统桥接：
                                                                </Typography.Text>
                                                                <Typography.Text copyable code className="text-[11px]">
                                                                    {buildWorkerCommand(lastRegisteredBridge.token)}
                                                                </Typography.Text>
                                                            </div>
                                                        </Space>
                                                    }
                                                />
                                            </Col>
                                        ) : null}
                                        {comfyBridges.length > 0 ? (
                                            <Col span={24}>
                                                <div className="space-y-1.5 rounded border border-border/70 p-2.5">
                                                    <Flex align="center" justify="space-between" gap={8} wrap="wrap">
                                                        <Typography.Text type="secondary" className="text-xs">
                                                            已注册系统 Comfy Bridge（{comfyBridges.length}）
                                                        </Typography.Text>
                                                        <Typography.Text
                                                            type="secondary"
                                                            copyable={{ text: buildWorkerCommand("<token>") }}
                                                            className="font-mono text-[11px]"
                                                        >
                                                            复制启动命令模板
                                                        </Typography.Text>
                                                    </Flex>
                                                    <div className="space-y-1">
                                                        {comfyBridges.map((bridge) => {
                                                            const comfyReady = bridge.capabilities?.comfyOnline === true;
                                                            return (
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
                                                                            {bridge.online ? "Bridge 在线" : "Bridge 离线"}
                                                                        </Tag>
                                                                        {bridge.online ? (
                                                                            <Tag color={comfyReady ? "processing" : "warning"} className="!m-0">
                                                                                {comfyReady ? "ComfyUI 就绪" : "ComfyUI 未就绪"}
                                                                            </Tag>
                                                                        ) : null}
                                                                        <Typography.Text type="secondary" className="font-mono text-[11px]">
                                                                            {bridge.id}
                                                                        </Typography.Text>
                                                                    </Space>
                                                                    <Popconfirm
                                                                        title={`确认删除 Comfy Bridge「${bridge.name}」？`}
                                                                        description="删除后该 Bridge Token 将立即失效。"
                                                                        okText="确认删除"
                                                                        cancelText="取消"
                                                                        okButtonProps={{ danger: true, loading: isDeletingComfyBridge }}
                                                                        onConfirm={() => onDeleteComfyBridge(bridge.id)}
                                                                    >
                                                                        <Button
                                                                            size="small"
                                                                            type="text"
                                                                            danger
                                                                            icon={<Trash2 size={13} />}
                                                                            aria-label={`删除 Bridge ${bridge.name}`}
                                                                        />
                                                                    </Popconfirm>
                                                                </Flex>
                                                            );
                                                        })}
                                                    </div>
                                                </div>
                                            </Col>
                                        ) : null}
                                    </Row>
                                ),
                            },
                        ]}
                    />
                </Col>
            </Row>
        </div>
    );
}
