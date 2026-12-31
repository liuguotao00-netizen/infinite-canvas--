import { queryErrorMessage } from "@/shared/api/client";

import { CircleHelp, CircleMinus, Plus, RefreshCw } from "lucide-react";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { Alert, App, Button, Drawer, Flex, Form, Input, InputNumber, Select, Space, Switch, Tag, Tooltip, Typography } from "antd";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import {
    adminSettingsQueryKeys,
    createAdminUserGroup,
    deleteAdminUserGroup,
    listAdminChannels,
    fetchAdminUserGroups,
    saveAdminUserGroup,
    type AdminUserGroup,
    type AdminUserGroupBadgeStyle,
    type AdminUserGroupPayload,
} from "@/features/admin";
import { formatMicroCredits } from "@/shared/lib/credit-ledger";
import { useUserStore } from "@/shared/stores/use-user-store";

const MICRO = 1_000_000;
const BPS = 10_000;

const badgeStyleOptions = [
    { label: "无", value: "none" },
    { label: "VIP", value: "vip" },
    { label: "SVIP", value: "svip" },
];

type OverrideFormValue = {
    modelKey: string;
    ratio?: number | null;
    pointsPerUsd?: number | null;
    pointsPerCny?: number | null;
};

type UserGroupFormValues = {
    code: string;
    name: string;
    description?: string;
    badgeLabel?: string;
    badgeStyle: AdminUserGroupBadgeStyle;
    sortOrder: number;
    ratio: number;
    pointsPerUsd: number;
    pointsPerCny: number;
    allChannels: boolean;
    maxCharacterCards: number;
    maxProductCards: number;
    channelIds: string[];
    modelOverrides: OverrideFormValue[];
};

function toUnits(value: number | null | undefined, scale: number) {
    return typeof value === "number" && Number.isFinite(value) && value > 0 ? Math.round(value * scale) : 0;
}

function formatRatioBasisPoints(value?: number) {
    const ratio = (value || BPS) / BPS;
    return ratio.toLocaleString("zh-CN", { maximumFractionDigits: 4 });
}

function emptyForm(): UserGroupFormValues {
    return {
        code: "",
        name: "",
        description: "",
        badgeLabel: "",
        badgeStyle: "none",
        sortOrder: 0,
        ratio: 1,
        pointsPerUsd: 7,
        pointsPerCny: 1,
        allChannels: true,
        maxCharacterCards: 0,
        maxProductCards: 0,
        channelIds: [],
        modelOverrides: [],
    };
}

function formFromGroup(group: Partial<AdminUserGroup>): UserGroupFormValues {
    return {
        code: group.code || "",
        name: group.name || "",
        description: group.description || "",
        badgeLabel: group.badgeLabel || "",
        badgeStyle: group.badgeStyle || "none",
        sortOrder: group.sortOrder || 0,
        ratio: (group.ratioBasisPoints ?? BPS) / BPS,
        pointsPerUsd: (group.pointsPerUsdMicrocredits || 0) / MICRO,
        pointsPerCny: (group.pointsPerCnyMicrocredits || 0) / MICRO,
        allChannels: group.allChannels !== false,
        maxCharacterCards: group.maxCharacterCards || 0,
        maxProductCards: group.maxProductCards || 0,
        channelIds: group.channelIds || [],
        modelOverrides: (group.modelOverrides || []).map((item) => ({
            modelKey: item.modelKey,
            ratio: item.ratioBasisPoints ? item.ratioBasisPoints / BPS : null,
            pointsPerUsd: item.pointsPerUsdMicrocredits ? item.pointsPerUsdMicrocredits / MICRO : null,
            pointsPerCny: item.pointsPerCnyMicrocredits ? item.pointsPerCnyMicrocredits / MICRO : null,
        })),
    };
}

function SectionTitle({ title, tip }: { title: string; tip: string }) {
    return (
        <Flex align="center" gap={6} style={{ marginTop: 8, marginBottom: 8 }}>
            <Typography.Title level={5} style={{ margin: 0 }}>
                {title}
            </Typography.Title>
            <Tooltip title={tip}>
                <CircleHelp size={14} className="cursor-help text-zinc-400" aria-label={`${title}说明`} />
            </Tooltip>
        </Flex>
    );
}

