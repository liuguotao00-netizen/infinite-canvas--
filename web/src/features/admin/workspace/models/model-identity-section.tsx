import { Alert, Button, Drawer, Flex, Form, Input, Select, type FormInstance } from "antd";
import { ArrowLeftRight } from "lucide-react";
import { memo } from "react";

import { bindableProtocolSupportsCapability } from "@/features/admin/lib/channel-model-protocol-options";
import type { RequestProtocol } from "@/features/admin/services/api/request-protocols";
import {
    CHANNEL_MODEL_TAG_COLORS,
    type AdminChannelModelBindableProtocol,
    type AdminChannelModelDetail,
    type fetchAdminChannelProtocolSuggestion,
} from "@/features/admin/services/channel-models";
import type { EditorForm } from "@/features/admin/types/admin-model-editor";
import { AdminProtocolIcon } from "@/features/admin/components/admin-protocol-icon";
import { ModelIconPicker } from "@/shared/components/workbench/model-logo";

import { capabilityOptions } from "./model-page-utils";
import { ModelProtocolBrowser } from "./model-protocol-browser";

type ModelIdentitySectionProps = {
    form: FormInstance<EditorForm>;
    isCreate: boolean;
    saving: boolean;
    detail?: AdminChannelModelDetail;
    channels: Array<{ id: string; name: string }>;
    watchedCapability: string;
    watchedProtocol: string;
    watchedProviderModelKey: string;
    watchedModelKey: string;
    boundProtocol?: AdminChannelModelBindableProtocol;
    bindableProtocols: AdminChannelModelBindableProtocol[];
    requestProtocols: RequestProtocol[];
    protocolLoading: boolean;
    protocolError: string;
    protocolReleaseOptions: Array<{ value: string; label: string }>;
    protocolSuggestion: Awaited<ReturnType<typeof fetchAdminChannelProtocolSuggestion>> | null;
    protocolDrawerOpen: boolean;
    setProtocolDrawerOpen: (open: boolean) => void;
    refreshCapabilityDefaults: (protocol: string, capability: string, modelKey?: string) => void;
};

