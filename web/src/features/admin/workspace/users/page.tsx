import { Ban, Plus, RefreshCw, Search } from "lucide-react";
import { ProTable } from "@ant-design/pro-components";
import { App, Button, Card, Col, Descriptions, Flex, Form, Input, InputNumber, Modal, Row, Segmented, Select, Space, Tag, Tooltip, Typography } from "antd";

import { useEffect, useMemo, useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";


import { adminPoolAvailableCredits, formatAdminCredits, grantAdminUserStorage, type AdminCreditPool, type AdminUser, type AdminUserUpdateInput } from "@/features/admin";

import { useUserStore } from "@/shared/stores/use-user-store";
import { useAdminUsers } from "./use-admin-users";

type UserFormValues = Pick<AdminUserUpdateInput, "username" | "displayName" | "password" | "phone" | "role" | "status" | "userGroup">;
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
        saveUserMutation,
        adjustCreditsMutation,
        deleteUserMutation,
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
    // 同步防重入锁：拦截表单 validateFields 异步阶段与请求在途期间的快速连点 double submit。
    const saveInFlightRef = useRef(false);
    const adjustInFlightRef = useRef(false);
    const deleteInFlightRef = useRef(false);

    const groupOptions = useMemo(
        () => groups.map((item) => ({ label: `${item.name}（${item.code}）`, value: item.code })),
        [groups],
    );

    useEffect(() => setKeywordText(keyword), [keyword]);

    useEffect(() => {
        if (editingUser) {
            form.setFieldsValue({
                role: editingUser.role || "user",
                status: editingUser.status || "active",
                userGroup: editingUser.userGroup || "default",
                username: editingUser.username,
                displayName: editingUser.displayName || "",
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

    const isAdjustSubmitting = adjustMode === "storage" ? grantStorageMutation.isPending : adjustCreditsMutation.isPending;

    const saveUser = async () => {
        if (saveInFlightRef.current) return;
        saveInFlightRef.current = true;
        try {
            const value = await form.validateFields();
            const username = String(value.username || "").trim();
            const displayName = String(value.displayName || "").trim();
            await saveUserMutation.mutateAsync({
                id: editingUser?.id,
                username,
                displayName,
                phone: value.phone || "",
                role: value.role || "user",
                status: value.status || "active",
                userGroup: value.userGroup || "default",
                password: value.password || undefined,
                previousGroup: editingUser?.userGroup || "",
            });
            setEditingUser(null);
        } catch {
            // 校验错误由表单展示，接口失败由 mutation.onError 提示；保留弹窗供修正。
        } finally {
            saveInFlightRef.current = false;
        }
    };

    const submitAdjust = async () => {
        if (adjustInFlightRef.current || !adjustingUser?.id) return;
        adjustInFlightRef.current = true;
        try {
            if (adjustMode === "storage") {
                const value = await storageForm.validateFields();
                await grantStorageMutation.mutateAsync(value);
                return;
            }
            const value = await creditForm.validateFields();
            await adjustCreditsMutation.mutateAsync({
                id: adjustingUser.id,
                credits: value.credits,
                note: String(value.note || "").trim(),
                pool: value.pool || "general",
            });
            setAdjustingUser(null);
        } catch {
            // 校验错误由表单展示，接口失败由 mutation.onError 提示；保留弹窗避免静默关闭。
        } finally {
            adjustInFlightRef.current = false;
        }
    };

    const confirmDeleteUser = async () => {
        if (deleteInFlightRef.current || !deletingUser) return;
        deleteInFlightRef.current = true;
        try {
            await deleteUserMutation.mutateAsync(deletingUser.id);
            setDeletingUser(null);
        } catch {
            // 接口失败由 deleteUserMutation.onError 提示。
        } finally {
            deleteInFlightRef.current = false;
        }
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
                                        placeholder="搜索登录账号、昵称或手机号"
                                        allowClear
                                        enterButton={<Search size={14} />}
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
                                        <Button type="primary" icon={<Search size={14} />} onClick={() => searchUsers(keywordText)}>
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
                    options={false}
                    toolBarRender={() => [
                        <Tooltip key="refresh" title="刷新">
                            <Button icon={<RefreshCw size={14} />} loading={isLoading} onClick={() => void refreshUsers()} aria-label="刷新" />
                        </Tooltip>,
                        <Button key="bulk-disable" danger disabled={!selectedIds.length} icon={<Ban size={14} />} onClick={() => void bulkDisable()}>
                            批量禁用{selectedIds.length ? `（${selectedIds.length}）` : ""}
                        </Button>,
                        <Button key="add" type="primary" icon={<Plus size={14} />} onClick={() => setEditingUser({ role: "user", status: "active", userGroup: "default" })}>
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

            <Modal
                title={editingUser?.id ? "编辑用户" : "新增用户"}
                open={Boolean(editingUser)}
                width={680}
                onCancel={() => {
                    if (!saveUserMutation.isPending) setEditingUser(null);
                }}
                onOk={() => void saveUser()}
                okText="保存"
                cancelText="取消"
                confirmLoading={saveUserMutation.isPending}
                cancelButtonProps={{ disabled: saveUserMutation.isPending }}
                mask={{ closable: !saveUserMutation.isPending }}
                closable={!saveUserMutation.isPending}
                destroyOnHidden
            >
                <Form form={form} layout="vertical" requiredMark={false}>
                    <Typography.Text strong>基础信息</Typography.Text>
                    <Row gutter={14}>
                        <Col span={12}>
                            <Form.Item
                                name="username"
                                label="登录账号"
                                rules={[
                                    { required: true, message: "请输入登录账号" },
                                    { pattern: /^\S+$/, message: "登录账号不能包含空格" },
                                    {
                                        validator: (_, value) => {
                                            const account = String(value || "").trim();
                                            const len = [...account].length;
                                            if (len < 2 || len > 32) {
                                                return Promise.reject(new Error("登录账号长度为 2～32 个字符"));
                                            }
                                            return Promise.resolve();
                                        },
                                    },
                                ]}
                            >
                                <Input maxLength={32} placeholder="用于登录（不可含空格）" />
                            </Form.Item>
                        </Col>
                        <Col span={12}>
                            <Form.Item
                                name="displayName"
                                label="昵称"
                                rules={[
                                    {
                                        validator: (_, value) => {
                                            const text = String(value || "").trim();
                                            if (!text) return Promise.resolve();
                                            if ([...text].length > 32) {
                                                return Promise.reject(new Error("昵称长度不能超过 32 个字符"));
                                            }
                                            return Promise.resolve();
                                        },
                                    },
                                ]}
                            >
                                <Input maxLength={32} placeholder="用于前台展示（可选）" />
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
                onCancel={() => {
                    if (!isAdjustSubmitting) setAdjustingUser(null);
                }}
                onOk={() => void submitAdjust()}
                okText={adjustMode === "storage" ? "确认赠送" : "确认调整"}
                cancelText="取消"
                confirmLoading={isAdjustSubmitting}
                cancelButtonProps={{ disabled: isAdjustSubmitting }}
                mask={{ closable: !isAdjustSubmitting }}
                closable={!isAdjustSubmitting}
                destroyOnHidden
                width={520}
            >
                {adjustingUser ? (
                    <Flex vertical gap={16}>
                        <Segmented
                            block
                            disabled={isAdjustSubmitting}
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
                onCancel={() => {
                    if (!deleteUserMutation.isPending) setDeletingUser(null);
                }}
                onOk={() => void confirmDeleteUser()}
                okText="删除"
                okButtonProps={{ danger: true }}
                confirmLoading={deleteUserMutation.isPending}
                cancelButtonProps={{ disabled: deleteUserMutation.isPending }}
                mask={{ closable: !deleteUserMutation.isPending }}
                closable={!deleteUserMutation.isPending}
                destroyOnHidden
                cancelText="取消"
            >
                确定删除「{deletingUser?.username}」吗？删除后该账号将无法继续登录。
            </Modal>

            <UserDetailDrawer user={detailUser} groups={groups} onClose={() => setDetailUser(null)} onAdjust={() => detailUser && setAdjustingUser(detailUser)} />
        </main>
    );
}
