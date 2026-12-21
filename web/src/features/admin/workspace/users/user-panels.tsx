"use client";



import { App, Button, Card, Empty, Flex, Input, Progress, Spin, Table, Tag, Typography } from "antd";
import dayjs from "dayjs";

import { useMutation, useQueryClient } from "@tanstack/react-query";

import { formatStorageBytes } from "@/shared/lib/storage-format";
import { queryErrorMessage } from "@/shared/api/client";
import { revokeAdminUserStorageGrant, type AdminUserPublicGroup, type AdminUserStorageGrant, type AdminUserStorageMetrics, type AdminUserStorageSummary } from "@/features/admin";

import { useUserStore } from "@/shared/stores/use-user-store";
import { formatDateTime } from "@/features/admin/lib/format";

/** 管理端用户详情/存储面板：抽屉与扩容/撤销/调整入口独立于列表页。 */
export function errorText(error: unknown) {
    return queryErrorMessage(error, "加载失败");
}

export function maskPhone(phone?: string) {
    if (!phone) return "-";
    if (phone.length < 7) return phone;
    return `${phone.slice(0, 3)}****${phone.slice(-4)}`;
}

export function publicGroupOf(value: AdminUserPublicGroup | string | undefined) {
    if (!value || typeof value === "string") return undefined;
    return value;
}

function metricPercent(used: number, limit: number, unlimited?: boolean) {
    if (unlimited || limit <= 0) return 0;
    return Math.min(100, Math.round((used / limit) * 100));
}

function StorageMetricRow({ label, used, limit, unlimited, display, danger }: { label: string; used: number; limit: number; unlimited?: boolean; display: string; danger?: boolean }) {
    const percent = metricPercent(used, limit, unlimited);
    return (
        <Flex vertical gap={4}>
            <Flex justify="space-between" gap={12}>
                <Typography.Text>{label}</Typography.Text>
                <Typography.Text type="secondary" className="tabular-nums">
                    {display}
                </Typography.Text>
            </Flex>
            <Progress percent={unlimited || limit <= 0 ? 0 : percent} status={danger ? "exception" : "normal"} showInfo={false} size="small" />
        </Flex>
    );
}

function formatCount(value?: number) {
    return new Intl.NumberFormat("zh-CN").format(Number(value) || 0);
}

