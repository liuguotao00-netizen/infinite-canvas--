import { useQuery } from "@tanstack/react-query";
import { Alert, App, Badge, Button, Descriptions, Drawer, Empty, Flex, Segmented, Skeleton, Tag, Typography } from "antd";
import { Copy, Download, Filter } from "lucide-react";
import { useEffect, useMemo, useState } from "react";

import { fetchAdminClientDiagnosticDetail, type AdminClientDiagnosticDetail } from "@/features/admin";
import { queryErrorMessage } from "@/shared/api/client";
import type { ClientDiagnosticEvent } from "@/shared/lib/client-diagnostics";
import { formatLogDateTime } from "../log-params";

type LevelFilter = "all" | "error" | "warning" | "info";

type ClientDiagnosticDetailDrawerProps = {
    reportId: string | null;
    token: string;
    onClose: () => void;
    onFilterFingerprint?: (fingerprint: string) => void;
};

const CATEGORY_LABELS: Record<string, string> = {
    runtime: "运行时",
    request: "请求",
    sync: "同步",
    canvas: "画布",
};

function normalizeLevel(raw?: string): "error" | "warning" | "info" {
    const lower = (raw || "").toLowerCase();
    if (lower === "error") return "error";
    if (lower === "warning" || lower === "warn") return "warning";
    return "info";
}

function levelColor(level: "error" | "warning" | "info") {
    if (level === "error") return "error";
    if (level === "warning") return "warning";
    return "default";
}

function levelLabel(level: "error" | "warning" | "info") {
    if (level === "error") return "错误";
    if (level === "warning") return "警告";
    return "信息";
}

function formatContextValue(value: unknown): string {
    if (value == null) return "—";
    if (typeof value === "string" || typeof value === "number" || typeof value === "boolean") return String(value);
    try {
        return JSON.stringify(value);
    } catch {
        return String(value);
    }
}

