import { useEffect, useState } from "react";
import { App, Alert, Button, Flex, Form, Input, InputNumber, Modal, Select, Space, Switch, Tabs, Tooltip, Typography, type FormInstance } from "antd";
import { isWorkflowProviderProtocol } from "@/shared/lib/model-channel";
import { bindableProtocolSupportsCapability } from "@/features/admin/lib/channel-model-protocol-options";
import { priceSelectorIssueMessages } from "@/features/admin/lib/channel-model-price-selector";
import {
    CHANNEL_MODEL_TAG_COLORS,
    fetchAdminChannelProtocolSuggestion,
    type AdminChannelModelBindableProtocol,
    type AdminChannelModelListItem,
} from "@/features/admin/services/channel-models";
import type { AdminModelChannel } from "@/features/admin";
import type { RequestProtocol, RequestProtocolRelease } from "@/features/admin/services/api/request-protocols";
import type { EditorForm } from "@/features/admin/types/admin-model-editor";
import { ModelIconPicker } from "@/shared/components/workbench/model-logo";
import { ModelProtocolBrowser } from "./model-protocol-browser";
import { CapabilityConfigForm } from "./capability-config-form";
import { CapabilitySectionsBar } from "./capability-sections-bar";
import { manifestImageParametersFromProtocol } from "./admin-image-parameter-fields";
import { SectionHeading } from "./capability-field-chrome";
import { emptyTier } from "./model-editor-form";
import { PriceTierFields } from "./price-tier-fields";
import { PricingTemplatePanel } from "./pricing-template-panel";
import { TokenPriceRulesEditor } from "./token-price-rules-editor";
import { capabilityOptions, billingModeOptions, currencyOptions, parseCapabilityConfig } from "./model-page-utils";


type ChannelModelEditorModalProps = {
    open: boolean;
    saving: boolean;
    editing: AdminChannelModelListItem | null;
    form: FormInstance<EditorForm>;
    channels: { id: string; name: string }[];
    capabilitySection: "parameters" | "inputs" | "templates";
    setCapabilitySection: (section: "parameters" | "inputs" | "templates") => void;
    capabilityNeedsReview: boolean;
    watchedCapability: string;
    watchedProtocol: string;
    watchedReferenceVideoBilling: boolean;
    watchedCapabilityConfigText: string;
    watchedProviderModelKey: string;
    protocolReleases: RequestProtocolRelease[];
    protocolReleaseOptions: { value: string; label: string }[];
    bindableProtocols: AdminChannelModelBindableProtocol[];
    protocolLoading?: boolean;
    protocolError?: string;
    requestProtocols: RequestProtocol[];
    channelById: Record<string, AdminModelChannel>;
    token: string;
    refreshCapabilityDefaults: (protocol: string, capability: string, modelKey?: string) => void;
    onClose: () => void;
    onDelete: () => void;
    onTestModel: () => void;
    onSave: () => void;
};