export function StorageMetricsPanel({ metrics, fallback }: { metrics?: AdminUserStorageMetrics | null; fallback?: AdminUserStorageSummary | null }) {
    const file = metrics?.file;
    const daily = metrics?.daily;
    const structured = metrics?.structured;
    const task = metrics?.task;
    if (!file && !fallback) return <Typography.Text type="secondary">暂无存储信息</Typography.Text>;

    const fileUsed = file?.used ?? fallback?.usedBytes ?? 0;
    const fileLimit = file?.limit ?? fallback?.totalBytes ?? 0;
    const fileUnlimited = file?.unlimited ?? fallback?.unlimited;
    const fileOver = file?.overLimit ?? fallback?.overLimit;
    const fileReadOnly = file?.readOnly ?? fallback?.readOnly;
    const fileLabel = file?.label || (fileReadOnly ? "资源与附件（只读）" : fileOver ? "资源与附件（超额宽限期）" : "资源与附件");

    const rows: Array<{ key: string; label: string; used: number; limit: number; unlimited?: boolean; display: string; danger?: boolean }> = [
        {
            key: "file",
            label: fileLabel,
            used: fileUsed,
            limit: fileLimit,
            unlimited: fileUnlimited,
            danger: Boolean(fileOver || fileReadOnly),
            display: `${formatStorageBytes(fileUsed)} / ${fileUnlimited || fileLimit <= 0 ? "不限" : formatStorageBytes(fileLimit)}`,
        },
    ];
    if (daily) {
        rows.push({
            key: "daily",
            label: daily.label || "今日上传（UTC）",
            used: daily.used || 0,
            limit: daily.limit || 0,
            display: `${formatStorageBytes(daily.used || 0)} / ${daily.limit ? formatStorageBytes(daily.limit) : "不限"}`,
            danger: Boolean(daily.limit && (daily.used || 0) > daily.limit),
        });
    }
    if (structured) {
        rows.push({
            key: "structured",
            label: structured.label || "画布与素材数据",
            used: structured.used || 0,
            limit: structured.limit || 0,
            display: `${formatStorageBytes(structured.used || 0)} / ${structured.limit ? formatStorageBytes(structured.limit) : "不限"}`,
            danger: Boolean(structured.limit && (structured.used || 0) > structured.limit),
        });
        rows.push({
            key: "canvasCount",
            label: "画布数量",
            used: structured.canvasCount || 0,
            limit: structured.canvasLimit || 0,
            display: `${formatCount(structured.canvasCount)} / ${structured.canvasLimit ? formatCount(structured.canvasLimit) : "不限"}`,
            danger: Boolean(structured.canvasLimit && (structured.canvasCount || 0) > structured.canvasLimit),
        });
        rows.push({
            key: "assetCount",
            label: "素材数量",
            used: structured.assetCount || 0,
            limit: structured.assetLimit || 0,
            display: `${formatCount(structured.assetCount)} / ${structured.assetLimit ? formatCount(structured.assetLimit) : "不限"}`,
            danger: Boolean(structured.assetLimit && (structured.assetCount || 0) > structured.assetLimit),
        });
    }
    if (task) {
        rows.push({
            key: "taskBytes",
            label: task.label || "任务数据",
            used: task.bytes || 0,
            limit: task.bytesLimit || 0,
            display: `${formatStorageBytes(task.bytes || 0)} / ${task.bytesLimit ? formatStorageBytes(task.bytesLimit) : "不限"}`,
            danger: Boolean(task.bytesLimit && (task.bytes || 0) > task.bytesLimit),
        });
        rows.push({
            key: "taskCount",
            label: "任务历史数量",
            used: task.count || 0,
            limit: task.countLimit || 0,
            display: `${formatCount(task.count)} / ${task.countLimit ? formatCount(task.countLimit) : "不限"}`,
            danger: Boolean(task.countLimit && (task.count || 0) > task.countLimit),
        });
    }

    return (
        <Flex vertical gap={12}>
            {rows.map(({ key, ...row }) => (
                <StorageMetricRow key={key} {...row} />
            ))}
            <Typography.Text type="secondary">
                基础 {formatStorageBytes(file?.base ?? fallback?.baseBytes ?? 0)} · 扩容 {formatStorageBytes(file?.granted ?? fallback?.grantedBytes ?? 0)}
                {(file?.nextExpiresAt || fallback?.nextExpiresAt) ? ` · 最近到期 ${formatDateTime(file?.nextExpiresAt || fallback?.nextExpiresAt)}` : ""}
                {(file?.overLimitSince || fallback?.overLimitSince) ? ` · 超额自 ${formatDateTime(file?.overLimitSince || fallback?.overLimitSince)}` : ""}
                {(file?.readOnlyAt || fallback?.readOnlyAt) ? ` · 只读于 ${formatDateTime(file?.readOnlyAt || fallback?.readOnlyAt)}` : ""}
            </Typography.Text>
        </Flex>
    );
}

function formatGrantDuration(days: number) {
    if (days <= 0) return "永久有效";
    if (days % 30 === 0) return `${days / 30}个月`;
    if (days % 7 === 0) return `${days / 7}周`;
    return `${days} 天`;
}

function grantSourceLabel(grant: AdminUserStorageGrant) {
    if (grant.productName) return grant.productName;
    if (grant.source === "admin") return "管理员赠送";
    if (grant.source === "payment") return "购买扩容";
    return grant.source || "扩容";
}

function grantActive(grant: AdminUserStorageGrant) {
    if (grant.revokedAt) return false;
    if (!grant.expiresAt) return true;
    return dayjs(grant.expiresAt).isAfter(dayjs());
}

