import { Pencil, Trash2 } from "lucide-react";
import type { ProColumns } from "@ant-design/pro-components";
import { Button, Switch, Tag } from "antd";
import type { AdminChannelModelHealth, AdminChannelModelListItem } from "@/features/admin/services/channel-models";
import { capabilityOptions, formatRate, healthKey } from "./model-page-utils";
import { ChannelModelIdentity } from "./channel-model-identity";

/** 管理端模型表格列定义：健康度、启停、编辑与删除入口。 */
export function buildChannelModelColumns(input: {
    healthMap: Map<string, AdminChannelModelHealth>;
    onEdit: (row: AdminChannelModelListItem) => void;
    onDelete: (row: AdminChannelModelListItem) => void;
    onToggleEnabled: (row: AdminChannelModelListItem, enabled: boolean) => void;
}): ProColumns<AdminChannelModelListItem>[] {
    const { healthMap, onEdit, onDelete, onToggleEnabled } = input;
    return [
        { title: "渠道", dataIndex: "channelName", ellipsis: true, width: 120 },
        {
            title: "模型",
            dataIndex: "modelKey",
            ellipsis: true,
            width: 280,
            render: (_, row) => <ChannelModelIdentity item={row} />,
        },
        {
            title: "能力",
            dataIndex: "capability",
            width: 80,
            render: (_, row) => capabilityOptions.find((item) => item.value === row.capability)?.label || row.capability || "—",
        },
        { title: "协议", dataIndex: "protocol", width: 140, ellipsis: true, render: (_, row) => row.protocol || "—" },
        {
            title: "模型启停",
            width: 90,
            render: (_, row) => <Switch size="small" checked={row.enabled} onChange={(checked) => onToggleEnabled(row, checked)} />,
        },
        {
            title: "渠道启用",
            width: 96,
            render: (_, row) => (row.channelEnabled ? <Tag color="success">是</Tag> : <Tag>停用</Tag>),
        },
        {
            title: "24h 成功率",
            width: 120,
            render: (_, row) => {
                const health = healthMap.get(healthKey(row.channelId, row.modelKey));
                if (!health || health.successRate24h == null) return "—";
                const tone = health.successRate24h < 0.8 ? "error" : "success";
                return (
                    <Tag color={tone}>
                        {formatRate(health.successRate24h)} · {health.requests24h}
                    </Tag>
                );
            },
        },
        {
            title: "操作",
            width: 148,
            valueType: "option",
            render: (_, row) => [
                <Button key="edit" type="link" size="small" className="!px-1" icon={<Pencil size={13} />} onClick={() => onEdit(row)}>
                    编辑
                </Button>,
                <Button key="delete" type="link" size="small" danger className="!px-1" icon={<Trash2 size={13} />} onClick={() => onDelete(row)}>
                    删除
                </Button>,
            ],
        },
    ];
}