/** 区块 1：基础身份 + 内嵌调用协议摘要条 + 按需抽屉式协议选择器。 */
export const ModelIdentitySection = memo(function ModelIdentitySection({
    form,
    isCreate,
    saving,
    detail,
    channels,
    watchedCapability,
    watchedProtocol,
    watchedProviderModelKey,
    watchedModelKey,
    boundProtocol,
    bindableProtocols,
    requestProtocols,
    protocolLoading,
    protocolError,
    protocolReleaseOptions,
    protocolSuggestion,
    protocolDrawerOpen,
    setProtocolDrawerOpen,
    refreshCapabilityDefaults,
}: ModelIdentitySectionProps) {
    return (
        <section id="sec-identity" className="amd-panel" data-sec="identity">
            <div className="amd-panel-head">
                <h2 className="amd-panel-title">基础身份</h2>
            </div>
            <div className="amd-panel-body">
                <div className="amd-form-grid-4">
                    {isCreate ? (
                        <Form.Item name="channelId" label="所属渠道" rules={[{ required: true, message: "请选择渠道" }]}>
                            <Select
                                showSearch
                                optionFilterProp="label"
                                options={channels.map((c) => ({ label: c.name, value: c.id }))}
                            />
                        </Form.Item>
                    ) : null}
                    <Form.Item
                        name="displayName"
                        label="模型展示名"
                        tooltip="创作端按展示名分组的一级目录；留空保存为「未分类」"
                        rules={[{ required: true, message: "必填" }]}
                    >
                        <Input />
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
                                refreshCapabilityDefaults(protocol, capability, detail?.modelKey);
                            }}
                        />
                    </Form.Item>
                    {isCreate ? (
                        <Form.Item
                            name="modelKey"
                            label="产品模型标识（modelKey）"
                            rules={[{ required: true, message: "请填写模型标识" }]}
                            tooltip="渠道内唯一；创建后不可修改；不同渠道同标识归为同一产品模型"
                        >
                            <Input placeholder="例如 seedream-4.5" />
                        </Form.Item>
                    ) : (
                        <Form.Item
                            label="产品模型标识（modelKey）"
                            tooltip="创建后不可修改；不同渠道同标识归为同一产品模型"
                        >
                            <Input value={detail?.modelKey} disabled className="amd-mono" />
                        </Form.Item>
                    )}
                    <Form.Item
                        name="providerModelKey"
                        label="上游模型 ID（providerModelKey）"
                        tooltip="实际发给供应商的 model 字段；留空沿用 modelKey；价格档独立 ID 优先"
                    >
                        <Input placeholder="留空则使用产品模型标识" className="amd-mono" />
                    </Form.Item>
                    <Form.Item name="channelLabel" label="渠道展示标签">
                        <Input placeholder="二级渠道短标签" />
                    </Form.Item>
                    <Form.Item name="icon" label="图标">
                        <ModelIconPicker />
                    </Form.Item>
                    <Form.Item name="tagColor" label="标签颜色">
                        <Select options={CHANNEL_MODEL_TAG_COLORS.map((c) => ({ value: c, label: c }))} />
                    </Form.Item>
                    <Form.Item name="tagLabels" label="展示标签">
                        <Select mode="tags" placeholder="输入后回车，最多 5 个" tokenSeparators={[","]} maxCount={5} />
                    </Form.Item>
                </div>
                <Form.Item name="description" label="描述" rules={[{ max: 500, message: "最多 500 字" }]} className="!mb-0">
                    <Input.TextArea rows={2} maxLength={500} showCount />
                </Form.Item>
            </div>

            {isCreate && protocolSuggestion && protocolSuggestion.source !== "none" ? (
                <div className="px-5 pb-3">
                    <Alert
                        type={protocolSuggestion.source === "conflict" || protocolSuggestion.source === "invalid" ? "warning" : "info"}
                        showIcon
                        title={protocolSuggestion.protocol ? `推荐协议：${protocolSuggestion.protocol}` : "检测到协议建议提示"}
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
                                        type="primary"
                                        onClick={() => {
                                            const target = protocolSuggestion.protocol!;
                                            form.setFieldValue("protocol", target);
                                            form.setFieldValue("protocolRelease", undefined);
                                            setProtocolDrawerOpen(false);
                                            refreshCapabilityDefaults(target, watchedCapability, String(watchedProviderModelKey || watchedModelKey || "").trim());
                                        }}
                                    >
                                        采纳建议
                                    </Button>
                                ) : null}
                            </Flex>
                        }
                    />
                </div>
            ) : null}

            <div className="amd-proto-bar">
                <div className="flex min-w-0 items-center gap-2.5">
                    {watchedProtocol ? (
                        <AdminProtocolIcon id={watchedProtocol} name={boundProtocol?.label} author={boundProtocol?.pluginId} size="md" />
                    ) : null}
                    <div className="min-w-0">
                        <div className="text-xs text-neutral-500 dark:text-neutral-400">调用协议</div>
                        <div className="mt-0.5 text-[13.5px] font-medium">
                            {watchedProtocol ? (
                                <>
                                    {boundProtocol?.label || watchedProtocol}
                                    <span className="ml-2 text-xs font-normal text-neutral-500 amd-mono">
                                        {watchedProtocol}
                                        {boundProtocol?.version ? ` · v${boundProtocol.version}` : ""}
                                    </span>
                                </>
                            ) : (
                                <span className="text-amber-500">尚未绑定调用协议</span>
                            )}
                        </div>
                    </div>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                    {watchedProtocol && protocolReleaseOptions.length > 0 ? (
                        <Form.Item name="protocolRelease" className="!mb-0" style={{ width: 220 }}>
                            <Select size="small" allowClear placeholder="跟随当前发行版" options={protocolReleaseOptions} />
                        </Form.Item>
                    ) : null}
                    <Button
                        size="small"
                        type={watchedProtocol ? "default" : "primary"}
                        icon={<ArrowLeftRight size={13} />}
                        onClick={() => setProtocolDrawerOpen(true)}
                    >
                        {watchedProtocol ? "更换协议" : "选择协议"}
                    </Button>
                </div>
            </div>

            <Drawer
                title="选择调用协议"
                destroyOnHidden
                open={protocolDrawerOpen}
                width={780}
                onClose={() => setProtocolDrawerOpen(false)}
                footer={
                    <div className="flex justify-end">
                        <Button onClick={() => setProtocolDrawerOpen(false)}>关闭</Button>
                    </div>
                }
            >
                {protocolDrawerOpen ? (
                    <ModelProtocolBrowser
                        capability={watchedCapability}
                        protocols={bindableProtocols}
                        requestProtocols={requestProtocols}
                        value={watchedProtocol}
                        loading={protocolLoading}
                        error={protocolError}
                        disabled={saving}
                        inDrawer
                        onChange={(next) => {
                            form.setFieldValue("protocol", next);
                            form.setFieldValue("protocolRelease", undefined);
                            if (next) {
                                setProtocolDrawerOpen(false);
                                refreshCapabilityDefaults(next, watchedCapability, detail?.modelKey);
                            }
                        }}
                    />
                ) : null}
            </Drawer>
        </section>
    );
});
