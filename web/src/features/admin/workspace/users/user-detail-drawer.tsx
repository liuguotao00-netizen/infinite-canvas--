import { Zap } from "lucide-react";

import { Alert, Button, Card, Col, Descriptions, Drawer, Flex, Row, Space, Spin, Table, Tabs, Tag, Tooltip, Typography } from "antd";

import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";


import { adminPoolAvailableCredits, adminUserCreditAccount, creditLogAmount, fetchAdminUserAuditEvents, fetchAdminUserDetail, fetchAdminUserLedger, fetchAdminUserStorage, fetchAdminUserTasks, formatAdminCredits, microToCredits, type AdminCreditLog, type AdminUser, type AdminUserDetailErrors, type AdminUserGroup, type AdminUserTask } from "@/features/admin";
import { billingLogSummary, creditLogTypeLabels, formatMicroCredits } from "@/shared/lib/credit-ledger";
import { useUserStore } from "@/shared/stores/use-user-store";
import { StorageMetricsPanel, UserStorageManagePanel, errorText, maskPhone, publicGroupOf } from "./user-panels";
import { groupLabel, poolColor } from "./user-formatters";
import { formatDateTime } from "@/features/admin/lib/format";
import { getAuditActionMeta, shortAuditId, summarizeAuditEventHighlights } from "../audit-events/audit-event-format";

/** 用户详情外围分区错误标签，键与后端 AdminUserDetailErrors 一致。 */
const DETAIL_ERROR_LABELS: Record<keyof AdminUserDetailErrors, string> = {
    storage: "存储空间",
    ledger: "算力流水",
    tasks: "生成任务",
    apiCalls: "上游请求",
    audit: "管理操作",
    recharge: "充值订单",
};
type DetailErrorKey = keyof AdminUserDetailErrors;
const DETAIL_ERROR_KEYS = Object.keys(DETAIL_ERROR_LABELS) as DetailErrorKey[];

