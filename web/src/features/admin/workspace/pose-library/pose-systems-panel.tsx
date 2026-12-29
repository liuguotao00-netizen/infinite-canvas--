import { Button, Card, Collapse, Flex, Space, Tag, Typography, theme } from "antd";

import { isAdultPoseSystem } from "@/features/admin";
import type { AdminPoseLibrarySystem, PoseLibraryBulkAction } from "@/shared/types/pose-library";

type PoseSystemsPanelProps = {
    systems: AdminPoseLibrarySystem[];
    sourceNameMap: Map<string, string>;
    bulkBusyKey: string | null;
    onBulkAction: (action: PoseLibraryBulkAction, target: AdminPoseLibrarySystem) => void;
};

/** 可折叠「按体系管理」面板：展示各体系统计、成人向提醒徽标及批量启停/重同步/删除入口。 */
export function PoseSystemsPanel({
    systems,
    sourceNameMap,
    bulkBusyKey,
    onBulkAction,
}: PoseSystemsPanelProps) {
    const { token: antToken } = theme.useToken();

    if (systems.length === 0) return null;

    const totalCount = systems.reduce((sum, entry) => sum + entry.total, 0);
    const enabledCount = systems.reduce((sum, entry) => sum + entry.enabled, 0);

    return (
        <Card variant="borderless" size="small" styles={{ body: { padding: 0 } }}>
            <Collapse
                ghost
                items={[
                    {
                        key: "systems",
                        label: (
                            <Space size={8} wrap>
                                <Typography.Text strong>按体系管理</Typography.Text>
                                <Typography.Text type="secondary" className="!text-xs">
                                    {systems.length} 个体系 · 共 {totalCount} 条 · 已启用 {enabledCount} 条
                                </Typography.Text>
                            </Space>
                        ),
                        children: (
                            <div className="max-h-72 overflow-y-auto px-2 pb-2">
                                <Flex vertical gap={8}>
                                    {systems.map((entry) => {
                                        const rowKey = `${entry.sourceKey}:${entry.system}`;
                                        const busy = bulkBusyKey === rowKey;
                                        return (
                                            <Flex
                                                key={rowKey}
                                                align="center"
                                                justify="space-between"
                                                wrap="wrap"
                                                gap={10}
                                                className="rounded-lg px-3 py-2"
                                                style={{
                                                    border: `1px solid ${antToken.colorBorderSecondary}`,
                                                    background: antToken.colorBgContainer,
                                                }}
                                            >
                                                <Flex vertical gap={2} className="min-w-0 flex-1">
                                                    <Space size={6} wrap>
                                                        <Typography.Text strong>{entry.system}</Typography.Text>
                                                        {isAdultPoseSystem(entry.system) ? (
                                                            <Tag color="warning" className="!m-0">
                                                                成人向
                                                            </Tag>
                                                        ) : null}
                                                    </Space>
                                                    <Typography.Text type="secondary" className="!text-xs">
                                                        {sourceNameMap.get(entry.sourceKey) || entry.sourceKey} · 共 {entry.total} · 已同步{" "}
                                                        {entry.ready} · 待同步 {entry.pending} · 失败 {entry.failed} · 启用 {entry.enabled}
                                                    </Typography.Text>
                                                </Flex>
                                                <Space size={6} wrap>
                                                    <Button
                                                        size="small"
                                                        loading={busy}
                                                        disabled={entry.enabled === entry.total}
                                                        onClick={() => onBulkAction("enable", entry)}
                                                    >
                                                        全部启用
                                                    </Button>
                                                    <Button
                                                        size="small"
                                                        loading={busy}
                                                        disabled={entry.enabled === 0}
                                                        onClick={() => onBulkAction("disable", entry)}
                                                    >
                                                        全部停用
                                                    </Button>
                                                    {entry.sourceKey !== "custom" ? (
                                                        <Button
                                                            size="small"
                                                            loading={busy}
                                                            onClick={() => onBulkAction("resync", entry)}
                                                        >
                                                            重新同步
                                                        </Button>
                                                    ) : null}
                                                    <Button
                                                        size="small"
                                                        danger
                                                        loading={busy}
                                                        onClick={() => onBulkAction("delete", entry)}
                                                    >
                                                        删除体系
                                                    </Button>
                                                </Space>
                                            </Flex>
                                        );
                                    })}
                                </Flex>
                            </div>
                        ),
                    },
                ]}
            />
        </Card>
    );
}
