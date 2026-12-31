import { useMutation } from "@tanstack/react-query";
import { Activity, ChevronDown, Download, Plus, RefreshCw, Upload } from "lucide-react";
import { Alert, App, Button, Dropdown, Flex, Input, Modal, Space, Typography } from "antd";
import type { MenuProps } from "antd";
import type { ChangeEvent } from "react";

import { runAdminChannelMonitor } from "@/features/admin/services/gateway-policy";
import { queryErrorMessage } from "@/shared/api/client";

import { ChannelSettingsSection } from "./channel-settings-section";
import { useChannelSettings } from "./use-channel-settings";

export function ChannelSettingsView() {
    const { message } = App.useApp();
    const channels = useChannelSettings();
    const monitorMutation = useMutation({
        mutationFn: () => runAdminChannelMonitor("probe"),
        onSuccess: (summary) => {
            void channels.loadSettings();
            message.success(
                `巡检完成：${summary.channelsCount} 渠道 · 探活 ${summary.probedKeys} 密钥（恢复 ${summary.recoveredKeys} / 停用 ${summary.disabledKeys}）`,
            );
        },
        onError: (err) => message.error(queryErrorMessage(err, "全站巡检失败")),
    });

    const handleFileSelect = async (event: ChangeEvent<HTMLInputElement>) => {
        const file = event.target.files?.[0];
        event.target.value = "";
        if (!file) return;
        const text = await file.text();
        channels.setImportJsonText(text);
    };

    return (
        <Flex vertical gap={16}>
            {channels.loadError ? (
                <Alert
                    type="error"
                    showIcon
                    title="读取渠道列表失败"
                    description={channels.loadError}
                    action={
                        <Button size="small" onClick={() => void channels.loadSettings()}>
                            重试
                        </Button>
                    }
                />
            ) : null}
            <Flex justify="space-between" align="center" gap={12} wrap>
                <Typography.Text type="secondary" className="text-xs">
                    点击「密钥池」或「模型库存」可直达对应运维标签；导出/导入均不含敏感密钥且按增量合并。
                </Typography.Text>
                <Space wrap>
                    <Button
                        icon={<RefreshCw size={14} />}
                        loading={channels.isLoading}
                        onClick={() => void channels.loadSettings()}
                    >
                        刷新
                    </Button>
                    <Button
                        icon={<Activity size={14} />}
                        loading={monitorMutation.isPending}
                        disabled={channels.channels.length === 0}
                        onClick={() => monitorMutation.mutate()}
                    >
                        全站探活巡检
                    </Button>
                    <Dropdown
                        trigger={["click"]}
                        menu={{
                            items: [
                                {
                                    key: "import",
                                    label: "导入渠道 JSON",
                                    icon: <Upload size={13} />,
                                    onClick: () => {
                                        channels.setLastImportResult(null);
                                        channels.setImportJsonText("");
                                        channels.setIsImportModalOpen(true);
                                    },
                                },
                                {
                                    key: "export",
                                    label: "导出全部（无密钥）",
                                    icon: <Download size={13} />,
                                    disabled: channels.channels.length === 0 || channels.isExporting,
                                    onClick: () => void channels.exportChannels().catch(() => undefined),
                                },
                            ] as MenuProps["items"],
                        }}
                    >
                        <Button loading={channels.isExporting}>
                            导入 / 导出 <ChevronDown size={13} />
                        </Button>
                    </Dropdown>
                    <Button type="primary" icon={<Plus size={14} />} onClick={() => channels.openChannelDrawer(null)}>
                        新增渠道
                    </Button>
                </Space>
            </Flex>

            <ChannelSettingsSection state={channels} />

            <Modal
                title="安全增量导入渠道 JSON"
                open={channels.isImportModalOpen}
                width={680}
                onCancel={() => channels.setIsImportModalOpen(false)}
                okText="开始导入"
                cancelText="关闭"
                confirmLoading={channels.isImporting}
                okButtonProps={{ disabled: !channels.importJsonText.trim() }}
                onOk={() => void channels.importChannels(channels.importJsonText).catch(() => undefined)}
                destroyOnHidden
            >
                <Flex vertical gap={12}>
                    <Alert
                        type="info"
                        showIcon
                        title="增量合并，不清空未提及渠道"
                        description="同名渠道仅更新地址与非敏感配置（保留目标环境密钥）；新渠道默认停用，请导入后手动补齐 API Key。"
                    />
                    <Flex align="center" gap={8}>
                        <label className="inline-flex cursor-pointer items-center gap-1.5 rounded border border-border px-3 py-1.5 text-xs hover:bg-muted/40">
                            <Upload size={13} />
                            <span>选择导出 JSON 文件</span>
                            <input type="file" accept="application/json,.json" className="hidden" onChange={(e) => void handleFileSelect(e)} />
                        </label>
                        <Typography.Text type="secondary" className="text-xs">
                            或直接粘贴导出文件内容
                        </Typography.Text>
                    </Flex>
                    <Input.TextArea
                        rows={10}
                        value={channels.importJsonText}
                        onChange={(event) => channels.setImportJsonText(event.target.value)}
                        placeholder='{"format":"mfncanvas.system-channels","version":1,"channels":[...]}'
                        className="font-mono text-xs"
                    />
                    {channels.lastImportResult ? (
                        <Alert
                            type={
                                channels.lastImportResult.errors.length || (channels.lastImportResult.warnings?.length || 0) > 0
                                    ? "warning"
                                    : "success"
                            }
                            showIcon
                            title={`新增 ${channels.lastImportResult.createdChannels.length} 个渠道 · 更新 ${channels.lastImportResult.updatedChannels.length} 个渠道 · 同步 ${channels.lastImportResult.savedModels} 个模型`}
                            description={
                                channels.lastImportResult.warnings?.length || channels.lastImportResult.errors.length ? (
                                    <div className="space-y-2 text-xs">
                                        {channels.lastImportResult.warnings?.length ? (
                                            <div>
                                                <div className="font-medium">警告（{channels.lastImportResult.warnings.length}）：</div>
                                                <ul className="m-0 list-disc pl-4">
                                                    {channels.lastImportResult.warnings.map((warnText, idx) => (
                                                        <li key={idx}>{warnText}</li>
                                                    ))}
                                                </ul>
                                            </div>
                                        ) : null}
                                        {channels.lastImportResult.errors.length ? (
                                            <div>
                                                <div className="font-medium">错误（{channels.lastImportResult.errors.length}）：</div>
                                                <ul className="m-0 list-disc pl-4">
                                                    {channels.lastImportResult.errors.map((errText, idx) => (
                                                        <li key={idx}>{errText}</li>
                                                    ))}
                                                </ul>
                                            </div>
                                        ) : null}
                                    </div>
                                ) : undefined
                            }
                        />
                    ) : null}
                </Flex>
            </Modal>
        </Flex>
    );
}