function downloadDetailJSON(detail: AdminClientDiagnosticDetail) {
    const blob = new Blob([JSON.stringify(detail, null, 2)], { type: "application/json;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    try {
        const link = document.createElement("a");
        link.href = url;
        link.download = `mfncanvas-client-diagnostic-${detail.id}.json`;
        link.rel = "noopener";
        document.body.appendChild(link);
        link.click();
        link.remove();
    } finally {
        URL.revokeObjectURL(url);
    }
}

export function ClientDiagnosticDetailDrawer({
    reportId,
    token,
    onClose,
    onFilterFingerprint,
}: ClientDiagnosticDetailDrawerProps) {
    const { message } = App.useApp();
    const [levelFilter, setLevelFilter] = useState<LevelFilter>("all");

    const detailQuery = useQuery({
        queryKey: ["admin", "client-diagnostic-detail", token, reportId],
        queryFn: ({ signal }) => fetchAdminClientDiagnosticDetail(reportId!, signal),
        enabled: Boolean(token && reportId),
    });

    const detail = detailQuery.data ?? null;
    const loading = detailQuery.isFetching;

    useEffect(() => {
        setLevelFilter("all");
    }, [reportId]);

    useEffect(() => {
        const text = queryErrorMessage(detailQuery.error, "读取客户端诊断详情失败");
        if (text) message.error(text);
    }, [detailQuery.error, detailQuery.isError, message]);

    const events = useMemo<ClientDiagnosticEvent[]>(() => detail?.payload?.events || [], [detail]);

    const levelCounts = useMemo(() => {
        const counts = { all: events.length, error: 0, warning: 0, info: 0 };
        for (const event of events) {
            counts[normalizeLevel(event.level)] += 1;
        }
        return counts;
    }, [events]);

    const filteredEvents = useMemo(() => {
        if (levelFilter === "all") return events;
        return events.filter((event) => normalizeLevel(event.level) === levelFilter);
    }, [events, levelFilter]);

    const contextEntries = useMemo(() => {
        const ctx = detail?.payload?.context;
        if (!ctx || typeof ctx !== "object") return [];
        return Object.entries(ctx);
    }, [detail]);

    const copyText = async (label: string, text: string) => {
        try {
            await navigator.clipboard.writeText(text);
            message.success(`已复制 ${label}`);
        } catch {
            message.warning("复制失败，请手动选中复制");
        }
    };

    return (
        <Drawer
            title={
                <div className="flex flex-wrap items-center gap-2">
                    <span>客户端诊断详情</span>
                    {detail ? (
                        <Tag color={detail.errorCount > 0 ? "error" : "default"} className="!m-0">
                            错误 {detail.errorCount} 条
                        </Tag>
                    ) : null}
                </div>
            }
            extra={
                detail ? (
                    <Button size="small" icon={<Download size={14} />} onClick={() => downloadDetailJSON(detail)}>
                        下载原始 JSON
                    </Button>
                ) : null
            }
            open={Boolean(reportId)}
            onClose={onClose}
            size="62%"
            destroyOnHidden
        >
            {loading ? (
                <Skeleton active paragraph={{ rows: 10 }} />
            ) : detail ? (
                <Flex vertical gap={16}>
                    <Descriptions size="small" column={2} bordered title="基础元数据">
                        <Descriptions.Item label="报告编号" span={2}>
                            <Typography.Text copyable className="break-all font-mono text-xs">
                                {detail.id}
                            </Typography.Text>
                        </Descriptions.Item>
                        <Descriptions.Item label="上报时间">{formatLogDateTime(detail.createdAt)}</Descriptions.Item>
                        <Descriptions.Item label="用户">
                            {detail.username || "—"}
                            {detail.userId ? <span className="ml-1.5 font-mono text-xs text-zinc-400">({detail.userId})</span> : null}
                        </Descriptions.Item>
                        <Descriptions.Item label="画布 ID">
                            {detail.projectId ? (
                                <Typography.Text copyable className="font-mono text-xs">
                                    {detail.projectId}
                                </Typography.Text>
                            ) : (
                                "—"
                            )}
                        </Descriptions.Item>
                        <Descriptions.Item label="路由">
                            <span className="break-all font-mono text-xs">{detail.route || "—"}</span>
                        </Descriptions.Item>
                        <Descriptions.Item label="故障指纹" span={2}>
                            <Flex align="center" gap={8} wrap="wrap">
                                <Typography.Text copyable className="font-mono text-xs">
                                    {detail.fingerprint || "—"}
                                </Typography.Text>
                                {detail.fingerprint ? (
                                    <Badge
                                        count={`近 7 天同类 ${Math.max(1, detail.sameFingerprintCount || 1)} 次`}
                                        color={detail.sameFingerprintCount > 1 ? "#f59e0b" : "#71717a"}
                                    />
                                ) : null}
                                {detail.fingerprint && onFilterFingerprint ? (
                                    <Button
                                        size="small"
                                        icon={<Filter size={12} />}
                                        onClick={() => {
                                            onFilterFingerprint(detail.fingerprint);
                                            onClose();
                                        }}
                                    >
                                        筛选同类报错
                                    </Button>
                                ) : null}
                            </Flex>
                        </Descriptions.Item>
                        <Descriptions.Item label="摘要" span={2}>
                            <span className="break-words">{detail.summary || "—"}</span>
                        </Descriptions.Item>
                        <Descriptions.Item label="User-Agent" span={2}>
                            <span className="break-all font-mono text-xs text-zinc-600 dark:text-zinc-300">
                                {detail.userAgent || "—"}
                            </span>
                        </Descriptions.Item>
                    </Descriptions>

                    {contextEntries.length > 0 ? (
                        <Descriptions size="small" column={2} bordered title="环境上下文摘要">
                            {contextEntries.map(([key, value]) => (
                                <Descriptions.Item key={key} label={<span className="font-mono text-xs">{key}</span>}>
                                    <span className="break-all font-mono text-xs">{formatContextValue(value)}</span>
                                </Descriptions.Item>
                            ))}
                        </Descriptions>
                    ) : null}

                    <div className="flex flex-col gap-3">
                        <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
                            <Typography.Text strong>事件时间线（共 {events.length} 条）</Typography.Text>
                            <Segmented
                                size="small"
                                value={levelFilter}
                                onChange={(value) => setLevelFilter(value as LevelFilter)}
                                options={[
                                    { value: "all", label: `全部 (${levelCounts.all})` },
                                    { value: "error", label: `错误 (${levelCounts.error})` },
                                    { value: "warning", label: `警告 (${levelCounts.warning})` },
                                    { value: "info", label: `信息 (${levelCounts.info})` },
                                ]}
                            />
                        </Flex>

                        {filteredEvents.length === 0 ? (
                            <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="当前筛选条件下暂无事件" />
                        ) : (
                            <div className="flex flex-col gap-2">
                                {filteredEvents.map((event, index) => {
                                    const level = normalizeLevel(event.level);
                                    const categoryLabel = CATEGORY_LABELS[event.category] || event.category || "未知";
                                    return (
                                        <div
                                            key={event.id || `${event.timestamp}-${index}`}
                                            className="rounded-lg border border-zinc-200 bg-zinc-50/70 p-3 text-xs dark:border-zinc-700 dark:bg-zinc-900/50"
                                        >
                                            <Flex justify="space-between" align="center" wrap="wrap" gap={8} className="mb-1.5">
                                                <Flex align="center" gap={6} wrap="wrap">
                                                    <Tag color={levelColor(level)} className="!m-0">
                                                        {levelLabel(level)}
                                                    </Tag>
                                                    <Tag className="!m-0">{categoryLabel}</Tag>
                                                    {event.code ? <span className="rounded bg-zinc-200/80 px-1.5 py-0.5 font-mono text-[11px] text-zinc-700 dark:bg-zinc-800 dark:text-zinc-200">{event.code}</span> : null}
                                                    {typeof event.httpStatus === "number" && event.httpStatus > 0 ? (
                                                        <Tag color={event.httpStatus >= 400 ? "error" : "default"} className="!m-0 font-mono">
                                                            HTTP {event.httpStatus}
                                                        </Tag>
                                                    ) : null}
                                                    {typeof event.durationMs === "number" && event.durationMs > 0 ? (
                                                        <span className="font-mono text-[11px] text-zinc-500 dark:text-zinc-400">
                                                            {event.durationMs}ms
                                                        </span>
                                                    ) : null}
                                                </Flex>
                                                <span className="font-mono text-[11px] text-zinc-500 dark:text-zinc-400">
                                                    {event.timestamp ? formatLogDateTime(event.timestamp) : "—"}
                                                </span>
                                            </Flex>

                                            <div className="break-words text-sm text-zinc-900 dark:text-zinc-100">{event.message || "—"}</div>

                                            {(event.route || event.requestId || event.projectId || event.nodeId) ? (
                                                <Flex align="center" gap={12} wrap="wrap" className="mt-1.5 text-[11px] text-zinc-500 dark:text-zinc-400">
                                                    {event.route ? (
                                                        <span className="font-mono">路由：{event.route}</span>
                                                    ) : null}
                                                    {event.projectId ? (
                                                        <span className="font-mono">画布：{event.projectId}</span>
                                                    ) : null}
                                                    {event.nodeId ? (
                                                        <span className="font-mono">节点：{event.nodeId}</span>
                                                    ) : null}
                                                    {event.requestId ? (
                                                        <button
                                                            type="button"
                                                            onClick={() => void copyText("requestId", event.requestId!)}
                                                            className="inline-flex items-center gap-1 rounded border border-zinc-200 bg-white px-1.5 py-0.5 font-mono text-[11px] text-zinc-700 transition hover:border-blue-400 hover:text-blue-600 dark:border-zinc-700 dark:bg-zinc-800 dark:text-zinc-200"
                                                            title="点击复制 requestId"
                                                        >
                                                            <Copy size={11} aria-hidden="true" />
                                                            requestId: {event.requestId}
                                                        </button>
                                                    ) : null}
                                                </Flex>
                                            ) : null}

                                            {event.detail ? (
                                                <pre className="mt-2 max-h-48 overflow-auto whitespace-pre-wrap break-words rounded border border-zinc-200 bg-white p-2 font-mono text-[11px] leading-relaxed text-zinc-700 dark:border-zinc-700 dark:bg-zinc-950/60 dark:text-zinc-200">
                                                    {event.detail}
                                                </pre>
                                            ) : null}
                                        </div>
                                    );
                                })}
                            </div>
                        )}
                    </div>
                </Flex>
            ) : (
                <Alert type="info" title="没有客户端诊断详情" />
            )}
        </Drawer>
    );
}
