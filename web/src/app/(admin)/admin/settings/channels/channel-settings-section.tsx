"use client";

import { DeleteOutlined } from "@ant-design/icons";
import { Button, Space, Table, Tag, Typography } from "antd";
import type { FormInstance } from "antd";

import type { AdminSettings } from "@/services/api/admin";

import { formatChannelInventoryLabel, resolveChannelInventory } from "./channel-inventory";
import { ChannelEditorDrawer } from "./channel-editor-drawer";
import { ChannelTestModal } from "./channel-test-modal";
import type { ChannelSettingsState } from "./use-channel-settings";

export function ChannelSettingsSection({ state, form }: { state: ChannelSettingsState; form: FormInstance<AdminSettings> }) {
    const { channels, inventoryByChannelId, openChannelDrawer, openTestDialog, persistChannels } = state;

    return (
        <>
            <Table
                rowKey="_rowKey"
                pagination={false}
                dataSource={channels.map((channel, index) => ({ ...channel, _index: index, _rowKey: `${index}-${channel.name}-${channel.baseUrl}` }))}
                columns={[
                    { title: "名称", dataIndex: "name", render: (value) => value || "未命名渠道" },
                    {
                        title: "目录格式",
                        key: "kind",
                        width: 140,
                        render: (_, item) => <Tag>{item.apiFormat || "openai"} 目录</Tag>,
                    },
                    {
                        title: "状态",
                        dataIndex: "enabled",
                        width: 120,
                        render: (value) => <Tag color={value ? "success" : "default"}>{value ? "已启用" : "已停用"}</Tag>,
                    },
                    {
                        title: "模型",
                        key: "models",
                        render: (_value: string[], item) => {
                            const inventory = resolveChannelInventory(inventoryByChannelId, item);
                            if (inventory.total > 0) {
                                return <Typography.Text>{formatChannelInventoryLabel(inventory)}</Typography.Text>;
                            }
                            return <Typography.Text type="secondary">尚无库存，请在渠道编辑里拉取目录</Typography.Text>;
                        },
                    },
                    { title: "超时", dataIndex: "timeout", width: 96, render: (value) => `${value || 600}s` },
                    {
                        title: "操作",
                        key: "actions",
                        width: 220,
                        render: (_, item) => (
                            <Space size={4}>
                                <Button size="small" onClick={() => openTestDialog(item._index)}>
                                    测试
                                </Button>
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