/** 管理端用户详情抽屉：按 Tab 懒加载存储、流水、任务与审计事件。 */
export function UserDetailDrawer({ user, groups, onClose, onAdjust }: { user: AdminUser | null; groups: AdminUserGroup[]; onClose: () => void; onAdjust: () => void }) {
    const token = useUserStore((state) => state.user?.id ?? "");
    const userId = user?.id || "";
    const [tab, setTab] = useState("overview");
    const [ledgerPage, setLedgerPage] = useState(1);
    const [auditPage, setAuditPage] = useState(1);
    const pageSize = 20;

    useEffect(() => {
        setTab("overview");
        setLedgerPage(1);
        setAuditPage(1);
    }, [userId]);

    const storageQuery = useQuery({
        queryKey: ["admin", "users", "storage", token, userId],
        queryFn: ({ signal }) => fetchAdminUserStorage( userId, signal),
        enabled: Boolean(token && userId && tab === "storage"),
    });
    const detailQuery = useQuery({
        queryKey: ["admin", "users", "detail", token, userId],
        queryFn: ({ signal }) => fetchAdminUserDetail( userId, signal),
        enabled: Boolean(token && userId),
    });
    const ledgerQuery = useQuery({
        queryKey: ["admin", "users", "ledger", token, userId, ledgerPage],
        queryFn: ({ signal }) => fetchAdminUserLedger( userId, { page: ledgerPage, pageSize }, signal),
        enabled: Boolean(token && userId && tab === "ledger"),
    });
    const tasksQuery = useQuery({
        queryKey: ["admin", "users", "tasks", token, userId],
        queryFn: ({ signal }) => fetchAdminUserTasks( userId, undefined, signal),
        enabled: Boolean(token && userId && tab === "tasks"),
    });
    const auditQuery = useQuery({
        queryKey: ["admin", "users", "audit", token, userId, auditPage],
        queryFn: ({ signal }) => fetchAdminUserAuditEvents( userId, { page: auditPage, pageSize }, signal),
        enabled: Boolean(token && userId && tab === "audit"),
    });

    const detail = detailQuery.data;
    const detailUser = detail?.user || user;
    const publicGroup = publicGroupOf(detail?.userGroup);
    const account = detail?.creditAccount || adminUserCreditAccount(detailUser);
    const storage = storageQuery.data?.usage || detail?.storage;
    const storageMetrics = storageQuery.data?.metrics || detail?.storageMetrics;
    const counts = detail?.counts;
    const ledgerCount = counts?.ledger ?? 0;
    const taskCount = counts?.tasks ?? 0;
    const auditCount = counts?.audit ?? 0;
    const detailErrors = detail?.errors;
    const activeDetailErrors = DETAIL_ERROR_KEYS.flatMap((key) => {
        const message = detailErrors?.[key];
        if (!message || !String(message).trim()) return [];
        return [{ key, label: DETAIL_ERROR_LABELS[key], message: String(message) }];
    });
    const countCards: Array<{ label: string; value: number; error?: string }> = [
        { label: "算力流水", value: ledgerCount, error: detailErrors?.ledger || undefined },
        { label: "生成任务", value: taskCount, error: detailErrors?.tasks || undefined },
        { label: "上游请求", value: counts?.apiCalls ?? 0, error: detailErrors?.apiCalls || undefined },
        { label: "管理操作", value: auditCount, error: detailErrors?.audit || undefined },
        { label: "充值订单", value: counts?.recharge ?? 0, error: detailErrors?.recharge || undefined },
    ];

    return (
        <Drawer
            title={detailUser ? `${detailUser.displayName?.trim() || detailUser.username} · 用户详情` : "用户详情"}
            open={Boolean(user)}
            onClose={onClose}
            size="min(1080px, 92vw)"
            destroyOnHidden
            extra={
                <Button icon={<Zap size={14} />} onClick={onAdjust}>
                    调整
                </Button>
            }
        >
            <Tabs
                activeKey={tab}
                onChange={setTab}
                items={[
                    {
                        key: "overview",
                        label: "账号概览",
                        children: detailQuery.isError ? (
                            <Typography.Text type="danger">{errorText(detailQuery.error)}</Typography.Text>
                        ) : detailQuery.isFetching && !detail ? (
                            <Flex justify="center" style={{ padding: 48 }}>
                                <Spin />
                            </Flex>
                        ) : (
                            <Flex vertical gap={16}>
                                {activeDetailErrors.length > 0 ? (
                                    <Alert
                                        type="warning"
                                        showIcon
                                        title="部分详情分区查询失败，对应数据不展示为 0"
                                        description={
                                            <ul className="m-0 list-disc pl-4">
                                                {activeDetailErrors.map((item) => (
                                                    <li key={item.key}>
                                                        {item.label}：{item.message}
                                                    </li>
                                                ))}
                                            </ul>
                                        }
                                    />
                                ) : null}
                                <Descriptions size="small" column={2} bordered>
                                    <Descriptions.Item label="昵称">{detailUser?.displayName?.trim() || "-"}</Descriptions.Item>
                                    <Descriptions.Item label="登录账号">{detailUser?.username || "-"}</Descriptions.Item>
                                    <Descriptions.Item label="角色">{detailUser?.role === "admin" ? "管理员" : "用户"}</Descriptions.Item>
                                    <Descriptions.Item label="状态">{detailUser?.status === "ban" ? "禁用" : "正常"}</Descriptions.Item>
                                    <Descriptions.Item label="手机号">{maskPhone(detailUser?.phone)}</Descriptions.Item>
                                    <Descriptions.Item label="基础分组">{groupLabel(detailUser?.userGroup, groups)}</Descriptions.Item>
                                    <Descriptions.Item label="当前权益组">
                                        {publicGroup ? (
                                            <Space size={4}>
                                                <Tag color={publicGroup.badgeStyle === "svip" ? "magenta" : publicGroup.badgeStyle === "vip" ? "gold" : "default"}>{publicGroup.badgeLabel || publicGroup.name || publicGroup.code}</Tag>
                                                <Typography.Text type="secondary">{publicGroup.code}</Typography.Text>
                                            </Space>
                                        ) : (
                                            groupLabel(detailUser?.userGroup, groups)
                                        )}
                                    </Descriptions.Item>
                                    <Descriptions.Item label="会员到期">{formatDateTime(detailUser?.membershipUntil || publicGroup?.membershipEndsAt)}</Descriptions.Item>
                                    <Descriptions.Item label="最近登录">{formatDateTime(detailUser?.lastLoginAt)}</Descriptions.Item>
                                    <Descriptions.Item label="注册时间">{formatDateTime(detailUser?.createdAt)}</Descriptions.Item>
                                </Descriptions>
                                <Card size="small" title="算力账户">
                                    <Row gutter={16}>
                                        {(
                                            [
                                                ["general", "通用可用算力"],
                                                ["image", "仅限图片算力"],
                                                ["video", "仅限视频算力"],
                                            ] as const
                                        ).map(([pool, label]) => {
                                            const available = account ? microToCredits(pool === "image" ? account.imageAvailableMicrocredits : pool === "video" ? account.videoAvailableMicrocredits : account.availableMicrocredits) : adminPoolAvailableCredits(detailUser || ({} as AdminUser), pool);
                                            const reserved = account
                                                ? microToCredits(pool === "image" ? account.imageReservedMicrocredits : pool === "video" ? account.videoReservedMicrocredits : account.reservedMicrocredits)
                                                : 0;
                                            return (
                                                <Col span={8} key={pool}>
                                                    <Flex vertical gap={4}>
                                                        <Tag color={poolColor(pool)}>{label}</Tag>
                                                        <Typography.Title level={4} style={{ margin: 0 }}>
                                                            {formatAdminCredits(available)}
                                                        </Typography.Title>
                                                        <Typography.Text type="secondary">冻结 {formatAdminCredits(reserved)}</Typography.Text>
                                                    </Flex>
                                                </Col>
                                            );
                                        })}
                                    </Row>
                                </Card>
                                <Card size="small" title="存储空间">
                                    {detailErrors?.storage ? (
                                        <Typography.Text type="danger">存储用量读取失败：{detailErrors.storage}</Typography.Text>
                                    ) : (
                                        <StorageMetricsPanel metrics={storageMetrics} fallback={storage} />
                                    )}
                                </Card>
                                <Row gutter={[12, 12]}>
                                    {countCards.map((item) => (
                                        <Col span={8} key={item.label}>
                                            <Card size="small">
                                                <Typography.Text type="secondary">{item.label}</Typography.Text>
                                                <Typography.Title level={5} style={{ margin: "4px 0 0" }}>
                                                    {item.error ? (
                                                        <Tooltip title={item.error}>
                                                            <Typography.Text type="danger">查询失败</Typography.Text>
                                                        </Tooltip>
                                                    ) : (
                                                        item.value
                                                    )}
                                                </Typography.Title>
                                            </Card>
                                        </Col>
                                    ))}
                                </Row>
                            </Flex>
                        ),
                    },
                    {
                        key: "storage",
                        label: "存储空间",
                        children: storageQuery.isError ? (
                            <Typography.Text type="danger">{errorText(storageQuery.error)}</Typography.Text>
                        ) : (
                            <UserStorageManagePanel
                                userId={userId}
                                storage={storage}
                                metrics={storageMetrics}
                                grants={storageQuery.data?.grants || []}
                                loading={storageQuery.isFetching}
                            />
                        ),
                    },
                    {
                        key: "ledger",
                        label: `算力流水${ledgerCount ? ` ${ledgerCount}` : ""}`,
                        children: ledgerQuery.isError ? (
                            <Typography.Text type="danger">{errorText(ledgerQuery.error)}</Typography.Text>
                        ) : (
                            <Table<AdminCreditLog>
                                rowKey="id"
                                size="small"
                                loading={ledgerQuery.isFetching}
                                dataSource={ledgerQuery.data?.items || []}
                                pagination={{
                                    current: ledgerPage,
                                    pageSize,
                                    total: ledgerQuery.data?.total || 0,
                                    onChange: setLedgerPage,
                                    showTotal: (value) => `共 ${value} 条`,
                                }}
                                columns={[
                                    { title: "时间", dataIndex: "createdAt", width: 170, render: (value: string) => formatDateTime(value) },
                                    { title: "类型", dataIndex: "type", width: 110, render: (value: string) => <Tag>{creditLogTypeLabels[value] || value || "-"}</Tag> },
                                    {
                                        title: "算力变动",
                                        dataIndex: "amount",
                                        width: 130,
                                        render: (_, item) => {
                                            if (item.type === "billing") {
                                                if (item.billingStatus === "settled") {
                                                    const charged = item.chargedMicrocredits ?? 0;
                                                    return charged > 0 ? (
                                                        <Typography.Text type="danger">-{formatMicroCredits(charged)}</Typography.Text>
                                                    ) : (
                                                        <Typography.Text type="secondary">0</Typography.Text>
                                                    );
                                                }
                                                if (item.billingStatus === "refunded") {
                                                    return <Typography.Text type="secondary">0（已退回）</Typography.Text>;
                                                }
                                                const reserved = item.reservedMicrocredits ?? 0;
                                                return <Typography.Text type="warning">冻结 {formatMicroCredits(reserved)}</Typography.Text>;
                                            }
                                            const amount = creditLogAmount(item);
                                            return <Typography.Text type={amount >= 0 ? "success" : "danger"}>{amount > 0 ? "+" : ""}{formatAdminCredits(amount)}</Typography.Text>;
                                        },
                                    },
                                    {
                                        title: "明细",
                                        dataIndex: "note",
                                        ellipsis: true,
                                        render: (_: string, item: AdminCreditLog) => [item.model, billingLogSummary(item) || item.note].filter(Boolean).join(" · ") || "-",
                                    },
                                ]}
                            />
                        ),
                    },
                    {
                        key: "tasks",
                        label: `生成任务${taskCount ? ` ${taskCount}` : ""}`,
                        children: tasksQuery.isError ? (
                            <Typography.Text type="danger">{errorText(tasksQuery.error)}</Typography.Text>
                        ) : (
                            <Table<AdminUserTask>
                                rowKey="id"
                                size="small"
                                loading={tasksQuery.isFetching}
                                dataSource={tasksQuery.data?.items || []}
                                pagination={false}
                                columns={[
                                    { title: "时间", dataIndex: "createdAt", width: 170, render: (value: string) => formatDateTime(value) },
                                    { title: "类型", dataIndex: "type", width: 80, render: (value: string) => <Tag>{value === "video" || value === "canvas_video" ? "视频" : "图片"}</Tag> },
                                    { title: "模型", dataIndex: "model", ellipsis: true, render: (value: string) => value || "-" },
                                    {
                                        title: "状态",
                                        dataIndex: "status",
                                        width: 100,
                                        render: (value: string) => {
                                            const failed = ["failed", "error", "cancelled", "canceled"].includes(String(value || "").toLowerCase());
                                            const ok = ["succeeded", "success", "completed", "done"].includes(String(value || "").toLowerCase());
                                            return <Tag color={failed ? "red" : ok ? "green" : "blue"}>{value || "-"}</Tag>;
                                        },
                                    },
                                    { title: "进度", dataIndex: "progress", width: 70, render: (value: number) => (value != null ? `${value}%` : "-") },
                                    {
                                        title: "错误",
                                        dataIndex: "error",
                                        ellipsis: true,
                                        render: (value: AdminUserTask["error"]) => (typeof value === "string" ? value || "-" : value?.message || "-"),
                                    },
                                ]}
                            />
                        ),
                    },
                    {
                        key: "audit",
                        label: `管理操作${auditCount ? ` ${auditCount}` : ""}`,
                        children: auditQuery.isError ? (
                            <Typography.Text type="danger">{errorText(auditQuery.error)}</Typography.Text>
                        ) : (
                            <Table
                                rowKey="id"
                                size="small"
                                loading={auditQuery.isFetching}
                                dataSource={auditQuery.data?.items || []}
                                pagination={{
                                    current: auditPage,
                                    pageSize,
                                    total: auditQuery.data?.total || 0,
                                    onChange: setAuditPage,
                                    showTotal: (value) => `共 ${value} 条`,
                                }}
                                columns={[
                                    { title: "时间", dataIndex: "createdAt", width: 170, render: (value: string) => formatDateTime(value) },
                                    {
                                        title: "管理员",
                                        dataIndex: "actorUsername",
                                        width: 145,
                                        ellipsis: true,
                                        render: (_: string, item) => item.actorUsername || (item.actorUserId ? shortAuditId(item.actorUserId) : "系统"),
                                    },
                                    {
                                        title: "事件",
                                        dataIndex: "action",
                                        width: 150,
                                        render: (value: string) => {
                                            const meta = getAuditActionMeta(value);
                                            return (
                                                <Tooltip title={value}>
                                                    <Tag color={meta.color}>{meta.label}</Tag>
                                                </Tooltip>
                                            );
                                        },
                                    },
                                    {
                                        title: "详情",
                                        dataIndex: "summary",
                                        ellipsis: true,
                                        render: (_: string, item) => {
                                            const highlights = summarizeAuditEventHighlights(item);
                                            return [item.summary, ...highlights].filter(Boolean).join(" · ") || "-";
                                        },
                                    },
                                ]}
                            />
                        ),
                    },
                ]}
            />
        </Drawer>
    );
}
