"use client";

import { DeleteOutlined } from "@ant-design/icons";
import { Button, Space, Table, Tag, Typography } from "antd";
import type { FormInstance } from "antd";

import { modelSummary } from "@/components/admin-settings/settings-normalize";
import { isWorkflowProtocol } from "@/lib/model-channel";
import type { AdminSettings } from "@/services/api/admin";

import { ChannelEditorDrawer } from "./channel-editor-drawer";
import { ChannelTestModal } from "./channel-test-modal";
import type { ChannelSettingsState } from "./use-channel-settings";

export function ChannelSettingsSection({ state, form }: { state: ChannelSettingsState; form: FormInstance<AdminSettings> }) {
    const { channels, openChannelDrawer, openTestDialog, persistChannels } = state;

    return (
        <>
            <Table
                rowKey="_rowKey"
                pagination={false}
                dataSource={channels.map((channel, index) => ({ ...channel, _index: index, _rowKey: `${index}-${channel.name}-${channel.baseUrl}` }))}
                columns={[
                    { title: "名称", dataIndex: "name", render: (value) => value || "未命名渠道" },
                    { title: "协议", dataIndex: "protocol", width: 96, render: (value) => <Tag>{value || "openai"}</Tag> },
                    {
                        title: "状态",
                        dataIndex: "enabled",
                        width: 120,
                        render: (value, item) =>
                            isWorkflowProtocol(item.protocol) ? (
                                <Tag>{`启用 ${(item.workflows || []).filter((entry) => entry.enabled).length} / ${(item.workflows || []).length} 条`}</Tag>
                            ) : (
                                <Tag color={value ? "success" : "default"}>{value ? "已启用" : "已停用"}</Tag>
                            ),
                    },
                    {
                        title: "模型",
                        dataIndex: "models",
                        render: (value: string[], item) => (
                            <Typography.Text ellipsis style={{ maxWidth: 360 }}>
                                {isWorkflowProtocol(item.protocol) ? (item.workflows || []).map((entry) => entry.title || entry.workflowId).join("、") || "未配置工作流" : modelSummary(value || [])}
                            </Typography.Text>
                        ),
                    },
                    { title: "权重", dataIndex: "weight", width: 88 },
                    { title: "超时", dataIndex: "timeout", width: 96, render: (value) => `${value || 600}s` },
                    {
                        title: "操作",
                        key: "actions",
                        width: 220,
                        render: (_, item) => (
                            <Space size={4}>
                                {!isWorkflowProtocol(item.protocol) ? (
                                    <Button size="small" onClick={() => openTestDialog(item._index)}>
                                        测试
                                    </Button>
                                ) : null}
                                <Button size="small" onClick={() => openChannelDrawer(item._index)}>
                                    编辑
                                </Button>
                                <Button
                                    danger
                                    size="small"
                                    icon={<DeleteOutlined />}
                                    onClick={() => {
                                        const nextChannels = [...channels];
                                        nextChannels.splice(item._index, 1);
                                        void persistChannels(nextChannels);
                                    }}
                                />
                            </Space>
                        ),
                    },
                ]}
            />
            <ChannelEditorDrawer state={state} form={form} />
            <ChannelTestModal state={state} />
        </>
    );
}
