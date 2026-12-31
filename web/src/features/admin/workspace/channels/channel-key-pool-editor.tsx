import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Flex, Form, Input, Popconfirm, Select, Space, Switch, Table, Tag, Tooltip, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import { Activity, Plus, RotateCcw, Trash2, X } from "lucide-react";
import { useMemo, useState } from "react";

import {
    addAdminChannelKeys,
    deleteAdminChannelKey,
    fetchAdminChannelKeyPool,
    probeAdminChannelKeys,
    recoverAdminChannelKeys,
    updateAdminChannelKey,
    type AdminChannelKeyView,
} from "@/features/admin/services/gateway-policy";
import { queryErrorMessage } from "@/shared/api/client";

const MAX_BATCH_KEY_LINES = 100;

const KEY_SELECTION_MODE_OPTIONS = [
    { value: "round_robin", label: "顺序轮询（Round-Robin）" },
    { value: "random", label: "随机负载均衡" },
];

type ChannelKeyPoolEditorProps = {
    channelId: string;
    authMode?: "aksk" | string;
    akLabel?: string;
    skLabel?: string;
    onPoolChanged?: () => void;
};

function renderKeyStatus(row: AdminChannelKeyView) {
    if (row.status === "disabled") {
        return <Tag className="!m-0">已停用</Tag>;
    }
    if (row.status === "auto_disabled") {
        return (
            <Tooltip title={row.disabledReason || "系统巡检或请求自动停用"}>
                <Tag color="error" className="!m-0">
                    自动停用
                </Tag>
            </Tooltip>
        );
    }
    if (row.coolingRemainingSeconds > 0) {
        const mins = Math.ceil(row.coolingRemainingSeconds / 60);
        const label = row.coolingRemainingSeconds >= 120 ? `熔断约 ${mins}m` : `熔断 ${row.coolingRemainingSeconds}s`;
        return (
            <Tooltip title={row.lastError || "上游报错触发单 Key 独立熔断，其余健康 Key 继续承接流量"}>
                <Tag color="warning" className="!m-0">
                    {label}
                </Tag>
            </Tooltip>
        );
    }
    return (
        <Tag color="success" className="!m-0">
            正常
        </Tag>
    );
}

/**
 * 渠道多 API Key 密钥池运维面板（独立承接抽屉「密钥池」Tab）。
 * - 顶部聚合健康数与分发策略（绑定外层 channelForm）；
 * - 原地内联展开「追加 Key」面板，消除 Drawer 套 Modal 嵌套；
 * - 列表区域自适应撑满抽屉剩余高度。
 */
