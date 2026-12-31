import { Alert, Collapse, Descriptions, Drawer, Empty, Flex, Space, Switch, Table, Tag, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import dayjs from "dayjs";
import { useMemo, useState } from "react";

import type { AdminAuditEvent } from "@/features/admin";
import { formatAuditMetadataKey, formatAuditMetadataValue, getAuditActionMeta } from "./audit-event-format";

export const AUDIT_TARGET_TYPE_OPTIONS = [
    { value: "user", label: "用户 (user)" },
    { value: "user_group", label: "用户组 (user_group)" },
    { value: "model_channel", label: "模型渠道 (model_channel)" },
    { value: "channel_model", label: "渠道模型 (channel_model)" },
    { value: "logical_model", label: "前台模型 (logical_model)" },
    { value: "capability_template", label: "能力模板 (capability_template)" },
    { value: "billing_order", label: "计费账单 (billing_order)" },
    { value: "payment_provider", label: "支付渠道 (payment_provider)" },
    { value: "payment_anomaly", label: "支付异常 (payment_anomaly)" },
    { value: "payment_reconciliation_run", label: "支付对账 (payment_reconciliation_run)" },
    { value: "storage", label: "存储设置 (storage)" },
    { value: "resource", label: "资源对象 (resource)" },
    { value: "resource_offload_job", label: "补传任务 (resource_offload_job)" },
    { value: "plugin", label: "插件 (plugin)" },
    { value: "system_setting", label: "系统设置 (system_setting)" },
    { value: "gateway_policy", label: "网关调度与安全策略 (gateway_policy)" },
    { value: "prompt", label: "提示词 (prompt)" },
    { value: "prompt_category", label: "提示词分类 (prompt_category)" },
    { value: "knowledge_source", label: "知识源 (knowledge_source)" },
    { value: "knowledge_entry", label: "知识条目 (knowledge_entry)" },
    { value: "pose_library_source", label: "姿势库来源 (pose_library_source)" },
    { value: "pose_library_item", label: "姿势库条目 (pose_library_item)" },
    { value: "topup_product", label: "充值/会员商品 (topup_product)" },
    { value: "redeem_batch", label: "兑换码批次 (redeem_batch)" },
    { value: "membership", label: "会员销售 (membership)" },
    { value: "banner_announcement", label: "横幅公告 (banner_announcement)" },
    { value: "api_call_log", label: "接口日志 (api_call_log)" },
    { value: "client_diagnostic_report", label: "客户端诊断 (client_diagnostic_report)" },
];

const AUDIT_TARGET_TYPE_LABEL_MAP = new Map(AUDIT_TARGET_TYPE_OPTIONS.map((item) => [item.value, item.label]));

function formatAuditTargetType(targetType?: string): string {
    if (!targetType) return "-";
    return AUDIT_TARGET_TYPE_LABEL_MAP.get(targetType) ?? targetType;
}

/** 仅返回纯中文对象类型标签（去除括号内英文 code），便于在表格与详情卡片紧凑可读展示。 */
export function formatAuditTargetTypeShort(targetType?: string): string {
    const full = formatAuditTargetType(targetType);
    const idx = full.indexOf(" (");
    return idx > 0 ? full.slice(0, idx) : full;
}

type DiffStatus = "added" | "removed" | "changed" | "unchanged";

type AuditDiffRow = {
    key: string;
    beforeText: string;
    afterText: string;
    status: DiffStatus;
};

type ParsedAuditMetadata =
    | { kind: "empty" }
    | { kind: "raw"; text: string }
    | { kind: "json"; entries: Array<{ key: string; label: string; valueText: string }>; prettyJson: string }
    | {
          kind: "diff";
          rows: AuditDiffRow[];
          extraJson: string | null;
          prettyJson: string;
      };

function isPlainRecord(value: unknown): value is Record<string, unknown> {
    return typeof value === "object" && value !== null && !Array.isArray(value);
}

function stableNormalize(value: unknown): unknown {
    if (Array.isArray(value)) {
        return value.map(stableNormalize);
    }
    if (isPlainRecord(value)) {
        const sorted: Record<string, unknown> = {};
        for (const key of Object.keys(value).sort()) {
            sorted[key] = stableNormalize(value[key]);
        }
        return sorted;
    }
    return value;
}

function valuesEqual(left: unknown, right: unknown): boolean {
    if (Object.is(left, right)) return true;
    try {
        return JSON.stringify(stableNormalize(left)) === JSON.stringify(stableNormalize(right));
    } catch {
        return false;
    }
}

function formatDiffValue(value: unknown, present: boolean): string {
    if (!present) return "—";
    if (value === null) return "null";
    if (value === undefined) return "undefined";
    if (typeof value === "string") return value;
    if (typeof value === "number" || typeof value === "boolean") return String(value);
    try {
        return JSON.stringify(value, null, 2);
    } catch {
        return String(value);
    }
}

/**
 * 递归比对 before/after，为扁平或嵌套对象生成逐键 Diff 行，便于在管理端直观高亮变更字段。
 */
function buildDiffRows(beforeVal: unknown, afterVal: unknown, prefix = ""): AuditDiffRow[] {
    const beforeIsObj = isPlainRecord(beforeVal);
    const afterIsObj = isPlainRecord(afterVal);

    if (beforeIsObj || afterIsObj) {
        if ((beforeIsObj && (afterIsObj || afterVal === null || afterVal === undefined)) || (afterIsObj && (beforeIsObj || beforeVal === null || beforeVal === undefined))) {
            const left = beforeIsObj ? beforeVal : {};
            const right = afterIsObj ? afterVal : {};
            const keys = Array.from(new Set([...Object.keys(left), ...Object.keys(right)])).sort();
            const rows: AuditDiffRow[] = [];
            for (const key of keys) {
                const path = prefix ? `${prefix}.${key}` : key;
                const hasLeft = Object.prototype.hasOwnProperty.call(left, key);
                const hasRight = Object.prototype.hasOwnProperty.call(right, key);
                const leftChild = hasLeft ? left[key] : undefined;
                const rightChild = hasRight ? right[key] : undefined;

                if (hasLeft && hasRight && isPlainRecord(leftChild) && isPlainRecord(rightChild)) {
                    rows.push(...buildDiffRows(leftChild, rightChild, path));
                    continue;
                }

                let status: DiffStatus = "unchanged";
                if (!hasLeft && hasRight) {
                    status = "added";
                } else if (hasLeft && !hasRight) {
                    status = "removed";
                } else if (!valuesEqual(leftChild, rightChild)) {
                    status = "changed";
                }

                rows.push({
                    key: path,
                    beforeText: formatDiffValue(leftChild, hasLeft),
                    afterText: formatDiffValue(rightChild, hasRight),
                    status,
                });
            }
            return rows;
        }
    }

    const equal = valuesEqual(beforeVal, afterVal);
    return [
        {
            key: prefix || "(值)",
            beforeText: formatDiffValue(beforeVal, beforeVal !== undefined),
            afterText: formatDiffValue(afterVal, afterVal !== undefined),
            status: equal ? "unchanged" : "changed",
        },
    ];
}

function parseAuditMetadata(raw?: string): ParsedAuditMetadata {
    const trimmed = (raw ?? "").trim();
    if (!trimmed || trimmed === "null") {
        return { kind: "empty" };
    }
    let parsed: unknown;
    try {
        parsed = JSON.parse(trimmed);
    } catch {
        return { kind: "raw", text: raw ?? "" };
    }
    if (parsed === null || parsed === undefined) {
        return { kind: "empty" };
    }
    const prettyJson = JSON.stringify(parsed, null, 2);
    if (
        isPlainRecord(parsed) &&
        Object.prototype.hasOwnProperty.call(parsed, "before") &&
        Object.prototype.hasOwnProperty.call(parsed, "after")
    ) {
        const rows = buildDiffRows(parsed.before, parsed.after);
        const extraEntries = Object.entries(parsed).filter(([key]) => key !== "before" && key !== "after");
        const extraJson = extraEntries.length > 0 ? JSON.stringify(Object.fromEntries(extraEntries), null, 2) : null;
        return { kind: "diff", rows, extraJson, prettyJson };
    }
    const entries = isPlainRecord(parsed)
        ? Object.entries(parsed).map(([key, value]) => ({
              key,
              label: formatAuditMetadataKey(key),
              valueText: formatAuditMetadataValue(key, value),
          }))
        : [];
    return { kind: "json", entries, prettyJson };
}

const DIFF_STATUS_META: Record<DiffStatus, { label: string; color: string }> = {
    added: { label: "新增", color: "success" },
    removed: { label: "删除", color: "error" },
    changed: { label: "修改", color: "warning" },
    unchanged: { label: "未变更", color: "default" },
};

type AuditEventDetailDrawerProps = {
    event: AdminAuditEvent | null;
    onClose: () => void;
};

export function AuditEventDetailDrawer({ event, onClose }: AuditEventDetailDrawerProps) {
    const [onlyChanged, setOnlyChanged] = useState(false);

    const parsed = useMemo(() => parseAuditMetadata(event?.metadataJson), [event?.metadataJson]);

    const diffColumns: ColumnsType<AuditDiffRow> = [
        {
            title: "字段",
            dataIndex: "key",
            width: 180,
            render: (value: string) => <Typography.Text code>{value}</Typography.Text>,
        },
        {
            title: "变更",
            dataIndex: "status",
            width: 84,
            render: (status: DiffStatus) => {
                const meta = DIFF_STATUS_META[status];
                return <Tag color={meta.color}>{meta.label}</Tag>;
            },
        },
        {
            title: "变更前 (Before)",
            dataIndex: "beforeText",
            render: (text: string, row: AuditDiffRow) => (
                <pre
                    className={`m-0 whitespace-pre-wrap break-all rounded px-2 py-1 font-mono text-xs ${
                        row.status === "removed" || row.status === "changed"
                            ? "bg-red-500/10 text-red-700 dark:text-red-300"
                            : "text-neutral-600 dark:text-neutral-300"
                    }`}
                >
                    {text}
                </pre>
            ),
        },
        {
            title: "变更后 (After)",
            dataIndex: "afterText",
            render: (text: string, row: AuditDiffRow) => (
                <pre
                    className={`m-0 whitespace-pre-wrap break-all rounded px-2 py-1 font-mono text-xs ${
                        row.status === "added" || row.status === "changed"
                            ? "bg-emerald-500/10 text-emerald-700 dark:text-emerald-300"
                            : "text-neutral-600 dark:text-neutral-300"
                    }`}
                >
                    {text}
                </pre>
            ),
        },
    ];

    const visibleDiffRows =
        parsed.kind === "diff"
            ? onlyChanged
                ? parsed.rows.filter((row) => row.status !== "unchanged")
                : parsed.rows
            : [];
    const changedCount = parsed.kind === "diff" ? parsed.rows.filter((row) => row.status !== "unchanged").length : 0;

    const actionMeta = getAuditActionMeta(event?.action);

    return (
        <Drawer
            title={
                event ? (
                    <Space size={8}>
                        <span>审计事件详情</span>
                        <Tag color={actionMeta.color} className="!m-0">
                            {actionMeta.label}
                        </Tag>
                    </Space>
                ) : (
                    "审计事件详情"
                )
            }
            size={760}
            open={Boolean(event)}
            onClose={() => {
                setOnlyChanged(false);
                onClose();
            }}
            destroyOnHidden
        >
            {event ? (
                <Flex vertical gap={16}>
                    <Descriptions bordered size="small" column={2}>
                        <Descriptions.Item label="事件名称">
                            <Space size={6} wrap>
                                <Tag color={actionMeta.color} className="!m-0">
                                    {actionMeta.label}
                                </Tag>
                                <Typography.Text code className="!text-xs">
                                    {event.action}
                                </Typography.Text>
                            </Space>
                        </Descriptions.Item>
                        <Descriptions.Item label="发生时间">
                            {event.createdAt ? dayjs(event.createdAt).format("YYYY-MM-DD HH:mm:ss") : "-"}
                        </Descriptions.Item>
                        <Descriptions.Item label="事件摘要" span={2}>
                            <Typography.Text strong>{event.summary || "-"}</Typography.Text>
                        </Descriptions.Item>
                        <Descriptions.Item label="操作者">
                            {event.actorUsername ? (
                                <Flex vertical gap={2}>
                                    <Typography.Text strong>{event.actorUsername}</Typography.Text>
                                    {event.actorUserId ? (
                                        <Typography.Text type="secondary" copyable className="!text-xs">
                                            {event.actorUserId}
                                        </Typography.Text>
                                    ) : null}
                                </Flex>
                            ) : event.actorUserId ? (
                                <Typography.Text copyable>{event.actorUserId}</Typography.Text>
                            ) : (
                                "系统"
                            )}
                        </Descriptions.Item>
                        <Descriptions.Item label="操作对象">
                            <Flex vertical gap={2}>
                                <Space size={6} wrap>
                                    <Tag className="!m-0">{formatAuditTargetTypeShort(event.targetType)}</Tag>
                                    {event.targetLabel ? <Typography.Text strong>{event.targetLabel}</Typography.Text> : null}
                                </Space>
                                {event.targetId ? (
                                    <Typography.Text type="secondary" copyable className="!text-xs">
                                        {event.targetId}
                                    </Typography.Text>
                                ) : null}
                            </Flex>
                        </Descriptions.Item>
                        <Descriptions.Item label="事件 ID" span={2}>
                            <Typography.Text type="secondary" copyable className="!text-xs">
                                {event.id}
                            </Typography.Text>
                        </Descriptions.Item>
                    </Descriptions>

                    {parsed.kind === "empty" ? (
                        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="该审计事件无附加元数据" />
                    ) : parsed.kind === "raw" ? (
                        <Flex vertical gap={8}>
                            <Alert type="warning" showIcon title="原始元数据非标准 JSON，已按纯文本安全展示" />
                            <pre
                                data-testid="audit-metadata-raw"
                                className="m-0 max-h-[420px] overflow-auto whitespace-pre-wrap break-all rounded-md border border-neutral-200 bg-neutral-50 p-3 font-mono text-xs dark:border-neutral-800 dark:bg-neutral-900"
                            >
                                {parsed.text}
                            </pre>
                        </Flex>
                    ) : parsed.kind === "json" ? (
                        <Flex vertical gap={12}>
                            {parsed.entries.length > 0 ? (
                                <Descriptions bordered size="small" column={1} title="事件参数明细">
                                    {parsed.entries.map((entry) => (
                                        <Descriptions.Item
                                            key={entry.key}
                                            label={
                                                <Space size={4}>
                                                    <span>{entry.label}</span>
                                                    {entry.label !== entry.key ? (
                                                        <Typography.Text type="secondary" className="!text-xs">
                                                            ({entry.key})
                                                        </Typography.Text>
                                                    ) : null}
                                                </Space>
                                            }
                                        >
                                            <Typography.Text className="break-all">{entry.valueText}</Typography.Text>
                                        </Descriptions.Item>
                                    ))}
                                </Descriptions>
                            ) : null}
                            <Flex vertical gap={6}>
                                <Typography.Text strong>原始结构化元数据 (JSON)</Typography.Text>
                                <pre
                                    data-testid="audit-metadata-json"
                                    className="m-0 max-h-[420px] overflow-auto whitespace-pre-wrap break-all rounded-md border border-neutral-200 bg-neutral-50 p-3 font-mono text-xs dark:border-neutral-800 dark:bg-neutral-900"
                                >
                                    {parsed.prettyJson}
                                </pre>
                            </Flex>
                        </Flex>
                    ) : (
                        <Flex vertical gap={12}>
                            <Flex justify="space-between" align="center" wrap gap={8}>
                                <Space>
                                    <Typography.Text strong>变更前后对比 (Before / After Diff)</Typography.Text>
                                    <Tag color={changedCount > 0 ? "warning" : "default"}>
                                        共 {parsed.rows.length} 项 · 变更 {changedCount} 项
                                    </Tag>
                                </Space>
                                <Space size={6}>
                                    <Typography.Text type="secondary" className="text-xs">
                                        仅看变更字段
                                    </Typography.Text>
                                    <Switch
                                        size="small"
                                        aria-label="仅看变更字段"
                                        checked={onlyChanged}
                                        onChange={setOnlyChanged}
                                    />
                                </Space>
                            </Flex>
                            <Table<AuditDiffRow>
                                data-testid="audit-diff-table"
                                rowKey="key"
                                size="small"
                                pagination={false}
                                columns={diffColumns}
                                dataSource={visibleDiffRows}
                                locale={{ emptyText: onlyChanged ? "无变更字段" : "无对比项" }}
                                scroll={{ x: 640 }}
                            />
                            {parsed.extraJson ? (
                                <Flex vertical gap={6}>
                                    <Typography.Text strong>其余附加元数据</Typography.Text>
                                    <pre
                                        data-testid="audit-metadata-extra"
                                        className="m-0 max-h-[240px] overflow-auto whitespace-pre-wrap break-all rounded-md border border-neutral-200 bg-neutral-50 p-3 font-mono text-xs dark:border-neutral-800 dark:bg-neutral-900"
                                    >
                                        {parsed.extraJson}
                                    </pre>
                                </Flex>
                            ) : null}
                            <Collapse
                                size="small"
                                items={[
                                    {
                                        key: "raw-json",
                                        label: "查看完整格式化 JSON",
                                        children: (
                                            <pre
                                                data-testid="audit-metadata-full-json"
                                                className="m-0 max-h-[320px] overflow-auto whitespace-pre-wrap break-all font-mono text-xs"
                                            >
                                                {parsed.prettyJson}
                                            </pre>
                                        ),
                                    },
                                ]}
                            />
                        </Flex>
                    )}
                </Flex>
            ) : null}
        </Drawer>
    );
}