function toPayload(values: UserGroupFormValues): AdminUserGroupPayload {
    return {
        code: values.code.trim().toLowerCase(),
        name: values.name.trim(),
        description: values.description?.trim() || "",
        badgeLabel: values.badgeLabel?.trim() || "",
        badgeStyle: values.badgeStyle || "none",
        sortOrder: values.sortOrder || 0,
        ratioBasisPoints: toUnits(values.ratio, BPS) || BPS,
        pointsPerUsdMicrocredits: toUnits(values.pointsPerUsd, MICRO),
        pointsPerCnyMicrocredits: toUnits(values.pointsPerCny, MICRO),
        allChannels: values.allChannels === true,
        maxCharacterCards: Math.max(0, Math.floor(values.maxCharacterCards || 0)),
        maxProductCards: Math.max(0, Math.floor(values.maxProductCards || 0)),
        channelIds: values.allChannels ? [] : values.channelIds || [],
        modelOverrides: (values.modelOverrides || [])
            .filter((item) => item?.modelKey?.trim())
            .map((item) => ({
                modelKey: item.modelKey.trim(),
                ratioBasisPoints: toUnits(item.ratio, BPS),
                pointsPerUsdMicrocredits: toUnits(item.pointsPerUsd, MICRO),
                pointsPerCnyMicrocredits: toUnits(item.pointsPerCny, MICRO),
            })),
    };
}

