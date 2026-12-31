import { useQuery } from "@tanstack/react-query";
import { App, Button, Card, Col, DatePicker, Flex, Input, Row, Select, Statistic, Table, Tag, Tooltip, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import dayjs, { type Dayjs } from "dayjs";
import { CircleHelp, ExternalLink, RefreshCw, Search } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { useNavigate } from "react-router";

import { listAdminChannels } from "@/features/admin";
import { ADMIN_CAPABILITY_OPTIONS, formatAdminCapabilityLabel } from "@/features/admin/lib/capability-labels";
import {
    fetchAdminModelPerformance,
    type ModelPerformanceRow,
    type ModelPerformanceWindow,
} from "@/features/admin/services/model-performance";
import { queryErrorMessage } from "@/shared/api/client";
import { useUserStore } from "@/shared/stores/use-user-store";

import { ModelPerformanceCharts } from "./perf-charts";
import {
    formatCostByCurrencyMap,
    formatCreditsFromMicro,
    formatEstimatedCostMicros,
    formatPerfMs,
    formatTokensCompact,
    formatTokensPerSec,
} from "./perf-format";

const MAX_CUSTOM_RANGE_DAYS = 90;

const QUICK_WINDOWS: Array<{ label: string; value: Exclude<ModelPerformanceWindow, "custom"> }> = [
    { label: "近 1 小时", value: "1h" },
    { label: "近 24 小时", value: "24h" },
    { label: "近 7 天", value: "7d" },
    { label: "近 30 天", value: "30d" },
];

function rateColor(rate: number, count: number): string | undefined {
    if (count === 0) return undefined;
    if (rate >= 98) return "#10b981";
    if (rate >= 92) return "#f59e0b";
    return "#ef4444";
}

function rangeValueForWindow(windowVal: ModelPerformanceWindow, customRange: [Dayjs, Dayjs] | null): [Dayjs, Dayjs] {
    if (windowVal === "custom" && customRange) return customRange;
    const today = dayjs();
    if (windowVal === "30d") return [today.subtract(29, "day"), today];
    if (windowVal === "7d") return [today.subtract(6, "day"), today];
    return [today, today];
}

/** 运营监控 -> 模型性能独立大盘页（布局与 /admin 运行总览完全统一：左能力/渠道/模型筛选，右快捷日期+自定义 RangePicker）。 */
export default function AdminModelPerformancePage() {
    const { message } = App.useApp();
    const navigate = useNavigate();
    const userId = useUserStore((state) => state.user?.id ?? "");
    const [windowVal, setWindowVal] = useState<ModelPerformanceWindow>("24h");
    const [customRange, setCustomRange] = useState<[Dayjs, Dayjs] | null>(null);
    const [capability, setCapability] = useState<string>("");
    const [channelId, setChannelId] = useState<string>("");
    const [modelKeyword, setModelKeyword] = useState<string>("");
    const [debouncedModelKeyword, setDebouncedModelKeyword] = useState<string>("");

    useEffect(() => {
        const timer = window.setTimeout(() => {
            setDebouncedModelKeyword(modelKeyword);
        }, 300);
        return () => window.clearTimeout(timer);
    }, [modelKeyword]);

    const channelsQuery = useQuery({
        queryKey: ["admin", "channels", "perf-filter", userId],
        queryFn: ({ signal }) => listAdminChannels(signal),
        enabled: Boolean(userId),
        staleTime: 60_000,
    });

    const fromStr = windowVal === "custom" && customRange ? customRange[0].format("YYYY-MM-DD") : undefined;
    const toStr = windowVal === "custom" && customRange ? customRange[1].format("YYYY-MM-DD") : undefined;

    const perfQuery = useQuery({
        queryKey: ["admin", "model-performance", userId, windowVal, fromStr, toStr, capability, channelId, debouncedModelKeyword.trim()],
        queryFn: ({ signal }) =>
            fetchAdminModelPerformance(
                {
                    window: windowVal,
                    from: fromStr,
                    to: toStr,
                    capability: capability || undefined,
                    channelId: channelId || undefined,
                    model: debouncedModelKeyword.trim() || undefined,
                },
                signal,
            ),
        enabled: Boolean(userId),
        staleTime: 15_000,
    });

    const channelOptions = useMemo(
        () =>
            (channelsQuery.data?.channels ?? []).map((ch) => ({
                value: ch.id,
                label: ch.name || ch.id,
            })),
        [channelsQuery.data],
    );

    const report = perfQuery.data;
    const summary = report?.summary;
    const loading = perfQuery.isPending && Boolean(userId);
    const refreshing = perfQuery.isFetching && !perfQuery.isPending;
    const errText = queryErrorMessage(perfQuery.error, "");

    const handleQuickWindow = (next: Exclude<ModelPerformanceWindow, "custom">) => {
        setWindowVal(next);
        setCustomRange(null);
    };

    const handleRangeChange = (dates: [Dayjs | null, Dayjs | null] | null) => {
        if (dates && dates[0] && dates[1]) {
            const spanDays = Math.abs(dates[1].startOf("day").diff(dates[0].startOf("day"), "day")) + 1;
            if (spanDays > MAX_CUSTOM_RANGE_DAYS) {
                message.warning(`自定义日期跨度最多支持 ${MAX_CUSTOM_RANGE_DAYS} 天`);
                return;
            }
            setCustomRange([dates[0], dates[1]]);
            setWindowVal("custom");
        } else {
            setCustomRange(null);
            setWindowVal("24h");
        }
    };

    const effectiveLogDateRange = useMemo(() => {
        const [start, end] = rangeValueForWindow(windowVal, customRange);
        return {
            from: start.format("YYYY-MM-DD"),
            to: end.format("YYYY-MM-DD"),
        };
    }, [customRange, windowVal]);

    const columns: ColumnsType<ModelPerformanceRow> = useMemo(
        () => [
            {
                title: "模型 / 渠道",
                key: "model",
                width: 240,
                render: (_, row) => (
                    <div className="min-w-0">
                        <div className="truncate font-medium">{row.model}</div>
                        <div className="truncate text-xs text-zinc-500">{row.channelName}</div>
                    </div>
                ),
            },
            {
                title: "能力",
                dataIndex: "capability",
                width: 72,
                render: (cap: string) => <Tag>{formatAdminCapabilityLabel(cap, cap || "-")}</Tag>,
            },
            {
                title: "调用量",
                dataIndex: "requests",
                width: 92,
                align: "right",
                sorter: (a, b) => a.requests - b.requests,
                render: (v: number, row) => (
                    <span className="font-mono tabular-nums" title={`成功 ${row.succeeded} / 失败 ${row.failed}`}>
                        {v.toLocaleString()}
                    </span>
                ),
            },
            {
                title: "成功率",
                dataIndex: "successRate",
                width: 96,
                align: "right",
                sorter: (a, b) => (a.requests > 0 ? a.successRate : -1) - (b.requests > 0 ? b.successRate : -1),
                render: (rate: number, row) =>
                    row.requests > 0 ? (
                        <span className="font-mono font-medium tabular-nums" style={{ color: rateColor(rate, row.requests) }}>
                            {rate.toFixed(2)}%
                        </span>
                    ) : (
                        <span className="text-zinc-400">-</span>
                    ),
            },
            {
                title: "平均 / P95 耗时",
                dataIndex: "p95DurationMs",
                width: 142,
                align: "right",
                sorter: (a, b) => a.p95DurationMs - b.p95DurationMs,
                render: (_, row) => (
                    <span className="font-mono text-xs tabular-nums">
                        {formatPerfMs(row.avgDurationMs)} <span className="text-zinc-400">/ {formatPerfMs(row.p95DurationMs)}</span>
                    </span>
                ),
            },
            {
                title: "平均 TTFT",
                dataIndex: "avgFirstTokenMs",
                width: 100,
                align: "right",
                sorter: (a, b) => a.avgFirstTokenMs - b.avgFirstTokenMs,
                render: (v: number) => <span className="font-mono text-xs tabular-nums">{formatPerfMs(v)}</span>,
            },
            {
                title: "输出速度",
                dataIndex: "avgTokensPerSec",
                width: 108,
                align: "right",
                sorter: (a, b) => a.avgTokensPerSec - b.avgTokensPerSec,
                render: (v: number) => <span className="font-mono text-xs tabular-nums">{formatTokensPerSec(v)}</span>,
            },
            {
                title: "Token 消耗",
                dataIndex: "totalTokens",
                width: 152,
                align: "right",
                sorter: (a, b) => a.totalTokens - b.totalTokens,
                render: (_, row) =>
                    row.totalTokens > 0 ? (
                        <div className="font-mono text-xs tabular-nums">
                            <div>{formatTokensCompact(row.totalTokens)}</div>
                            <div className="text-[11px] text-zinc-400">
                                入 {formatTokensCompact(row.inputTokens)} / 出 {formatTokensCompact(row.outputTokens)}
                            </div>
                        </div>
                    ) : (
                        <span className="text-zinc-400">—</span>
                    ),
            },
            {
                title: "缓存命中",
                dataIndex: "cacheHitRate",
                width: 92,
                align: "right",
                sorter: (a, b) => a.cacheHitRate - b.cacheHitRate,
                render: (v: number, row) =>
                    row.inputTokens > 0 ? (
                        <span className="font-mono text-xs tabular-nums" style={{ color: v >= 30 ? "#10b981" : undefined }}>
                            {v.toFixed(1)}%
                        </span>
                    ) : (
                        <span className="text-zinc-400">—</span>
                    ),
            },
            {
                title: "算力 / 估算成本",
                dataIndex: "settledCreditsMicrocredits",
                width: 148,
                align: "right",
                sorter: (a, b) => a.settledCreditsMicrocredits - b.settledCreditsMicrocredits,
                render: (_, row) => (
                    <div className="font-mono text-xs tabular-nums">
                        <div>{formatCreditsFromMicro(row.settledCreditsMicrocredits)} 点</div>
                        <div className="text-[11px] text-zinc-400">{formatEstimatedCostMicros(row.estimatedCostMicros, row.currency)}</div>
                    </div>
                ),
            },
            {
                title: "切线",
                dataIndex: "failoverRequests",
                width: 68,
                align: "right",
                sorter: (a, b) => a.failoverRequests - b.failoverRequests,
                render: (v: number) => <span className="font-mono text-xs tabular-nums">{v > 0 ? v : "—"}</span>,
            },
            {
                title: "排错",
                key: "action",
                width: 80,
                align: "right",
                render: (_, row) => (
                    <Button
                        size="small"
                        type="link"
                        icon={<ExternalLink size={12} />}
                        onClick={() => {
                            const search = new URLSearchParams();
                            if (row.channelId) search.set("channelId", row.channelId);
                            if (row.model) search.set("model", row.model);
                            if (effectiveLogDateRange.from) search.set("from", effectiveLogDateRange.from);
                            if (effectiveLogDateRange.to) search.set("to", effectiveLogDateRange.to);
                            navigate(`/admin/logs?${search.toString()}`);
                        }}
                    >
                        日志
                    </Button>
                ),
            },
        ],
        [effectiveLogDateRange.from, effectiveLogDateRange.to, navigate],
    );

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16} className="w-full">
                {/* 顶部筛选条：严格对齐 /admin 运行总览风格，左放能力/渠道/模型筛选，右放快捷日期 + 自定义日期 + 刷新 */}
                <Card variant="borderless">
                    <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
                        <Flex gap={8} wrap="wrap" align="center">
                            <Select
                                allowClear
                                placeholder="全部能力"
                                style={{ width: 116 }}
                                value={capability || undefined}
                                options={ADMIN_CAPABILITY_OPTIONS}
                                onChange={(val) => setCapability(val || "")}
                            />
                            <Select
                                allowClear
                                showSearch
                                optionFilterProp="label"
                                placeholder="全部渠道"
                                style={{ width: 160 }}
                                value={channelId || undefined}
                                options={channelOptions}
                                onChange={(val) => setChannelId(val || "")}
                            />
                            <Input
                                allowClear
                                prefix={<Search size={14} className="text-zinc-400" />}
                                placeholder="按模型标识筛选"
                                style={{ width: 200 }}
                                value={modelKeyword}
                                onChange={(e) => setModelKeyword(e.target.value)}
                            />
                        </Flex>
                        <Flex gap={8} wrap="wrap" align="center">
                            <Tooltip title="仅统计模型生成 create 根请求；流式首字延迟 (TTFT) 与 tok/s 仅计入有效流式响应样本">
                                <CircleHelp size={14} className="cursor-help text-zinc-400" />
                            </Tooltip>
                            {QUICK_WINDOWS.map((item) => (
                                <Button
                                    key={item.value}
                                    type={windowVal === item.value ? "primary" : "default"}
                                    onClick={() => handleQuickWindow(item.value)}
                                >
                                    {item.label}
                                </Button>
                            ))}
                            <DatePicker.RangePicker
                                style={{ width: 240 }}
                                value={rangeValueForWindow(windowVal, customRange)}
                                disabledDate={(current, { from }) => {
                                    if (!current) return false;
                                    if (current.isAfter(dayjs().endOf("day"))) return true;
                                    if (from) {
                                        return Math.abs(current.startOf("day").diff(from.startOf("day"), "day")) >= MAX_CUSTOM_RANGE_DAYS;
                                    }
                                    return false;
                                }}
                                onChange={handleRangeChange}
                            />
                            <Tooltip title="刷新">
                                <Button icon={<RefreshCw size={14} />} loading={refreshing} onClick={() => void perfQuery.refetch()} aria-label="刷新" />
                            </Tooltip>
                        </Flex>
                    </Flex>
                </Card>

                {errText ? (
                    <Card variant="borderless">
                        <Flex align="center" gap={8}>
                            <Typography.Text type="danger">性能监控数据读取失败：{errText}</Typography.Text>
                            <Button size="small" onClick={() => void perfQuery.refetch()}>
                                重试
                            </Button>
                        </Flex>
                    </Card>
                ) : null}

                {/* 8 项核心指标：2x4 整齐布局，对齐 /admin 运行总览 Statistic 卡片体系 */}
                <Card variant="borderless" loading={loading && !report}>
                    <Row gutter={[24, 20]}>
                        <Col xs={12} md={6}>
                            <Statistic
                                title="总调用次数"
                                value={summary ? summary.totalRequests : "--"}
                                suffix={
                                    summary ? (
                                        <Typography.Text type="secondary" className="text-xs">
                                            {summary.rpm.toFixed(2)} RPM · 失败 {summary.failedRequests}
                                        </Typography.Text>
                                    ) : undefined
                                }
                            />
                        </Col>
                        <Col xs={12} md={6}>
                            <Statistic
                                title="综合成功率"
                                value={summary && summary.totalRequests > 0 ? `${summary.successRate.toFixed(2)}%` : "--"}
                                styles={summary ? { content: { color: rateColor(summary.successRate, summary.totalRequests) } } : undefined}
                            />
                        </Col>
                        <Col xs={12} md={6}>
                            <Statistic
                                title="平均 / P95 耗时"
                                value={summary ? formatPerfMs(summary.avgDurationMs) : "--"}
                                suffix={
                                    summary ? (
                                        <Typography.Text type="secondary" className="text-xs">
                                            P95 {formatPerfMs(summary.p95DurationMs)} · 切线 {summary.failoverRequests}
                                        </Typography.Text>
                                    ) : undefined
                                }
                            />
                        </Col>
                        <Col xs={12} md={6}>
                            <Statistic
                                title="流式首字延迟 (TTFT)"
                                value={summary ? formatPerfMs(summary.avgFirstTokenMs) : "--"}
                                suffix={
                                    summary && summary.ttftSampleCount > 0 ? (
                                        <Typography.Text type="secondary" className="text-xs">
                                            P95 {formatPerfMs(summary.p95FirstTokenMs)}
                                        </Typography.Text>
                                    ) : undefined
                                }
                            />
                        </Col>
                        <Col xs={12} md={6}>
                            <Statistic
                                title="平均输出速度"
                                value={summary ? formatTokensPerSec(summary.avgTokensPerSec) : "--"}
                                suffix={
                                    summary && summary.tpm > 0 ? (
                                        <Typography.Text type="secondary" className="text-xs">
                                            {formatTokensCompact(summary.tpm)} TPM
                                        </Typography.Text>
                                    ) : undefined
                                }
                            />
                        </Col>
                        <Col xs={12} md={6}>
                            <Statistic
                                title="Token 消耗总量"
                                value={summary ? formatTokensCompact(summary.totalTokens) : "--"}
                                suffix={
                                    summary && summary.totalTokens > 0 ? (
                                        <Typography.Text type="secondary" className="text-xs">
                                            入 {formatTokensCompact(summary.inputTokens)} / 出 {formatTokensCompact(summary.outputTokens)}
                                        </Typography.Text>
                                    ) : undefined
                                }
                            />
                        </Col>
                        <Col xs={12} md={6}>
                            <Statistic
                                title="Prompt Cache 命中率"
                                value={summary && summary.inputTokens > 0 ? `${summary.cacheHitRate.toFixed(1)}%` : "--"}
                                styles={summary && summary.cacheHitRate >= 30 ? { content: { color: "#10b981" } } : undefined}
                                suffix={
                                    summary && summary.cachedTokens > 0 ? (
                                        <Typography.Text type="secondary" className="text-xs">
                                            命中 {formatTokensCompact(summary.cachedTokens)}
                                        </Typography.Text>
                                    ) : undefined
                                }
                            />
                        </Col>
                        <Col xs={12} md={6}>
                            <Statistic
                                title="算力消耗 / 上游估算成本"
                                value={summary ? `${formatCreditsFromMicro(summary.settledCreditsMicrocredits)} 点` : "--"}
                                suffix={
                                    summary ? (
                                        <Typography.Text type="secondary" className="text-xs">
                                            {formatCostByCurrencyMap(summary.estimatedCostByCurrency)}
                                        </Typography.Text>
                                    ) : undefined
                                }
                            />
                        </Col>
                    </Row>
                </Card>

                <ModelPerformanceCharts series={report?.series ?? []} loading={loading} />

                <Card
                    variant="borderless"
                    title="渠道 × 模型性能与消耗排行"
                    extra={
                        <Typography.Text type="secondary" className="text-xs">
                            共 {report?.rows.length ?? 0} 条线路聚合，点击表头可排序
                        </Typography.Text>
                    }
                >
                    <Table<ModelPerformanceRow>
                        size="small"
                        rowKey={(row) => `${row.channelId}::${row.model}::${row.capability}`}
                        loading={loading}
                        dataSource={report?.rows ?? []}
                        columns={columns}
                        scroll={{ x: 1180 }}
                        pagination={{ pageSize: 20, showSizeChanger: false }}
                        locale={{ emptyText: "当前范围暂无模型调用数据" }}
                    />
                </Card>
            </Flex>
        </main>
    );
}