export function UserStorageManagePanel({
    userId,
    storage,
    metrics,
    grants,
    loading,
}: {
    userId: string;
    storage?: AdminUserStorageSummary | null;
    metrics?: AdminUserStorageMetrics | null;
    grants: AdminUserStorageGrant[];
    loading: boolean;
}) {
    const { message, modal } = App.useApp();
    const token = useUserStore((state) => state.user?.id ?? "");
    const queryClient = useQueryClient();

    const invalidate = async () => {
        await queryClient.invalidateQueries({ queryKey: ["admin", "users", "storage", token, userId] });
        await queryClient.invalidateQueries({ queryKey: ["admin", "users", "detail", token, userId] });
    };

    const revokeMutation = useMutation({
        mutationFn: ({ grant, reason }: { grant: AdminUserStorageGrant; reason: string }) => revokeAdminUserStorageGrant( grant.id, reason),
        onSuccess: async () => {
            message.success("已撤销扩容");
            await invalidate();
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "撤销失败"),
    });

    const file = metrics?.file;
    const used = file?.used ?? storage?.usedBytes ?? 0;
    const total = file?.limit ?? storage?.totalBytes ?? 0;
    const unlimited = file?.unlimited ?? storage?.unlimited;
    const base = file?.base ?? storage?.baseBytes ?? 0;
    const granted = file?.granted ?? storage?.grantedBytes ?? 0;
    const overLimit = file?.overLimit ?? storage?.overLimit;
    const readOnly = file?.readOnly ?? storage?.readOnly;
    const percent = unlimited || total <= 0 ? 0 : Math.min(100, Math.round((used / total) * 100));

    const revoke = (grant: AdminUserStorageGrant) => {
        let reason = "";
        modal.confirm({
            title: `撤销 ${formatStorageBytes(grant.bytes)} 扩容？`,
            content: (
                <div>
                    <Typography.Paragraph type="secondary" style={{ marginBottom: 8 }}>
                        撤销后立即减少该用户的有效容量；如已用超出新容量，将进入 7 天宽限期后只读。
                    </Typography.Paragraph>
                    <Input.TextArea rows={3} maxLength={500} placeholder="撤销原因（必填），例如：线下退款" onChange={(event) => (reason = event.target.value)} />
                </div>
            ),
            okText: "撤销",
            okButtonProps: { danger: true },
            onOk: async () => {
                if (!reason.trim()) {
                    message.error("请填写撤销原因");
                    throw new Error("missing reason");
                }
                await revokeMutation.mutateAsync({ grant, reason: reason.trim() });
            },
        });
    };

    if (loading && !storage && !metrics) {
        return (
            <Flex justify="center" style={{ padding: 48 }}>
                <Spin />
            </Flex>
        );
    }

    return (
        <Flex vertical gap={16}>
            <div style={{ border: "1px solid var(--ant-color-border)", borderRadius: 8, padding: 16 }}>
                <Flex justify="space-between" gap={12} style={{ marginBottom: 4 }}>
                    <Typography.Text type="secondary">
                        基础 {formatStorageBytes(base)}
                        {granted > 0 ? ` + 扩容 ${formatStorageBytes(granted)}` : ""}
                    </Typography.Text>
                    <Typography.Text className="tabular-nums">
                        {formatStorageBytes(used)} / {unlimited || total <= 0 ? "不限" : formatStorageBytes(total)}
                    </Typography.Text>
                </Flex>
                <Progress percent={unlimited || total <= 0 ? 0 : percent} size="small" showInfo={false} status={overLimit || readOnly ? "exception" : "normal"} />
                {readOnly ? (
                    <Typography.Text type="danger" style={{ fontSize: 12 }}>
                        已超额且宽限期结束，当前只读
                    </Typography.Text>
                ) : overLimit ? (
                    <Typography.Text type="danger" style={{ fontSize: 12 }}>
                        已超额，宽限期内可继续使用
                    </Typography.Text>
                ) : null}
            </div>

            <Table<AdminUserStorageGrant>
                rowKey="id"
                size="small"
                loading={loading}
                dataSource={grants}
                pagination={false}
                locale={{ emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无扩容记录" /> }}
                scroll={{ x: 860 }}
                columns={[
                    { title: "生效时间", dataIndex: "startsAt", width: 150, render: (value: string) => formatDateTime(value) },
                    { title: "来源", key: "source", width: 140, ellipsis: true, render: (_, item) => grantSourceLabel(item) },
                    { title: "容量", dataIndex: "bytes", width: 100, align: "right", render: (value: number) => `+${formatStorageBytes(value)}` },
                    {
                        title: "有效期",
                        key: "duration",
                        width: 200,
                        render: (_, item) => (item.expiresAt ? `${formatGrantDuration(item.durationDays)} · ${formatDateTime(item.expiresAt)} 到期` : "永久有效"),
                    },
                    {
                        title: "状态",
                        key: "status",
                        width: 90,
                        render: (_, item) =>
                            item.revokedAt ? <Tag>已撤销</Tag> : grantActive(item) ? <Tag color="success">生效中</Tag> : <Tag>已到期</Tag>,
                    },
                    {
                        title: "备注",
                        key: "note",
                        ellipsis: true,
                        render: (_, item) => (item.revokeReason ? `撤销：${item.revokeReason}` : item.note || "--"),
                    },
                    {
                        title: "操作",
                        key: "actions",
                        width: 80,
                        align: "center",
                        render: (_, item) =>
                            !item.revokedAt && grantActive(item) ? (
                                <Button size="small" danger loading={revokeMutation.isPending} onClick={() => revoke(item)}>
                                    撤销
                                </Button>
                            ) : null,
                    },
                ]}
            />

            <Card size="small" title="分层指标" type="inner">
                <StorageMetricsPanel metrics={metrics} fallback={storage} />
            </Card>
        </Flex>
    );
}