export default function AdminUserGroupsPage() {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message, modal } = App.useApp();
    const [editing, setEditing] = useState<Partial<AdminUserGroup> | null>(null);
    const [form] = Form.useForm<UserGroupFormValues>();
    const queryClient = useQueryClient();
    const allChannels = Form.useWatch("allChannels", form);

    const groupsQuery = useQuery({
        queryKey: ["admin", "user-groups", token],
        queryFn: ({ signal }) => fetchAdminUserGroups(signal),
        enabled: Boolean(token),
    });

    const settingsQuery = useQuery({
        queryKey: adminSettingsQueryKeys.channels(token),
        queryFn: ({ signal }) => listAdminChannels(signal),
        enabled: Boolean(token),
    });

    useEffect(() => {
        const text = queryErrorMessage(groupsQuery.error, "读取用户组失败");
        if (text) message.error(text);
    }, [groupsQuery.error, groupsQuery.isError, message]);

    const items = groupsQuery.data?.groups || [];
    const loading = groupsQuery.isFetching;
    const channels = (settingsQuery.data?.channels || [])
        .filter((item) => item.id)
        .map((item) => ({ id: item.id, name: item.name || item.id }));

    useEffect(() => {
        if (!editing) return;
        form.setFieldsValue(editing.id ? formFromGroup(editing) : emptyForm());
    }, [editing, form]);

    const saveMutation = useMutation({
        mutationFn: async (payload: AdminUserGroupPayload) => {
            if (editing?.id) return saveAdminUserGroup(editing.id, payload);
            return createAdminUserGroup(payload);
        },
        onSuccess: (_result, _payload) => {
            message.success(editing?.id ? "用户组已保存" : "用户组已创建");
            setEditing(null);
            void queryClient.invalidateQueries({ queryKey: ["admin", "user-groups"] });
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "保存用户组失败"),
    });

    const deleteMutation = useMutation({
        mutationFn: (id: string) => deleteAdminUserGroup(id),
        onSuccess: () => {
            message.success("已删除");
            void queryClient.invalidateQueries({ queryKey: ["admin", "user-groups"] });
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "删除失败"),
    });

    const save = async () => {
        if (!token) return;
        const values = await form.validateFields();
        saveMutation.mutate(toPayload(values));
    };

    const remove = (row: AdminUserGroup) => {
        if (!token) return;
        modal.confirm({
            title: "删除用户组",
            content: `确定删除「${row.name}」吗？`,
            okText: "删除",
            okButtonProps: { danger: true },
            cancelText: "取消",
            onOk: async () => {
                try {
                    await deleteMutation.mutateAsync(row.id);
                } catch (error) {
                    throw error;
                }
            },
        });
    };

    const columns: ProColumns<AdminUserGroup>[] = [
        { title: "代码", dataIndex: "code", width: 120 },
        { title: "名称", dataIndex: "name", width: 140 },
        { title: "角标", dataIndex: "badgeLabel", width: 90, render: (_, r) => r.badgeLabel || "-" },
        {
            title: "样式",
            dataIndex: "badgeStyle",
            width: 80,
            render: (_, r) => {
                if (r.badgeStyle === "svip") return <Tag color="gold">SVIP</Tag>;
                if (r.badgeStyle === "vip") return <Tag color="purple">VIP</Tag>;
                return <Tag>无</Tag>;
            },
        },
        {
            title: "分组倍率",
            dataIndex: "ratioBasisPoints",
            width: 100,
            render: (_, r) => formatRatioBasisPoints(r.ratioBasisPoints),
        },
        {
            title: "货币兑换",
            width: 180,
            render: (_, r) => (
                <div style={{ fontSize: 12, lineHeight: 1.5 }}>
                    <div>1 USD = {r.pointsPerUsdMicrocredits ? `${formatMicroCredits(r.pointsPerUsdMicrocredits)} 算力` : "未配置"}</div>
                    <div>1 CNY = {r.pointsPerCnyMicrocredits ? `${formatMicroCredits(r.pointsPerCnyMicrocredits)} 算力` : "未配置"}</div>
                </div>
            ),
        },
        { title: "渠道", width: 90, render: (_, r) => (r.allChannels ? "全部" : `${(r.channelIds || []).length} 个`) },
        {
            title: "卡库配额",
            width: 140,
            render: (_, r) => (
                <div style={{ fontSize: 12, lineHeight: 1.5 }}>
                    <div>角色卡：{r.maxCharacterCards ? `${r.maxCharacterCards} 张` : "不限"}</div>
                    <div>商品卡：{r.maxProductCards ? `${r.maxProductCards} 张` : "不限"}</div>
                </div>
            ),
        },
        { title: "用户数", dataIndex: "userCount", width: 80, render: (_, r) => r.userCount ?? 0 },
        { title: "排序", dataIndex: "sortOrder", width: 70 },
        {
            title: "操作",
            width: 140,
            render: (_, row) => (
                <Space>
                    <Button type="link" size="small" onClick={() => setEditing(row)}>
                        编辑
                    </Button>
                    {row.isDefault ? null : (
                        <Button type="link" size="small" danger onClick={() => remove(row)}>
                            删除
                        </Button>
                    )}
                </Space>
            ),
        },
    ];

    return (
        <main className="p-3 md:p-6">
            <ProTable<AdminUserGroup>
                rowKey="id"
                loading={loading}
                dataSource={items}
                columns={columns}
                search={false}
                cardProps={{ variant: "borderless" }}
                headerTitle={
                    <Space>
                        <Typography.Text strong>用户分组</Typography.Text>
                        <Tag>{items.length} 个</Tag>
                    </Space>
                }
                options={false}
                pagination={false}
                toolBarRender={() => [
                    <Tooltip key="refresh" title="刷新">
                        <Button icon={<RefreshCw size={14} />} loading={loading} onClick={() => void groupsQuery.refetch()} aria-label="刷新" />
                    </Tooltip>,
                    <Button key="add" type="primary" icon={<Plus size={14} />} onClick={() => setEditing({ badgeStyle: "none", allChannels: true, ratioBasisPoints: BPS })}>
                        新建用户组
                    </Button>,
                ]}
            />
            <Drawer
                title={editing?.id ? `编辑用户组 · ${editing.name || editing.code || ""}` : "新建用户组"}
                open={!!editing}
                onClose={() => setEditing(null)}
                size="min(880px, 92vw)"
                destroyOnHidden
                extra={
                    <Button type="primary" onClick={() => void save()}>
                        保存
                    </Button>
                }
            >
                <Form form={form} layout="vertical" requiredMark={false}>
                    <Space.Compact block>
                        <Form.Item name="code" label="组代码" rules={[{ required: true, message: "请填写组代码" }]} style={{ width: "50%" }} tooltip="小写字母、数字、下划线，创建后不可改">
                            <Input disabled={!!editing?.id} placeholder="vip" />
                        </Form.Item>
                        <Form.Item name="name" label="名称" rules={[{ required: true, message: "请填写名称" }]} style={{ width: "50%" }}>
                            <Input />
                        </Form.Item>
                    </Space.Compact>
                    <Form.Item name="description" label="描述">
                        <Input.TextArea rows={2} />
                    </Form.Item>
                    <Space.Compact block>
                        <Form.Item name="badgeLabel" label="角标文字" style={{ width: "50%" }}>
                            <Input maxLength={16} />
                        </Form.Item>
                        <Form.Item name="badgeStyle" label="角标样式" style={{ width: "50%" }}>
                            <Select options={badgeStyleOptions} />
                        </Form.Item>
                    </Space.Compact>

                    <Typography.Title level={5} style={{ marginTop: 8, marginBottom: 8 }}>
                        计费倍率与货币兑换
                    </Typography.Title>
                    <Alert
                        type="info"
                        showIcon
                        style={{ marginBottom: 16 }}
                        title="实际扣费 = 模型售价 ×（USD/CNY 计价时乘以兑换比例）× 全局算力倍率 × 分组倍率 × 模型倍率。倍率 1 表示不打折，0.8 表示 8 折。"
                    />
                    <Space.Compact block>
                        <Form.Item
                            name="ratio"
                            label="分组倍率"
                            tooltip="1 表示不打折，0.8 表示 8 折。"
                            rules={[{ required: true, type: "number", min: 0.0001, max: 100, message: "0.0001 至 100" }]}
                            style={{ width: "33.33%" }}
                        >
                            <InputNumber min={0.0001} max={100} step={0.05} style={{ width: "100%" }} />
                        </Form.Item>
                        <Form.Item
                            name="pointsPerUsd"
                            label="1 USD = 算力"
                            tooltip="0 表示该分组不能使用 USD 计价模型。"
                            rules={[{ type: "number", min: 0, max: 1_000_000 }]}
                            style={{ width: "33.33%" }}
                        >
                            <InputNumber min={0} max={1_000_000} step={0.1} style={{ width: "100%" }} />
                        </Form.Item>
                        <Form.Item
                            name="pointsPerCny"
                            label="1 CNY = 算力"
                            tooltip="0 表示该分组不能使用 CNY 计价模型。"
                            rules={[{ type: "number", min: 0, max: 1_000_000 }]}
                            style={{ width: "33.33%" }}
                        >
                            <InputNumber min={0} max={1_000_000} step={0.1} style={{ width: "100%" }} />
                        </Form.Item>
                    </Space.Compact>

                    <Form.Item name="allChannels" label="全部渠道" valuePropName="checked" tooltip="开启后可使用全部系统渠道；关闭后只能使用下方勾选的渠道。">
                        <Switch />
                    </Form.Item>
                    <Form.Item name="channelIds" label="可见渠道">
                        <Select mode="multiple" disabled={allChannels} options={channels.map((item) => ({ label: item.name, value: item.id }))} placeholder={allChannels ? "已开放全部渠道" : "选择可见渠道"} />
                    </Form.Item>

                    <SectionTitle title="锚点卡库配额" tip="控制该分组单账号可保存的角色卡与商品卡上限；0 表示不限。" />
                    <Space.Compact block>
                        <Form.Item
                            name="maxCharacterCards"
                            label="角色卡上限"
                            tooltip="0 表示不限"
                            rules={[{ type: "number", min: 0, max: 1_000_000 }]}
                            style={{ width: "50%" }}
                        >
                            <InputNumber min={0} max={1_000_000} precision={0} placeholder="0 表示不限" style={{ width: "100%" }} />
                        </Form.Item>
                        <Form.Item
                            name="maxProductCards"
                            label="商品卡上限"
                            tooltip="0 表示不限"
                            rules={[{ type: "number", min: 0, max: 1_000_000 }]}
                            style={{ width: "50%" }}
                        >
                            <InputNumber min={0} max={1_000_000} precision={0} placeholder="0 表示不限" style={{ width: "100%" }} />
                        </Form.Item>
                    </Space.Compact>

                    <SectionTitle title="模型单独倍率" tip="按模型标识匹配；留空表示沿用分组默认值。" />
                    <Form.List name="modelOverrides">
                        {(fields, { add, remove: removeOverride }) => (
                            <div>
                                {fields.map((field) => (
                                    <Space key={field.key} align="start" style={{ display: "flex", marginBottom: 8 }} wrap>
                                        <Form.Item name={[field.name, "modelKey"]} rules={[{ required: true, message: "请填写模型" }]} style={{ marginBottom: 0, width: 180 }}>
                                            <Input placeholder="模型标识" />
                                        </Form.Item>
                                        <Form.Item name={[field.name, "ratio"]} style={{ marginBottom: 0, width: 110 }}>
                                            <InputNumber min={0.0001} max={100} step={0.05} placeholder="倍率" style={{ width: "100%" }} />
                                        </Form.Item>
                                        <Form.Item name={[field.name, "pointsPerUsd"]} style={{ marginBottom: 0, width: 130 }}>
                                            <InputNumber min={0} max={1_000_000} step={0.1} placeholder="1 USD=" style={{ width: "100%" }} />
                                        </Form.Item>
                                        <Form.Item name={[field.name, "pointsPerCny"]} style={{ marginBottom: 0, width: 130 }}>
                                            <InputNumber min={0} max={1_000_000} step={0.1} placeholder="1 CNY=" style={{ width: "100%" }} />
                                        </Form.Item>
                                        <CircleMinus size={16} className="mt-2 cursor-pointer text-zinc-400 hover:text-red-500" onClick={() => removeOverride(field.name)} />
                                    </Space>
                                ))}
                                <Button type="dashed" size="small" icon={<Plus size={14} />} onClick={() => add({ modelKey: "", ratio: null, pointsPerUsd: null, pointsPerCny: null })}>
                                    添加模型倍率
                                </Button>
                            </div>
                        )}
                    </Form.List>

                    <Form.Item name="sortOrder" label="排序" style={{ marginTop: 16 }} tooltip="数字越小越靠前。">
                        <InputNumber style={{ width: 160 }} />
                    </Form.Item>
                </Form>
            </Drawer>
        </main>
    );
}