export function ChannelKeyPoolEditor({ channelId, authMode, akLabel, skLabel, onPoolChanged }: ChannelKeyPoolEditorProps) {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const [inlineAddOpen, setInlineAddOpen] = useState(false);
    const [keyName, setKeyName] = useState("");
    const [rawKeysText, setRawKeysText] = useState("");
    const [akValue, setAkValue] = useState("");
    const [skValue, setSkValue] = useState("");
    const isAkSk = authMode === "aksk";

    const poolQuery = useQuery({
        queryKey: ["admin", "channels", channelId, "keys"],
        queryFn: ({ signal }) => fetchAdminChannelKeyPool(channelId, signal),
        enabled: Boolean(channelId),
    });

    const syncPool = (next: Awaited<ReturnType<typeof fetchAdminChannelKeyPool>>) => {
        queryClient.setQueryData(["admin", "channels", channelId, "keys"], next);
        // 失效渠道、渠道模型与逻辑模型相关缓存，确保状态、健康度与可用性实时同步。
        void queryClient.invalidateQueries({ queryKey: ["admin", "channels"] });
        void queryClient.invalidateQueries({ queryKey: ["admin", "channel-models"] });
        void queryClient.invalidateQueries({ queryKey: ["admin", "logical-models"] });
        onPoolChanged?.();
    };

    const parsedRawKeyCount = useMemo(
        () =>
            rawKeysText
                .split(/\r?\n/)
                .map((line) => line.trim())
                .filter(Boolean).length,
        [rawKeysText],
    );
    const exceedsBatchLimit = !isAkSk && parsedRawKeyCount > MAX_BATCH_KEY_LINES;

    const addMutation = useMutation({
        mutationFn: () => {
            if (isAkSk) {
                const ak = akValue.trim();
                const sk = skValue.trim();
                if (!ak || !sk) {
                    return Promise.reject(new Error(`请同时填写 ${akLabel || "Access Key"} 与 ${skLabel || "Secret Key"}`));
                }
                return addAdminChannelKeys(channelId, { name: keyName.trim(), apiKeys: [`${ak}:${sk}`] });
            }
            if (parsedRawKeyCount === 0) {
                return Promise.reject(new Error("请至少输入 1 把 API Key"));
            }
            if (parsedRawKeyCount > MAX_BATCH_KEY_LINES) {
                return Promise.reject(new Error(`单次批量导入最多支持 ${MAX_BATCH_KEY_LINES} 行 Key（当前 ${parsedRawKeyCount} 行）`));
            }
            return addAdminChannelKeys(channelId, { name: keyName.trim(), rawText: rawKeysText });
        },
        onSuccess: (next) => {
            syncPool(next);
            setInlineAddOpen(false);
            setKeyName("");
            setRawKeysText("");
            setAkValue("");
            setSkValue("");
            message.success(`已更新密钥池，当前共 ${next.summary.totalKeys} 把 Key`);
        },
        onError: (err) => message.error(queryErrorMessage(err, "添加 API Key 失败")),
    });

    const toggleMutation = useMutation({
        mutationFn: ({ keyId, enabled }: { keyId: string; enabled: boolean }) =>
            updateAdminChannelKey(channelId, keyId, { status: enabled ? "active" : "disabled" }),
        onSuccess: (next) => {
            syncPool(next);
            message.success("已更新密钥状态");
        },
        onError: (err) => message.error(queryErrorMessage(err, "更新密钥状态失败")),
    });

    const deleteMutation = useMutation({
        mutationFn: (keyId: string) => deleteAdminChannelKey(channelId, keyId),
        onSuccess: (next) => {
            syncPool(next);
            message.success("已删除密钥");
        },
        onError: (err) => message.error(queryErrorMessage(err, "删除密钥失败")),
    });

    const recoverMutation = useMutation({
        mutationFn: () => recoverAdminChannelKeys(channelId),
        onSuccess: (next) => {
            syncPool(next);
            message.success("已恢复全部异常/熔断密钥");
        },
        onError: (err) => message.error(queryErrorMessage(err, "一键恢复失败")),
    });

    const probeMutation = useMutation({
        mutationFn: () => probeAdminChannelKeys(channelId),
        onSuccess: (next) => {
            syncPool(next);
            message.success(`探活完成：${next.summary.healthyKeys}/${next.summary.totalKeys} 把 Key 健康`);
        },
        onError: (err) => message.error(queryErrorMessage(err, "探活失败")),
    });

    const pool = poolQuery.data;
    const summary = pool?.summary;
    const hasAbnormal = Boolean(summary && (summary.autoDisabledKeys > 0 || summary.coolingKeys > 0));
    const canSubmitAdd = isAkSk ? Boolean(akValue.trim() && skValue.trim()) : parsedRawKeyCount > 0 && !exceedsBatchLimit;

    const columns: ColumnsType<AdminChannelKeyView> = [
        {
            title: "密钥（脱敏）",
            dataIndex: "maskedKey",
            render: (val: string, row) => (
                <div className="min-w-0">
                    <div className="font-mono text-xs font-medium">{val || "****"}</div>
                    {row.name ? <div className="truncate text-[11px] text-[var(--ant-color-text-tertiary)]">{row.name}</div> : null}
                </div>
            ),
        },
        {
            title: "状态",
            key: "status",
            width: 112,
            render: (_, row) => renderKeyStatus(row),
        },
        {
            title: "探测",
            key: "probe",
            width: 96,
            align: "right",
            render: (_, row) =>
                row.lastCheckedAt ? (
                    <Tooltip title={row.lastError || `探测于 ${new Date(row.lastCheckedAt).toLocaleString("zh-CN")}`}>
                        <span
                            className={`font-mono text-xs tabular-nums ${
                                row.lastProbeOk ? "text-[var(--ant-color-success)]" : "text-[var(--ant-color-error)]"
                            }`}
                        >
                            {row.lastProbeOk ? `${row.lastProbeLatencyMs}ms` : "失败"}
                        </span>
                    </Tooltip>
                ) : (
                    <span className="text-xs text-[var(--ant-color-text-quaternary)]">—</span>
                ),
        },
        {
            title: "操作",
            key: "actions",
            width: 96,
            align: "right",
            render: (_, row) => (
                <Space size={6}>
                    <Switch
                        size="small"
                        checked={row.status === "active"}
                        loading={toggleMutation.isPending && toggleMutation.variables?.keyId === row.id}
                        onChange={(checked) => toggleMutation.mutate({ keyId: row.id, enabled: checked })}
                    />
                    <Popconfirm
                        title="确认删除这把 API Key？"
                        okText="删除"
                        cancelText="取消"
                        okButtonProps={{ danger: true }}
                        onConfirm={() => deleteMutation.mutate(row.id)}
                    >
                        <Button type="text" danger size="small" icon={<Trash2 size={13} />} aria-label="删除密钥" />
                    </Popconfirm>
                </Space>
            ),
        },
    ];

    return (
        <div className="flex min-h-0 flex-1 flex-col gap-3">
            {/* 顶部紧凑汇总与分发策略条 */}
            <div className="shrink-0 space-y-3 rounded-lg border border-[var(--ant-color-border-secondary)] bg-[var(--ant-color-fill-quaternary)] p-3">
                <Flex justify="space-between" align="center" wrap="wrap" gap={10}>
                    <div>
                        <div className="text-[11px] text-[var(--ant-color-text-tertiary)]">密钥健康</div>
                        <div className="mt-0.5 text-sm font-semibold tabular-nums">
                            {summary ? (
                                <>
                                    <span
                                        className={
                                            summary.healthyKeys === 0 && summary.totalKeys > 0
                                                ? "text-[var(--ant-color-error)]"
                                                : undefined
                                        }
                                    >
                                        {summary.healthyKeys}
                                    </span>
                                    <span className="text-xs font-normal text-[var(--ant-color-text-tertiary)]">
                                        {" "}
                                        / {summary.totalKeys} 可用
                                    </span>
                                </>
                            ) : (
                                "—"
                            )}
                        </div>
                    </div>

                    <Space size={6} wrap>
                        {hasAbnormal ? (
                            <Button
                                size="small"
                                icon={<RotateCcw size={12} />}
                                loading={recoverMutation.isPending}
                                onClick={() => recoverMutation.mutate()}
                            >
                                恢复异常 Key
                            </Button>
                        ) : null}
                        <Button
                            size="small"
                            icon={<Activity size={12} />}
                            loading={probeMutation.isPending}
                            onClick={() => probeMutation.mutate()}
                        >
                            测活
                        </Button>
                        <Button
                            size="small"
                            type={inlineAddOpen ? "default" : "primary"}
                            icon={inlineAddOpen ? <X size={12} /> : <Plus size={12} />}
                            onClick={() => setInlineAddOpen((prev) => !prev)}
                        >
                            {inlineAddOpen ? "收起输入" : "追加 Key"}
                        </Button>
                    </Space>
                </Flex>

                <div className="border-t border-[var(--ant-color-border-secondary)] pt-2.5">
                    <Form.Item name="keySelectionMode" label="多 Key 分发策略" initialValue="round_robin" className="!mb-0 max-w-xs">
                        <Select size="small" options={KEY_SELECTION_MODE_OPTIONS} />
                    </Form.Item>
                </div>
            </div>

            {/* 原地内联展开的追加 Key 面板（替代嵌套 Modal） */}
            {inlineAddOpen ? (
                <div className="shrink-0 space-y-2.5 rounded-lg border border-[var(--ant-color-primary-border)] bg-[var(--ant-color-bg-container)] p-3">
                    <Flex justify="space-between" align="center">
                        <Typography.Text strong className="text-xs">
                            {isAkSk ? "追加双密钥凭据（AK/SK）" : "批量追加 API Key（每行一把，自动去重并独立加密）"}
                        </Typography.Text>
                        <Button type="text" size="small" icon={<X size={13} />} onClick={() => setInlineAddOpen(false)} />
                    </Flex>
                    <Input
                        size="small"
                        value={keyName}
                        onChange={(e) => setKeyName(e.target.value)}
                        placeholder="可选备注标签，例如：主账号池 / 备用账号"
                        maxLength={80}
                    />
                    {isAkSk ? (
                        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                            <Input.Password
                                size="small"
                                autoComplete="new-password"
                                value={akValue}
                                onChange={(e) => setAkValue(e.target.value)}
                                placeholder={`填写 ${akLabel || "Access Key"}`}
                            />
                            <Input.Password
                                size="small"
                                autoComplete="new-password"
                                value={skValue}
                                onChange={(e) => setSkValue(e.target.value)}
                                placeholder={`填写 ${skLabel || "Secret Key"}`}
                            />
                        </div>
                    ) : (
                        <>
                            <Alert
                                type="warning"
                                showIcon
                                title={`多 Key 批量导入说明（单次上限 ${MAX_BATCH_KEY_LINES} 行）`}
                                description="每行一把密钥；重复密钥自动去重并保留最新备注，导入后立即参与线上流量轮询，请务必核对密钥归属当前渠道接口地址。"
                            />
                            <Input.TextArea
                                rows={3}
                                value={rawKeysText}
                                onChange={(e) => setRawKeysText(e.target.value)}
                                placeholder={"sk-xxxx-key-1\nsk-xxxx-key-2"}
                                className="font-mono text-xs"
                                status={exceedsBatchLimit ? "error" : undefined}
                            />
                            {exceedsBatchLimit ? (
                                <Typography.Text type="danger" className="text-xs">
                                    已超出单次 {MAX_BATCH_KEY_LINES} 行上限（当前 {parsedRawKeyCount} 行），请分批导入。
                                </Typography.Text>
                            ) : parsedRawKeyCount > 0 ? (
                                <Typography.Text type="secondary" className="text-xs">
                                    已识别 {parsedRawKeyCount} / {MAX_BATCH_KEY_LINES} 行密钥
                                </Typography.Text>
                            ) : null}
                        </>
                    )}
                    <Flex justify="end" gap={8}>
                        <Button size="small" onClick={() => setInlineAddOpen(false)}>
                            取消
                        </Button>
                        <Button
                            size="small"
                            type="primary"
                            loading={addMutation.isPending}
                            disabled={!canSubmitAdd}
                            onClick={() => addMutation.mutate()}
                        >
                            加密保存并加入池
                        </Button>
                    </Flex>
                </div>
            ) : null}

            {/* 全高 Key 池列表 */}
            <div className="min-h-0 flex-1 overflow-y-auto rounded-lg border border-[var(--ant-color-border-secondary)]">
                <Table<AdminChannelKeyView>
                    size="small"
                    rowKey="id"
                    pagination={false}
                    loading={poolQuery.isLoading}
                    dataSource={pool?.keys ?? []}
                    columns={columns}
                    locale={{ emptyText: "暂未配置 API Key，点击右上角「追加 Key」支持单条或多行批量粘贴" }}
                />
            </div>
        </div>
    );
}
