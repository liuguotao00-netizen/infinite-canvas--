"use client";

import { DeleteOutlined, EditOutlined, EyeOutlined, LogoutOutlined, PlusOutlined, ReloadOutlined, SearchOutlined, StopOutlined, ThunderboltOutlined } from "@ant-design/icons";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { App, Avatar, Button, Card, Col, Descriptions, Drawer, Empty, Flex, Form, Input, InputNumber, Modal, Progress, Row, Segmented, Select, Space, Spin, Switch, Table, Tabs, Tag, Tooltip, Typography } from "antd";
import dayjs from "dayjs";
import { useEffect, useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { formatStorageBytes } from "@/components/admin-settings/settings-normalize";
import {
    adminPoolAvailableCredits,
    adminUserCreditAccount,
    creditLogAmount,
    fetchAdminUserAuditEvents,
    fetchAdminUserDetail,
    fetchAdminUserLedger,
    fetchAdminUserStorage,
    fetchAdminUserTasks,
    formatAdminCredits,
    grantAdminUserStorage,
    microToCredits,
    revokeAdminUserStorageGrant,
    type AdminCreditLog,
    type AdminCreditPool,
    type AdminUser,
    type AdminUserGroup,
    type AdminUserPublicGroup,
    type AdminUserStorageGrant,
    type AdminUserStorageMetrics,
    type AdminUserStorageSummary,
    type AdminUserTask,
} from "@/services/api/admin";
import { billingLogSummary, creditLogPoolLabels as poolLabels, creditLogTypeLabels } from "@/lib/credit-ledger";
import { useUserStore } from "@/stores/use-user-store";
import { useAdminUsers } from "./use-admin-users";

type UserFormValues = Partial<AdminUser> & { password?: string };
type CreditFormValues = { credits: number; note: string; pool: AdminCreditPool };
type StorageGrantFormValues = { storageGB: number; durationDays: number; note?: string };

const roleOptions = [
    { label: "普通用户", value: "user" },
    { label: "管理员", value: "admin" },
];

const statusOptions = [
    { label: "正常", value: "active" },
    { label: "禁用", value: "ban" },
];

const poolOptions = [
    { label: "通用可用算力", value: "general" as const },
    { label: "仅限图片算力", value: "image" as const },
    { label: "仅限视频算力", value: "video" as const },
];

const poolTitleLabels: Record<string, string> = {
    general: "通用可用算力",
    image: "仅限图片算力",
    video: "仅限视频算力",
};

function formatTime(value?: string) {
    return value ? dayjs(value).format("YYYY-MM-DD HH:mm:ss") : "-";
}

function groupLabel(code: string | undefined, groups: AdminUserGroup[]) {
    const value = (code || "").trim();
    if (!value) return "default";
    const match = groups.find((item) => item.code === value);
    return match ? `${match.name}` : value;
}

function poolColor(pool: AdminCreditPool) {
    if (pool === "image") return "gold";
    if (pool === "video") return "blue";
    return "default";
}

function PoolCell({ user, pool }: { user: AdminUser; pool: AdminCreditPool }) {
    const value = adminPoolAvailableCredits(user, pool);
    const account = adminUserCreditAccount(user);
    if (value == null) return <Typography.Text type="secondary">-</Typography.Text>;
    const reservedMicro =
        pool === "image" ? account?.imageReservedMicrocredits : pool === "video" ? account?.videoReservedMicrocredits : account?.reservedMicrocredits;
    const reserved = reservedMicro ? microToCredits(reservedMicro) : 0;
    return (
        <Flex vertical>
            <Typography.Text>{formatAdminCredits(value)}</Typography.Text>
            {reserved > 0 ? (
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    冻结 {formatAdminCredits(reserved)}
                </Typography.Text>
            ) : null}
        </Flex>
    );
}

export default function AdminUsersPage() {
    const {
        users,
        groups,
        keyword,
        role,
        status,
        group,
        page,
        pageSize,
        total,
        isLoading,
        searchUsers,
        changeRole,
        changeStatus,
        changeGroup,
        changePage,
        changePageSize,
        resetFilters,
        refreshUsers,
        saveUser: saveAdminUser,
        adjustCredits,
        deleteUser,
        bulkDisable,
        revokeSessions,
        selectedIds,
        setSelectedIds,
    } = useAdminUsers();
    const { message } = App.useApp();
    const token = useUserStore((state) => state.token);
    const queryClient = useQueryClient();
    const [form] = Form.useForm<UserFormValues>();
    const [creditForm] = Form.useForm<CreditFormValues>();
    const [storageForm] = Form.useForm<StorageGrantFormValues>();
    const [keywordText, setKeywordText] = useState(keyword);
    const [editingUser, setEditingUser] = useState<Partial<AdminUser> | null>(null);
    const [deletingUser, setDeletingUser] = useState<AdminUser | null>(null);
    const [adjustingUser, setAdjustingUser] = useState<AdminUser | null>(null);
    const [adjustMode, setAdjustMode] = useState<"credits" | "storage">("credits");
    const [detailUser, setDetailUser] = useState<AdminUser | null>(null);

    const groupOptions = useMemo(
        () => groups.map((item) => ({ label: `${item.name}（${item.code}）`, value: item.code })),
        [groups],
    );

    useEffect(() => setKeywordText(keyword), [keyword]);

    useEffect(() => {
        if (editingUser) {
            form.setFieldsValue({
                role: "user",
                status: "active",
                allowCustomChannel: false,
                userGroup: "default",
                ...editingUser,
                username: editingUser.username,
                password: "",
            });
        }
    }, [editingUser, form]);

    useEffect(() => {
        if (adjustingUser) {
            setAdjustMode("credits");
            creditForm.resetFields();
            storageForm.setFieldsValue({ storageGB: 10, durationDays: 30, note: "" });
        }
    }, [adjustingUser, creditForm, storageForm]);

    const grantStorageMutation = useMutation({
        mutationFn: async (values: StorageGrantFormValues) => {
            if (!adjustingUser?.id) throw new Error("未选择用户");
            return grantAdminUserStorage(token, adjustingUser.id, {
                bytes: Math.round(values.storageGB) * 1024 ** 3,
                durationDays: values.durationDays || 0,
                note: values.note?.trim() || undefined,
            });
        },
        onSuccess: async () => {
            message.success("已赠送存储空间");
            if (adjustingUser?.id) {
                await queryClient.invalidateQueries({ queryKey: ["admin", "users", "storage", token, adjustingUser.id] });
                await queryClient.invalidateQueries({ queryKey: ["admin", "users", "detail", token, adjustingUser.id] });
            }
            setAdjustingUser(null);
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "赠送失败"),
    });

    const saveUser = async () => {
        const value = await form.validateFields();
        const userValue = { ...value };
        delete userValue.credits;
        const nickname = String(userValue.username || "").trim();
        await saveAdminUser({
            ...editingUser,
            ...userValue,
            username: nickname,
            userGroup: value.userGroup || "default",
            password: value.password || undefined,
            previousGroup: editingUser?.userGroup || "",
        });
        setEditingUser(null);
    };

    const saveCredits = async () => {
        if (!adjustingUser?.id) return;
        const value = await creditForm.validateFields();
        await adjustCredits(adjustingUser.id, value.credits, String(value.note || "").trim(), value.pool || "general");
        setAdjustingUser(null);
    };

    const saveStorageGrant = async () => {
        const value = await storageForm.validateFields();
        await grantStorageMutation.mutateAsync(value);
    };

    const submitAdjust = async () => {
        if (adjustMode === "storage") {
            await saveStorageGrant();
            return;
        }
        await saveCredits();
    };

    const columns: ProColumns<AdminUser>[] = [
        {
            title: "用户",
            dataIndex: "username",
            width: 220,
            render: (_, item) => (
                <Flex align="center" gap={10} style={{ minWidth: 0 }}>
                    <Avatar src={item.avatarUrl || undefined}>{(item.username || "U").slice(0, 1).toUpperCase()}</Avatar>
                    <Flex vertical style={{ minWidth: 0 }}>
                        <Typography.Text strong ellipsis>
                            {item.username}
                        </Typography.Text>
                        <Typography.Text type="secondary" ellipsis>
                            {item.phone ? `${item.phone.slice(0, 3)}****${item.phone.slice(-4)}` : item.id}
                        </Typography.Text>
                    </Flex>
                </Flex>
            ),
        },
        {
            title: "角色",
            dataIndex: "role",
            width: 90,
            render: (_, item) => <Tag color={item.role === "admin" ? "gold" : "default"}>{item.role === "admin" ? "管理员" : "用户"}</Tag>,
        },
        {
            title: "状态",
            dataIndex: "status",
            width: 80,
            render: (_, item) => <Tag color={item.status === "ban" ? "red" : "green"}>{item.status === "ban" ? "禁用" : "正常"}</Tag>,
        },
        {
            title: "基础分组",
            dataIndex: "userGroup",
            width: 110,
            render: (_, item) => <Tag>{groupLabel(item.userGroup, groups)}</Tag>,
        },
        {
            title: "可用算力",
            dataIndex: "generalPool",
            width: 100,
            render: (_, item) => <PoolCell user={item} pool="general" />,
        },
        {
            title: "图片算力",
            dataIndex: "imagePool",
            width: 100,
            render: (_, item) => <PoolCell user={item} pool="image" />,
        },
        {
            title: "视频算力",
            dataIndex: "videoPool",
            width: 100,
            render: (_, item) => <PoolCell user={item} pool="video" />,
        },
        {
            title: "合计",
            dataIndex: "credits",
            width: 90,
            render: (_, item) => {
                const general = adminPoolAvailableCredits(item, "general");
                const image = adminPoolAvailableCredits(item, "image");
                const video = adminPoolAvailableCredits(item, "video");
                const totalCredits = general == null && image == null && video == null ? item.credits : (general || 0) + (image || 0) + (video || 0);
                return <Typography.Text>{formatAdminCredits(totalCredits)}</Typography.Text>;
            },
        },
        {
            title: "本地直连",
            dataIndex: "allowCustomChannel",
            width: 90,
            render: (_, item) => <Tag color={item.allowCustomChannel ? "blue" : "default"}>{item.allowCustomChannel ? "已开启" : "关闭"}</Tag>,
        },
        {
            title: "最近登录",
            dataIndex: "lastLoginAt",
            width: 170,
            render: (_, item) => <Typography.Text type="secondary">{formatTime(item.lastLoginAt)}</Typography.Text>,
        },
        {
            title: "操作",
            key: "actions",
            width: 176,
            fixed: "right",
            render: (_, item) => (
                <Space size={4}>
                    <Tooltip title="详情">
                        <Button type="text" size="small" icon={<EyeOutlined />} onClick={() => setDetailUser(item)} />
                    </Tooltip>
                    <Tooltip title="编辑">
                        <Button type="text" size="small" icon={<EditOutlined />} onClick={() => setEditingUser(item)} />
                    </Tooltip>
                    <Tooltip title="调整算力">
                        <Button type="text" size="small" icon={<ThunderboltOutlined />} onClick={() => setAdjustingUser(item)} />
                    </Tooltip>
                    <Tooltip title="强制下线全部设备">
                        <Button type="text" size="small" icon={<LogoutOutlined />} onClick={() => void revokeSessions(item)} />
                    </Tooltip>
                    <Tooltip title="删除">
                        <Button danger type="text" size="small" icon={<DeleteOutlined />} onClick={() => setDeletingUser(item)} />
                    </Tooltip>
                </Space>
            ),
        },
    ];

    return (
        <main style={{ padding: 24 }}>
            <Flex vertical gap={16}>
                <Card variant="borderless">
                    <Form layout="vertical">
                        <Row gutter={16} align="bottom">
                            <Col flex="280px">
                                <Form.Item label="关键词">
                                    <Input.Search
                                        value={keywordText}
                                        placeholder="搜索昵称或手机号"
                                        allowClear
                                        enterButton={<SearchOutlined />}
                                        onSearch={() => searchUsers(keywordText)}
                                        onChange={(event) => setKeywordText(event.target.value)}
                                    />
                                </Form.Item>
                            </Col>
                            <Col flex="160px">
                                <Form.Item label="角色">
                                    <Select allowClear placeholder="全部角色" options={roleOptions} value={role || undefined} onChange={(value) => changeRole(value || "")} />
                                </Form.Item>
                            </Col>
                            <Col flex="160px">
                                <Form.Item label="状态">
                                    <Select allowClear placeholder="全部状态" options={statusOptions} value={status || undefined} onChange={(value) => changeStatus(value || "")} />
                                </Form.Item>
                            </Col>
                            <Col flex="200px">
                                <Form.Item label="基础分组">
                                    <Select allowClear showSearch optionFilterProp="label" placeholder="全部分组" options={groupOptions} value={group || undefined} onChange={(value) => changeGroup(value || "")} />
                                </Form.Item>
                            </Col>
                            <Col flex="none">
                                <Form.Item>
                                    <Space>
                                        <Button
                                            onClick={() => {
                                                setKeywordText("");
                                                resetFilters();
                                            }}
                                        >
                                            重置
                                        </Button>
                                        <Button type="primary" icon={<ReloadOutlined />} onClick={() => searchUsers(keywordText)}>
                                            查询
                                        </Button>
                                    </Space>
                                </Form.Item>
                            </Col>
                        </Row>
                    </Form>
                </Card>
                <ProTable<AdminUser>
                    rowKey="id"
                    columns={columns}
                    dataSource={users}
                    loading={isLoading}
                    search={false}
                    defaultSize="middle"
                    tableLayout="fixed"
                    scroll={{ x: 1400 }}
                    cardProps={{ variant: "borderless" }}
                    rowSelection={{
                        selectedRowKeys: selectedIds,
                        preserveSelectedRowKeys: true,
                        onChange: (keys) => setSelectedIds(keys.map(String)),
                    }}
                    headerTitle={
                        <Space>
                            <Typography.Text strong>用户列表</Typography.Text>
                            <Tag>{total} 人</Tag>
                        </Space>
                    }
                    options={{ density: true, setting: true, reload: () => void refreshUsers() }}
                    toolBarRender={() => [
                        <Button key="bulk-disable" danger disabled={!selectedIds.length} icon={<StopOutlined />} onClick={() => void bulkDisable()}>
                            批量禁用{selectedIds.length ? `（${selectedIds.length}）` : ""}
                        </Button>,
                        <Button key="add" type="primary" icon={<PlusOutlined />} onClick={() => setEditingUser({ role: "user", status: "active", userGroup: "default" })}>
                            新增
                        </Button>,
                    ]}
                    pagination={{
                        current: page,
                        pageSize,
                        total,
                        showSizeChanger: true,
                        pageSizeOptions: [10, 20, 50, 100],
                        showTotal: (value) => `共 ${value} 人`,
                        onChange: (nextPage, nextPageSize) => (nextPageSize !== pageSize ? changePageSize(nextPageSize) : changePage(nextPage)),
                    }}
                />
            </Flex>

            <Modal title={editingUser?.id ? "编辑用户" : "新增用户"} open={Boolean(editingUser)} width={680} onCancel={() => setEditingUser(null)} onOk={() => void saveUser()} okText="保存" cancelText="取消" destroyOnHidden>
                <Form form={form} layout="vertical" requiredMark={false}>
                    <Typography.Text strong>基础信息</Typography.Text>
                    <Row gutter={14}>
                        <Col span={12}>
                            <Form.Item
                                name="username"
                                label="昵称"
                                rules={[
                                    { required: true, message: "请输入昵称" },
                                    { pattern: /^\S+$/, message: "昵称不能包含空格" },
                                    {
                                        validator: (_, value) => {
                                            const nick = String(value || "").trim();
                                            const len = [...nick].length;
                                            if (len < 2 || len > 32) {
                                                return Promise.reject(new Error("昵称长度为 2～32 个字符"));
                                            }
                                            return Promise.resolve();
                                        },
                                    },
                                ]}
                            >
                                <Input maxLength={32} placeholder="用于登录与展示" />
                            </Form.Item>
                        </Col>
                        <Col span={12}>
                            <Form.Item name="password" label={editingUser?.id ? "新密码" : "密码"} rules={editingUser?.id ? [] : [{ required: true, message: "请输入密码" }]}>
                                <Input.Password autoComplete="new-password" />
                            </Form.Item>
                        </Col>
                        <Col span={12}>
                            <Form.Item name="phone" label="手机号">
                                <Input placeholder="11 位手机号" maxLength={11} />
                            </Form.Item>
                        </Col>
                        <Col span={12}>
                            <Form.Item name="role" label="角色" rules={[{ required: true, message: "请选择角色" }]}>
                                <Select options={roleOptions} />
                            </Form.Item>
                        </Col>
                        <Col span={12}>
                            <Form.Item name="status" label="状态" rules={[{ required: true, message: "请选择状态" }]}>
                                <Select options={statusOptions} />
                            </Form.Item>
                        </Col>
                        <Col span={12}>
                            <Form.Item name="userGroup" label="基础分组" extra="会员期间使用会员卡绑定的分组。全部会员时段结束后，恢复此处设置的分组。">
                                <Select allowClear showSearch optionFilterProp="label" placeholder="选择基础分组" options={groupOptions.length ? groupOptions : [{ label: "默认组（default）", value: "default" }]} />
                            </Form.Item>
                        </Col>
                        <Col span={12}>
                            <Form.Item name="allowCustomChannel" label="本地直连" valuePropName="checked" extra="开启后可配置本地渠道，并与云端模型在同一选模池中选用">
                                <Switch />
                            </Form.Item>
                        </Col>
                    </Row>
                </Form>
            </Modal>

            <Modal
                title={adjustingUser ? `调整 · ${adjustingUser.username}` : "调整"}
                open={Boolean(adjustingUser)}
                onCancel={() => setAdjustingUser(null)}
                onOk={submitAdjust}
                okText={adjustMode === "storage" ? "确认赠送" : "确认调整"}
                cancelText="取消"
                confirmLoading={grantStorageMutation.isPending}
                destroyOnHidden
                width={520}
            >
                {adjustingUser ? (
                    <Flex vertical gap={16}>
                        <Segmented
                            block
                            value={adjustMode}
                            onChange={(value) => setAdjustMode(value as "credits" | "storage")}
                            options={[
                                { label: "算力", value: "credits" },
                                { label: "存储空间", value: "storage" },
                            ]}
                        />
                        {adjustMode === "credits" ? (
                            <Flex vertical gap={12}>
                                <Descriptions size="small" column={1}>
                                    <Descriptions.Item label="可用算力">{formatAdminCredits(adminPoolAvailableCredits(adjustingUser, "general"))}</Descriptions.Item>
                                    <Descriptions.Item label="图片池">{formatAdminCredits(adminPoolAvailableCredits(adjustingUser, "image"))}</Descriptions.Item>
                                    <Descriptions.Item label="视频池">{formatAdminCredits(adminPoolAvailableCredits(adjustingUser, "video"))}</Descriptions.Item>
                                </Descriptions>
                                <Form form={creditForm} layout="vertical" requiredMark>
                                    <Form.Item name="pool" label="算力池" initialValue="general">
                                        <Select options={poolOptions} />
                                    </Form.Item>
                                    <Form.Item
                                        name="credits"
                                        label="变动数量"
                                        extra="正数为增加，负数为扣减。按所选算力池调整可用余额。"
                                        rules={[
                                            { required: true, message: "请填写变动数量" },
                                            {
                                                validator: (_, value) => {
                                                    if (value === 0) return Promise.reject(new Error("变动数量不能为 0"));
                                                    return Promise.resolve();
                                                },
                                            },
                                        ]}
                                    >
                                        <InputNumber style={{ width: "100%" }} step={0.01} precision={2} placeholder="例如 100 或 -20" />
                                    </Form.Item>
                                    <Form.Item name="note" label="备注" rules={[{ required: true, whitespace: true, message: "请填写调算力备注" }]}>
                                        <Input.TextArea autoSize={{ minRows: 2, maxRows: 4 }} maxLength={200} showCount placeholder="工单号或处理依据" />
                                    </Form.Item>
                                </Form>
                            </Flex>
                        ) : (
                            <Form form={storageForm} layout="vertical" requiredMark>
                                <Form.Item
                                    name="storageGB"
                                    label="容量（GB）"
                                    rules={[
                                        { required: true, message: "请填写容量" },
                                        { type: "number", min: 1, max: 100000, message: "1-100000 GB" },
                                    ]}
                                >
                                    <InputNumber style={{ width: "100%" }} min={1} max={100000} precision={0} />
                                </Form.Item>
                                <Form.Item
                                    name="durationDays"
                                    label="有效天数"
                                    extra="0 表示永久有效"
                                    rules={[
                                        { required: true, message: "请填写天数" },
                                        { type: "number", min: 0, max: 3650, message: "0-3650 天" },
                                    ]}
                                >
                                    <InputNumber style={{ width: "100%" }} min={0} max={3650} precision={0} />
                                </Form.Item>
                                <Form.Item name="note" label="备注">
                                    <Input.TextArea autoSize={{ minRows: 2, maxRows: 4 }} maxLength={200} showCount placeholder="可选" />
                                </Form.Item>
                            </Form>
                        )}
                    </Flex>
                ) : null}
            </Modal>

            <Modal
                title="删除用户"
                open={Boolean(deletingUser)}
                onCancel={() => setDeletingUser(null)}
                onOk={async () => {
                    if (!deletingUser) return;
                    await deleteUser(deletingUser.id);
                    setDeletingUser(null);
                }}
                okText="删除"
                okButtonProps={{ danger: true }}
                cancelText="取消"
            >
                确定删除「{deletingUser?.username}」吗？删除后该账号将无法继续登录。
            </Modal>

            <UserDetailDrawer user={detailUser} groups={groups} onClose={() => setDetailUser(null)} onAdjust={() => detailUser && setAdjustingUser(detailUser)} />
        </main>
    );
}

function errorText(error: unknown) {
    return error instanceof Error ? error.message : "加载失败";
}

function maskPhone(phone?: string) {
    if (!phone) return "-";
    if (phone.length < 7) return phone;
    return `${phone.slice(0, 3)}****${phone.slice(-4)}`;
}

function publicGroupOf(value: AdminUserPublicGroup | string | undefined) {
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

function StorageMetricsPanel({ metrics, fallback }: { metrics?: AdminUserStorageMetrics | null; fallback?: AdminUserStorageSummary | null }) {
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
                {(file?.nextExpiresAt || fallback?.nextExpiresAt) ? ` · 最近到期 ${formatTime(file?.nextExpiresAt || fallback?.nextExpiresAt)}` : ""}
                {(file?.overLimitSince || fallback?.overLimitSince) ? ` · 超额自 ${formatTime(file?.overLimitSince || fallback?.overLimitSince)}` : ""}
                {(file?.readOnlyAt || fallback?.readOnlyAt) ? ` · 只读于 ${formatTime(file?.readOnlyAt || fallback?.readOnlyAt)}` : ""}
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

function UserStorageManagePanel({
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
    const token = useUserStore((state) => state.token);
    const queryClient = useQueryClient();

    const invalidate = async () => {
        await queryClient.invalidateQueries({ queryKey: ["admin", "users", "storage", token, userId] });
        await queryClient.invalidateQueries({ queryKey: ["admin", "users", "detail", token, userId] });
    };

    const revokeMutation = useMutation({
        mutationFn: ({ grant, reason }: { grant: AdminUserStorageGrant; reason: string }) => revokeAdminUserStorageGrant(token, grant.id, reason),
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
                    { title: "生效时间", dataIndex: "startsAt", width: 150, render: (value: string) => formatTime(value) },
                    { title: "来源", key: "source", width: 140, ellipsis: true, render: (_, item) => grantSourceLabel(item) },
                    { title: "容量", dataIndex: "bytes", width: 100, align: "right", render: (value: number) => `+${formatStorageBytes(value)}` },
                    {
                        title: "有效期",
                        key: "duration",
                        width: 200,
                        render: (_, item) => (item.expiresAt ? `${formatGrantDuration(item.durationDays)} · ${formatTime(item.expiresAt)} 到期` : "永久有效"),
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

function UserDetailDrawer({ user, groups, onClose, onAdjust }: { user: AdminUser | null; groups: AdminUserGroup[]; onClose: () => void; onAdjust: () => void }) {
    const token = useUserStore((state) => state.token);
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
        queryFn: () => fetchAdminUserStorage(token, userId),
        enabled: Boolean(token && userId && tab === "storage"),
        retry: false,
    });
    const detailQuery = useQuery({
        queryKey: ["admin", "users", "detail", token, userId],
        queryFn: () => fetchAdminUserDetail(token, userId),
        enabled: Boolean(token && userId),
        retry: false,
    });
    const ledgerQuery = useQuery({
        queryKey: ["admin", "users", "ledger", token, userId, ledgerPage],
        queryFn: () => fetchAdminUserLedger(token, userId, { page: ledgerPage, pageSize }),
        enabled: Boolean(token && userId && tab === "ledger"),
        retry: false,
    });
    const tasksQuery = useQuery({
        queryKey: ["admin", "users", "tasks", token, userId],
        queryFn: () => fetchAdminUserTasks(token, userId),
        enabled: Boolean(token && userId && tab === "tasks"),
        retry: false,
    });
    const auditQuery = useQuery({
        queryKey: ["admin", "users", "audit", token, userId, auditPage],
        queryFn: () => fetchAdminUserAuditEvents(token, userId, { page: auditPage, pageSize }),
        enabled: Boolean(token && userId && tab === "audit"),
        retry: false,
    });

    const detail = detailQuery.data;
    const detailUser = detail?.user || user;
    const publicGroup = publicGroupOf(detail?.userGroup);
    const account = detail?.creditAccount || detail?.account || adminUserCreditAccount(detailUser);
    const storage = storageQuery.data?.usage || detail?.storage || detail?.storageUsage;
    const storageMetrics = storageQuery.data?.metrics || detail?.storageMetrics;
    const counts = detail?.counts;
    const ledgerCount = counts?.ledger ?? counts?.ledgerEntries ?? 0;
    const taskCount = counts?.tasks ?? 0;
    const auditCount = counts?.audit ?? counts?.auditEvents ?? 0;

    return (
        <Drawer
            title={detailUser ? `${detailUser.username} · 用户详情` : "用户详情"}
            open={Boolean(user)}
            onClose={onClose}
            size="min(1080px, 92vw)"
            destroyOnHidden
            extra={
                <Button icon={<ThunderboltOutlined />} onClick={onAdjust}>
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
                                <Descriptions size="small" column={2} bordered>
                                    <Descriptions.Item label="用户名">{detailUser?.username || "-"}</Descriptions.Item>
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
                                    <Descriptions.Item label="会员到期">{formatTime(detailUser?.membershipUntil || publicGroup?.membershipEndsAt)}</Descriptions.Item>
                                    <Descriptions.Item label="最近登录">{formatTime(detailUser?.lastLoginAt)}</Descriptions.Item>
                                    <Descriptions.Item label="注册时间">{formatTime(detailUser?.createdAt)}</Descriptions.Item>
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
                                    <StorageMetricsPanel metrics={storageMetrics} fallback={storage} />
                                </Card>
                                <Row gutter={[12, 12]}>
                                    {[
                                        ["算力流水", ledgerCount],
                                        ["生成任务", taskCount],
                                        ["上游请求", counts?.apiCalls ?? 0],
                                        ["管理操作", auditCount],
                                        ["充值订单", counts?.recharge ?? 0],
                                    ].map(([label, value]) => (
                                        <Col span={8} key={String(label)}>
                                            <Card size="small">
                                                <Typography.Text type="secondary">{label}</Typography.Text>
                                                <Typography.Title level={5} style={{ margin: "4px 0 0" }}>
                                                    {value}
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
                                    { title: "时间", dataIndex: "createdAt", width: 170, render: (value: string) => formatTime(value) },
                                    { title: "类型", dataIndex: "type", width: 110, render: (value: string) => <Tag>{creditLogTypeLabels[value] || value || "-"}</Tag> },
                                    { title: "账户", dataIndex: "pool", width: 120, render: (value: string) => poolTitleLabels[value] || poolLabels[value] || value || "通用可用算力" },
                                    {
                                        title: "变动",
                                        dataIndex: "amount",
                                        width: 100,
                                        render: (_, item) => {
                                            if (item.type === "billing") {
                                                return <Typography.Text type="secondary">—</Typography.Text>;
                                            }
                                            const amount = creditLogAmount(item);
                                            return <Typography.Text type={amount >= 0 ? "success" : "danger"}>{amount > 0 ? "+" : ""}{formatAdminCredits(amount)}</Typography.Text>;
                                        },
                                    },
                                    {
                                        title: "备注",
                                        dataIndex: "note",
                                        ellipsis: true,
                                        render: (_: string, item: AdminCreditLog) => billingLogSummary(item) || item.note || item.remark || "-",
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
                                    { title: "时间", dataIndex: "createdAt", width: 170, render: (value: string) => formatTime(value) },
                                    { title: "类型", dataIndex: "type", width: 80, render: (value: string) => <Tag>{value === "video" ? "视频" : "图片"}</Tag> },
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
                                    { title: "时间", dataIndex: "createdAt", width: 170, render: (value: string) => formatTime(value) },
                                    { title: "管理员", dataIndex: "actorUserId", width: 160, ellipsis: true },
                                    { title: "动作", dataIndex: "action", width: 160, render: (value: string) => <Tag>{value}</Tag> },
                                    { title: "摘要", dataIndex: "summary", ellipsis: true },
                                ]}
                            />
                        ),
                    },
                ]}
            />
        </Drawer>
    );
}
