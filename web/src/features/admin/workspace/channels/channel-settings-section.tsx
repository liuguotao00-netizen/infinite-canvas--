import { Copy, Download, Trash2 } from "lucide-react";
import { Button, Popconfirm, Space, Table, Tag, Tooltip, Typography } from "antd";

import { ChannelModelSelectorModal } from "@/features/admin/components/channel-model-selector-modal";

import { formatChannelInventoryLabel, resolveChannelInventory } from "./channel-inventory";
import { ChannelEditorDrawer } from "./channel-editor-drawer";
import { ChannelTestModal } from "./channel-test-modal";
import type { ChannelSettingsState } from "./use-channel-settings";

export function ChannelSettingsSection({ state }: { state: ChannelSettingsState }) {
    const {
        channels,
        inventoryByChannelId,
        isDeleting,
        isDuplicating,
        isModelSelectorOpen,
        modelSelectorChannel,
        fetchedCatalogModelIds,
        catalogDiff,
        existingImportKeys,
        openChannelDrawer,
        openChannelModelSelector,
        closeChannelModelSelector,
        confirmChannelModelSelector,
        fetchChannelModelList,
        openTestDialog,
        deleteChannel,
        duplicateChannel,
    } = state;

    return (
        <>
            <Table
                rowKey="id"
                pagination={false}
                dataSource={channels.map((channel, index) => ({ ...channel, _index: index }))}
                columns={[
                    {
                        title: "名称",
                        dataIndex: "name",
                        render: (value, item) => (
                            <Space size={6} wrap>
                                <span className="font-medium">{value || "未命名渠道"}</span>
                                {item.hasApiKey ? <Tag color="blue">已配密钥</Tag> : <Tag color="warning">未配密钥</Tag>}
                                {item.bridgeId ? <Tag>Bridge</Tag> : null}
                            </Space>
                        ),
                    },
                    {
                        title: "目录格式",
                        key: "kind",
                        width: 132,
                        render: (_, item) => <Tag>{item.apiFormat || "openai"} 目录</Tag>,
                    },
                    {
                        title: "状态",
                        dataIndex: "enabled",
                        width: 100,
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
                            return <Typography.Text type="secondary">尚无库存，点击「导入模型」拉取目录</Typography.Text>;
                        },
                    },
                    { title: "超时", dataIndex: "timeout", width: 88, render: (value) => `${value || 600}s` },
                    {
                        title: "操作",
                        key: "actions",
                        width: 340,
                        render: (_, item) => (
                            <Space size={4}>
                                <Button size="small" icon={<Download size={13} />} onClick={() => openChannelModelSelector(item.id)}>
                                    导入模型
                                </Button>
                                <Button size="small" onClick={() => openTestDialog(item._index)}>
                                    测试
                                </Button>
                                <Button size="small" onClick={() => openChannelDrawer(item._index)}>
                                    编辑
                                </Button>
                                <Tooltip title="深拷贝该渠道及模型/价档配置（不复制密钥）">
                                    <Button
                                        size="small"
                                        icon={<Copy size={13} />}
                                        loading={isDuplicating}
                                        onClick={() => void duplicateChannel(item.id).catch(() => undefined)}
                                    >
                                        克隆
                                    </Button>
                                </Tooltip>
                                <Popconfirm
                                    title="确认删除该渠道？"
                                    description="将软删本渠道、清空加密密钥并仅下线本渠道下的模型，不会影响其他渠道。"
                                    okText="确认删除"
                                    cancelText="取消"
                                    okButtonProps={{ danger: true, loading: isDeleting }}
                                    onConfirm={() => void deleteChannel(item.id).catch(() => undefined)}
                                >
                                    <Button danger size="small" icon={<Trash2 size={14} />} aria-label={`删除渠道 ${item.name}`} />
                                </Popconfirm>
                            </Space>
                        ),
                    },
                ]}
            />
            <ChannelEditorDrawer state={state} />
            <ChannelTestModal state={state} />
            {isModelSelectorOpen && modelSelectorChannel ? (
                <ChannelModelSelectorModal
                    channel={modelSelectorChannel}
                    models={modelSelectorChannel.models || []}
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