/** 管理端模型编辑/新建弹窗：基本信息、能力参数与积分定价三页签。 */
export function ChannelModelEditorModal({
    open, saving, editing, form, channels, capabilitySection, setCapabilitySection, capabilityNeedsReview,
    watchedCapability, watchedProtocol, watchedReferenceVideoBilling, watchedCapabilityConfigText, watchedProviderModelKey,
    protocolReleases, protocolReleaseOptions, bindableProtocols, protocolLoading, protocolError, requestProtocols, channelById, token,
    refreshCapabilityDefaults, onClose, onDelete, onTestModel, onSave,
}: ChannelModelEditorModalProps) {
    const { modal } = App.useApp();
    const watchedPriceCurrency = Form.useWatch("priceCurrency", form) || "credits";
    const watchedChannelId = Form.useWatch("channelId", form);
    const watchedModelKey = Form.useWatch("modelKey", form);
    const watchedTiers = Form.useWatch("tiers", form);
    const [protocolSuggestion, setProtocolSuggestion] = useState<Awaited<ReturnType<typeof fetchAdminChannelProtocolSuggestion>> | null>(null);

    const priceSelectorIssues = priceSelectorIssueMessages({
        capability: watchedCapability,
        capabilityConfig: parseCapabilityConfig(watchedCapabilityConfigText),
        tiers: watchedTiers || [],
    });

    useEffect(() => {
        if (!open || editing) {
            setProtocolSuggestion(null);
            return;
        }
        const channelId = String(watchedChannelId || "").trim();
        const upstream = String(watchedProviderModelKey || watchedModelKey || "").trim();
        const cap = String(watchedCapability || "").trim();
        if (!channelId || !upstream || !cap) {
            setProtocolSuggestion(null);
            return;
        }
        const controller = new AbortController();
        const timer = window.setTimeout(() => {
            fetchAdminChannelProtocolSuggestion(channelId, upstream, cap, controller.signal)
                .then((res) => {
                    if (!controller.signal.aborted) setProtocolSuggestion(res);
                })
                .catch(() => {
                    if (!controller.signal.aborted) setProtocolSuggestion(null);
                });
        }, 300);
        return () => {
            window.clearTimeout(timer);
            controller.abort();
        };
    }, [open, editing, watchedChannelId, watchedProviderModelKey, watchedModelKey, watchedCapability]);
    const handleSafeClose = () => {
        if (saving) return;
        if (form.isFieldsTouched()) {
            modal.confirm({
                title: "放弃未保存的修改？",
                content: "当前表单有未保存改动，关闭后将丢失。",
                okText: "放弃并关闭",
                okButtonProps: { danger: true },
                cancelText: "继续编辑",
                onOk: onClose,
            });
            return;
        }
        onClose();
    };
    const handleConfirmTest = () => {
        modal.confirm({
            title: "确认测试模型？",
            content: "测试将向上游供应商发送真实请求，可能产生费用，且不会保存当前未提交的修改。",
            okText: "继续测试",
            cancelText: "取消",
            onOk: () => onTestModel(),
        });
    };
    return (
            <Modal
                title={editing ? "编辑模型" : "新建模型"}
                open={open}
                centered
                width={1280}
                destroyOnHidden
                rootClassName="admin-model-editor-modal"
                maskClosable={!saving}
                keyboard={!saving}
                closable={!saving}
                onCancel={handleSafeClose}
                styles={{
                    container: { padding: 0, overflow: "hidden" },
                    body: { padding: 0, minHeight: 0, flex: 1 },
                    header: { margin: 0 },
                    footer: { margin: 0 },
                }}
                footer={
                    <Flex justify="space-between" align="center" gap={12} wrap="wrap">
                        <label className="admin-model-editor-footer-status">
                            <Form form={form} component={false}>
                                <Form.Item className="!mb-0" name="enabled" valuePropName="checked" rules={[{ required: true, message: "请选择启停状态" }]}>
                                    <Switch disabled={saving} />
                                </Form.Item>
                            </Form>
                            <span>
                                <strong>启用模型</strong>
                                <br />
                                <small>保存后生效</small>
                            </span>
                        </label>
                        <Space>
                            {editing ? (
                                <>
                                    <Button danger disabled={saving} onClick={onDelete}>
                                        删除
                                    </Button>
                                    <Button disabled={saving} onClick={handleConfirmTest}>
                                        测试模型
                                    </Button>
                                </>
                            ) : null}
                            <Button onClick={handleSafeClose} disabled={saving}>
                                取消
                            </Button>
                            <Tooltip title={priceSelectorIssues.length ? priceSelectorIssues[0] : undefined}>
                                <Button type="primary" loading={saving} disabled={saving || priceSelectorIssues.length > 0} onClick={onSave}>
                                    {editing ? "保存修改" : "创建模型"}
                                </Button>
                            </Tooltip>
                        </Space>
                    </Flex>
                }
            >
                <Form className="admin-model-editor-form" form={form} layout="vertical" disabled={saving}>
                    <Tabs
                        animated={false}
                        items={[
                            {
                                key: "identity",
                                label: "基本信息",
                                forceRender: true,
                                children: (
                                    <div className="admin-model-editor-tab-content">
                                        <section className="admin-model-editor-section">
                                            <SectionHeading title="模型身份" description="区分产品侧展示标识与上游实际调用 ID。" />
                                            <div className="admin-model-identity-grid is-three">
                                                {editing ? (
                                                    <Form.Item
                                                        label="产品模型标识"
                                                        tooltip="不同渠道使用相同标识时，创作端归为同一个产品模型。"
                                                    >
                                                        <Input value={editing.modelKey} disabled />
                                                    </Form.Item>
                                                ) : (
                                                    <>
                                                        <Form.Item name="channelId" label="所属渠道" rules={[{ required: true, message: "请选择渠道" }]}>
                                                            <Select options={channels.map((c) => ({ label: c.name, value: c.id }))} />
                                                        </Form.Item>
                                                        <Form.Item
                                                            name="modelKey"
                                                            label="产品模型标识"
                                                            rules={[{ required: true, message: "请填写模型键" }]}
                                                            tooltip="渠道内唯一；创建后不可修改。"
                                                        >
                                                            <Input placeholder="例如 happywan" />
                                                        </Form.Item>
                                                    </>
                                                )}
                                                <Form.Item
                                                    name="providerModelKey"
                                                    label="上游模型 ID"
                                                    tooltip="实际发送给供应商；留空时使用产品模型标识。价格档可配置独立上游 ID，命中时优先于此处。"
                                                >
                                                    <Input placeholder="留空则使用产品模型标识" />
                                                </Form.Item>
                                                <Form.Item
                                                    name="displayName"
                                                    label="模型展示名（一级目录）"
                                                    tooltip="创作端按展示名分组的一级目录；留空保存为「未分类」，不回落 modelKey。"
                                                    rules={[{ required: true, message: "必填" }]}
                                                >
                                                    <Input />
                                                </Form.Item>
                                            </div>
                                            <Form.Item name="sortOrder" hidden>
                                                <InputNumber />
                                            </Form.Item>
                                            <div className="admin-model-identity-grid is-three">
                                                <Form.Item name="channelLabel" label="渠道展示标签">
                                                    <Input placeholder="二级渠道选项中的短标签" />
                                                </Form.Item>
                                                <Form.Item name="icon" label="图标">
                                                    <ModelIconPicker />
                                                </Form.Item>
                                                <Form.Item name="capability" label="模型能力" rules={[{ required: true, message: "请选择能力" }]}>
                                                    <Select
                                                        options={capabilityOptions}
                                                        onChange={(value) => {
                                                            const capability = String(value);
                                                            let protocol = String(form.getFieldValue("protocol") || "");
                                                            const match = bindableProtocols.find((item) => item.providerId === protocol);
                                                            if (protocol && bindableProtocols.length > 0 && (!match || !bindableProtocolSupportsCapability(match, capability))) {
                                                                protocol = "";
                                                                form.setFieldValue("protocol", undefined);
                                                            }
                                                            refreshCapabilityDefaults(protocol, capability, editing?.modelKey);
                                                        }}
                                                    />
                                                </Form.Item>
                                            </div>
                                            <div className="admin-model-identity-grid is-two">
                                                <Form.Item name="tagLabels" label="展示标签">
                                                    <Select mode="tags" placeholder="输入后回车，最多 5 个" tokenSeparators={[","]} maxCount={5} />
                                                </Form.Item>
                                                <Form.Item name="tagColor" label="标签颜色">
                                                    <Select
                                                        options={CHANNEL_MODEL_TAG_COLORS.map((color) => ({ value: color, label: color }))}
                                                    />
                                                </Form.Item>
                                            </div>
                                            <Form.Item name="description" label="描述" rules={[{ max: 500, message: "最多 500 字" }]}>
                                                <Input.TextArea rows={3} maxLength={500} showCount />
                                            </Form.Item>
                                        </section>
                                        <section className="admin-model-editor-section">
                                            <SectionHeading title="能力与协议" description="能力决定合同字段；协议决定上游调用方式。" />
                                            <div className="admin-model-protocol-grid">
                                                {protocolReleases.length > 0 ? (
                                                    <Form.Item
                                                        name="protocolRelease"
                                                        label="插件发行版本"
                                                        tooltip="留空表示使用当前发行版"
                                                        extra="保存后绑定所选版本；未选择时使用当前发行版。"
                                                    >
                                                        <Select allowClear placeholder="当前发行版" options={protocolReleaseOptions} />
                                                    </Form.Item>
                                                ) : null}
                                                {!editing && protocolSuggestion && protocolSuggestion.source !== "none" ? (
                                                    <Alert
                                                        className="mb-2"
                                                        type={protocolSuggestion.source === "conflict" || protocolSuggestion.source === "invalid" ? "warning" : "info"}
                                                        showIcon
                                                        title={
                                                            protocolSuggestion.protocol
                                                                ? `推荐协议：${protocolSuggestion.protocol}`
                                                                : "检测到协议建议提示"
                                                        }
                                                        description={
                                                            <Flex align="center" justify="space-between" gap={8} wrap="wrap">
                                                                <span>
                                                                    {protocolSuggestion.reason ||
                                                                        (protocolSuggestion.candidates?.length
                                                                            ? `候选协议：${protocolSuggestion.candidates.join("、")}`
                                                                            : "根据渠道历史记录匹配。")}
                                                                </span>
                                                                {protocolSuggestion.protocol && watchedProtocol !== protocolSuggestion.protocol ? (
                                                                    <Button
                                                                        size="small"
                                                                        type="link"
                                                                        className="!px-0"
                                                                        onClick={() => {
                                                                            const target = protocolSuggestion.protocol!;
                                                                            form.setFieldValue("protocol", target);
                                                                            form.setFieldValue("protocolRelease", undefined);
                                                                            refreshCapabilityDefaults(target, watchedCapability, String(watchedProviderModelKey || watchedModelKey || "").trim());
                                                                        }}
                                                                    >
                                                                        采纳建议
                                                                    </Button>
                                                                ) : null}
                                                            </Flex>
                                                        }
                                                    />
                                                ) : null}
                                                <Form.Item className="admin-model-protocol-field" name="protocol" label="调用协议" rules={[{ required: true, message: "请选择协议" }]}>
                                                    <ProtocolBrowserField
                                                        capability={watchedCapability}
                                                        protocols={bindableProtocols}
                                                        requestProtocols={requestProtocols}
                                                        loading={protocolLoading}
                                                        error={protocolError}
                                                        disabled={saving}
                                                        onAfterChange={(protocol) => {
                                                            form.setFieldValue("protocolRelease", undefined);
                                                            if (!protocol) return;
                                                            refreshCapabilityDefaults(protocol, String(form.getFieldValue("capability") || "text"), editing?.modelKey);
                                                        }}
                                                    />
                                                </Form.Item>
                                            </div>
                                        </section>
                                    </div>
                                ),
                            },
                            {
                                key: "capability",
                                label: "能力与参数",
                                forceRender: true,
                                children: (
                                    <div className="admin-model-editor-tab-content">
                                        <Form.Item name="capabilityConfigText" hidden rules={[{ required: true, message: "必填" }]}>
                                            <Input.TextArea />
                                        </Form.Item>
                                        <Form.Item shouldUpdate={(prev, next) => prev.capabilityConfigText !== next.capabilityConfigText || prev.capability !== next.capability || prev.protocol !== next.protocol || prev.providerModelKey !== next.providerModelKey} noStyle>
                                            {() => {
                                                const capability = String(form.getFieldValue("capability") || "text");
                                                const protocol = String(form.getFieldValue("protocol") || "");
                                                if (capability === "audio" && !isWorkflowProviderProtocol(protocol)) {
                                                    return <Typography.Text type="secondary">音频模型不存能力合同；请配置调用协议与积分定价后启用。</Typography.Text>;
                                                }
                                                const providerModelKey = String(form.getFieldValue("providerModelKey") || "").trim();
                                                const channelId = String(form.getFieldValue("channelId") || editing?.channelId || "").trim();
                                                const bound = bindableProtocols.find((item) => item.providerId === protocol);
                                                return (
                                                    <>
                                                        <CapabilitySectionsBar
                                                            capability={capability}
                                                            view={capabilitySection}
                                                            onViewChange={setCapabilitySection}
                                                            protocolLabel={bound?.label}
                                                            protocolVersion={bound?.version}
                                                        />
                                                        <CapabilityConfigForm
                                                        section={capabilitySection}
                                                        capability={capability}
                                                        protocol={protocol}
                                                        modelKey={providerModelKey || editing?.modelKey}
                                                        token={token || ""}
                                                        valueText={form.getFieldValue("capabilityConfigText") || "{}"}
                                                        videoModes={bound?.videoModes}
                                                        videoOutputs={bound?.videoOutputs}
                                                        protocolImageParameters={manifestImageParametersFromProtocol(bound?.imageParameters)}
                                                        channelMediaTransport={channelById[channelId]?.mediaTransport}
                                                        onChangeText={(next) => form.setFieldValue("capabilityConfigText", next)}
                                                    />
                                                    </>
                                                );
                                            }}
                                        </Form.Item>
                                    </div>
                                ),
                            },
                            {
                                key: "pricing",
                                label: "积分定价",
                                forceRender: true,
                                children: (
                                    <div className="admin-model-editor-tab-content">
                                        {priceSelectorIssues.length ? (
                                            <Alert type="error" showIcon title="价档条件存在问题（请修正后再保存）" description={priceSelectorIssues[0]} />
                                        ) : null}
                                        {capabilityNeedsReview ? (
                                            <Alert
                                                type="warning"
                                                showIcon
                                                title="请核对定价"
                                                description="能力或协议已变更。请重新检查规格条件、计费方式和金额；不会自动转换价格单位。"
                                            />
                                        ) : null}
                                        <PricingTemplatePanel form={form} disabled={saving} />
                                        <section className="admin-model-editor-section">
                                            <SectionHeading title="用户积分价格" description="默认只需填写一个统一价格；需要区分规格时再添加价格档。" />
                                            <div className="admin-model-editor-field-grid">
                                                <Form.Item name="priceCurrency" label="计价货币" rules={[{ required: true }]}>
                                                    <Select options={currencyOptions} />
                                                </Form.Item>
                                                <Form.Item name="billingMode" label="默认计费" rules={[{ required: true }]}>
                                                    <Select options={billingModeOptions} />
                                                </Form.Item>
                                            </div>
                                            {watchedCapability === "video" ? (
                                                <Form.Item
                                                    name="referenceVideoBilling"
                                                    label="参考视频计费"
                                                    valuePropName="checked"
                                                    tooltip="开启后，按秒 / 视频 Token 档需另填带参考视频价格。"
                                                >
                                                    <Switch />
                                                </Form.Item>
                                            ) : null}
                                            <Form.List name="tiers">
                                                {(fields, { add, remove }) => (
                                                    <Space orientation="vertical" className="w-full" size="middle">
                                                        {fields.map((field) => (
                                                            <PriceTierFields
                                                                key={field.key}
                                                                field={field}
                                                                form={form}
                                                                capability={watchedCapability}
                                                                protocol={watchedProtocol}
                                                                priceCurrency={watchedPriceCurrency}
                                                                referenceVideoBilling={watchedReferenceVideoBilling}
                                                                capabilityConfig={parseCapabilityConfig(watchedCapabilityConfigText)}
                                                                modelUpstream={String(watchedProviderModelKey || "").trim()}
                                                                onRemove={() => remove(field.name)}
                                                            />
                                                        ))}
                                                        <Button type="dashed" block onClick={() => add(emptyTier(form.getFieldValue("billingMode") || "fixed_request"))}>
                                                            添加价格档
                                                        </Button>
                                                    </Space>
                                                )}
                                            </Form.List>
                                            <TokenPriceRulesEditor form={form} capability={watchedCapability} priceCurrency={watchedPriceCurrency} />
                                        </section>
                                    </div>
                                ),
                            },
                        ]}
                    />
                </Form>
            </Modal>
    );
}

function ProtocolBrowserField({
    value,
    onChange,
    onAfterChange,
    ...rest
}: {
    value?: string;
    onChange?: (value: string) => void;
    onAfterChange?: (value: string) => void;
    capability?: string;
    protocols: AdminChannelModelBindableProtocol[];
    requestProtocols?: RequestProtocol[];
    disabled?: boolean;
    loading?: boolean;
    error?: string;
}) {
    return (
        <ModelProtocolBrowser
            {...rest}
            value={value}
            onChange={(next) => {
                onChange?.(next);
                onAfterChange?.(next);
            }}
        />
    );
}
