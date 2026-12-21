"use client";

import { adminProTableOptions } from "@/features/admin/lib/protable-config";
import { PlusOutlined, SearchOutlined, StopOutlined } from "@ant-design/icons";
import { ProTable } from "@ant-design/pro-components";
import { App, Button, Card, Col, Descriptions, Flex, Form, Input, InputNumber, Modal, Row, Segmented, Select, Space, Tag, Typography } from "antd";

import { useEffect, useMemo, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";


import { adminPoolAvailableCredits, formatAdminCredits, grantAdminUserStorage, type AdminCreditPool, type AdminUser, type AdminUserUpdateInput } from "@/features/admin";

import { useUserStore } from "@/shared/stores/use-user-store";
import { useAdminUsers } from "./use-admin-users";

type UserFormValues = Pick<AdminUserUpdateInput, "username" | "password" | "phone" | "role" | "status" | "userGroup">;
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



import { buildAdminUserColumns } from "./user-table-columns";
import { UserDetailDrawer } from "./user-detail-drawer";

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
    const token = useUserStore((state) => state.user?.id ?? "");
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
                userGroup: "default",
                username: editingUser.username,
                phone: editingUser.phone,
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
            return grantAdminUserStorage( adjustingUser.id, {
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
        const nickname = String(value.username || "").trim();
        await saveAdminUser({
            id: editingUser?.id,
            username: nickname,
            phone: value.phone || "",
            role: value.role || "user",
            status: value.status || "active",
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

    const columns = buildAdminUserColumns({ groups, onDetail: setDetailUser, onEdit: setEditingUser, onAdjust: setAdjustingUser, onRevoke: (user) => { void revokeSessions(user); }, onDelete: setDeletingUser });

    return (
        <main className="p-3 md:p-6">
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
                                        <Button type="primary" icon={<SearchOutlined />} onClick={() => searchUsers(keywordText)}>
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
                    options={adminProTableOptions(() => void refreshUsers())}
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
