"use client";

import { Area, AreaChart, CartesianGrid, Legend, Line, ResponsiveContainer, Tooltip as RechartsTooltip, XAxis, YAxis } from "recharts";
import { App, Button, Card, Col, DatePicker, Empty, Flex, Row, Select, Statistic, Table, Tabs, Tag, Tooltip, Typography } from "antd";
import { DownloadOutlined, QuestionCircleOutlined, ReloadOutlined } from "@ant-design/icons";
import dayjs from "dayjs";
import { useEffect, useMemo, useRef, useState } from "react";
import { useSearchParams } from "react-router";

import type { AdminAnalytics, AnalyticsModelRow, AnalyticsUserRow, AnalyticsFailureRow, AnalyticsFilters } from "@/services/api/admin";
import { exportAdminAnalytics, fetchAdminAnalytics, fetchAdminSettings, fetchAdminSmsStats, fetchAdminUsers } from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

import { browserTimeZone, localDefaultRange, localRangePreset } from "@/app/(admin)/admin/logs/log-params";

const SCALE = 1_000_000;
const DEFAULT_RANGE = localDefaultRange();
const RANGE_PRESETS = [
    { label: "近 7 天", value: 7 },
    { label: "近 30 天", value: 30 },
    { label: "近 90 天", value: 90 },
];
const TREND_OPTIONS = [
    { label: "任务与请求", value: "volume" },
    { label: "请求质量", value: "quality" },
    { label: "用户活跃", value: "activity" },
];

export function AdminOverviewView() {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [searchParams, setSearchParams] = useSearchParams();
    const fromDay = searchParams.get("from") || "";
    const toDay = searchParams.get("to") || "";
    const userId = searchParams.get("userId") || "";
    const modelFilter = searchParams.get("model") || "";
    const channelId = searchParams.get("channelId") || "";
    const capability = searchParams.get("capability") || "";

    const [data, setData] = useState<AdminAnalytics | null>(null);
    const [loading, setLoading] = useState(true);
    const [refreshing, setRefreshing] = useState(false);
    const [error, setError] = useState("");
    const [trendMetric, setTrendMetric] = useState("volume");
    const [analysisTab, setAnalysisTab] = useState("models");
    const [exporting, setExporting] = useState(false);
    const [userOptions, setUserOptions] = useState<{ value: string; label: string }[]>([]);
    const [channelOptions, setChannelOptions] = useState<{ value: string; label: string }[]>([]);
    const [modelOptions, setModelOptions] = useState<string[]>([]);
    const [smsStats, setSmsStats] = useState<{ todayTotal: number; todaySent: number; todayFailed: number; todayPending: number; successRate: number } | null>(null);
    const sequenceRef = useRef(0);

    const filters: AnalyticsFilters = useMemo(
        () => ({ from: fromDay || DEFAULT_RANGE.from, to: toDay || DEFAULT_RANGE.to, tz: browserTimeZone(), userId: userId || undefined, model: modelFilter || undefined, channelId: channelId || undefined, capability: capability || undefined }),
        [fromDay, toDay, userId, modelFilter, channelId, capability],
    );

    useEffect(() => {
        if (!token) return;
        void fetchAdminUsers(token, { page: 1, pageSize: 100 }).then((result) => setUserOptions(result.items.map((user) => ({ value: user.id, label: user.username || user.id })))).catch(() => undefined);
        void fetchAdminSettings(token).then((settings) => {
            const channels = settings.private.channels || [];
            setChannelOptions(channels.map((channel) => ({ value: channel.id, label: channel.name || channel.id })));
            const names = new Set<string>();
            channels.forEach((channel) => channel.models?.forEach((name) => names.add(name)));
            setModelOptions([...names].sort());
        }).catch(() => undefined);
    }, [token]);

    useEffect(() => {
        if (!token) {
            setSmsStats(null);
            return;
        }
        void fetchAdminSmsStats(token).then(setSmsStats).catch(() => setSmsStats(null));
    }, [token]);

    const load = (silent = false) => {
        if (!token) return;
        const sequence = ++sequenceRef.current;
        if (silent) setRefreshing(true);
        else setLoading(true);
        setError("");
        void fetchAdminAnalytics(token, filters)
            .then((result) => {
                if (sequence !== sequenceRef.current) return;
                setData(result);
            })
            .catch((err) => {
                if (sequence !== sequenceRef.current) return;
                setError(err instanceof Error ? err.message : "读取运营总览失败");
                setData(null);
            })
            .finally(() => {
                if (sequence !== sequenceRef.current) return;
                setLoading(false);
                setRefreshing(false);
            });
    };

    useEffect(() => {
        load();
    }, [token, filters]);

    const patchParams = (patch: Record<string, string>) => {
        const next = new URLSearchParams(searchParams);
        Object.entries(patch).forEach(([key, value]) => {
            if (!value) next.delete(key);
            else next.set(key, value);
        });
        setSearchParams(next, { replace: true });
    };

    const applyPreset = (days: number) => {
        patchParams(localRangePreset(days));
    };

    const runExport = async () => {
        if (!token) return;
        setExporting(true);
        try {
            const blob = await exportAdminAnalytics(token, filters);
            const url = URL.createObjectURL(blob);
            const link = document.createElement("a");
            link.href = url;
            link.download = `usage-${filters.from}-${filters.to}.csv`;
            link.click();
            window.setTimeout(() => URL.revokeObjectURL(url), 1000);
        } catch (err) {
            void message.error(err instanceof Error ? err.message : "导出失败");
        } finally {
            setExporting(false);
        }
    };

    const applyRange = (start: dayjs.Dayjs | null, end: dayjs.Dayjs | null) => {
        if (!start || !end) {
            patchParams({ from: "", to: "" });
            return;
        }
        if (end.diff(start, "day") + 1 > 366) {
            void message.warning("单次最多查询 366 天，请缩小日期范围");
            return;
        }
        patchParams({ from: start.format("YYYY-MM-DD"), to: end.format("YYYY-MM-DD") });
    };

    const kpi = data?.kpi;
    const finance = kpi?.finance;
    const hasTrend = Boolean(data?.trend?.length);

    const modelColumns = useMemo(
        () => [
            { title: "模型", dataIndex: "model", width: 180, ellipsis: true },
            { title: "能力", dataIndex: "capability", width: 80, render: (value: string) => <Tag>{capabilityText(value)}</Tag> },
            { title: "任务 / 请求", width: 120, render: (_: unknown, row: AnalyticsModelRow) => `${row.tasks} / ${row.requests}` },
            { title: "独立用户", dataIndex: "uniqueUsers", width: 90 },
            { title: "任务成功率", dataIndex: "taskSuccessRate", width: 100, render: (value: number | null) => formatPercent(value) },
            { title: "请求成功率", dataIndex: "requestSuccessRate", width: 100, render: (value: number | null) => formatPercent(value) },
            { title: "P50 / P95", width: 140, render: (_: unknown, row: AnalyticsModelRow) => `${formatDuration(row.p50DurationMs)} / ${formatDuration(row.p95DurationMs)}` },
            { title: "Tokens 入 / 出", width: 140, render: (_: unknown, row: AnalyticsModelRow) => (row.usageAvailable ? `${row.inputTokens.toLocaleString()} / ${row.outputTokens.toLocaleString()}` : "-") },
            { title: "媒体数", dataIndex: "mediaCount", width: 80 },
            { title: "视频秒数", dataIndex: "videoSeconds", width: 90 },
            { title: "收入 / 成本 / 毛利", width: 180, render: (_: unknown, row: AnalyticsModelRow) => financeText(row.finance) },
        ],
        [],
    );

    const userColumns = useMemo(
        () => [
            { title: "用户", dataIndex: "name", width: 180, ellipsis: true },
            { title: "活跃天数", dataIndex: "activeDays", width: 90 },
            { title: "任务数", dataIndex: "tasks", width: 90 },
            { title: "常用模型", dataIndex: "commonModel", width: 200, ellipsis: true },
            { title: "Agent 消息", dataIndex: "agentMessages", width: 100 },
            { title: "画布活跃天数", dataIndex: "canvasDays", width: 120 },
            { title: "素材数", dataIndex: "assets", width: 90 },
            { title: "资源数", dataIndex: "resources", width: 90 },
        ],
        [],
    );

    const failureColumns = useMemo(
        () => [
            { title: "错误类型", dataIndex: "type", width: 120, render: (value: string) => <Tag color={value === "超时" ? "warning" : "error"}>{value}</Tag> },
            { title: "模型", dataIndex: "model", width: 180, ellipsis: true },
            { title: "次数", dataIndex: "count", width: 90 },
            { title: "最近错误", dataIndex: "lastError", ellipsis: true, render: (value: string) => value || "--" },
            { title: "最近时间", dataIndex: "lastSeenAt", width: 170, render: (value: string) => formatTime(value) },
        ],
        [],
    );

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16} className="w-full">
                <Card variant="borderless">
                    <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
                        <Flex gap={8} wrap="wrap">
                            <Select allowClear showSearch optionFilterProp="label" placeholder="全部用户" className="min-w-[140px]" value={userId || undefined} options={userOptions} onChange={(value) => patchParams({ userId: value || "" })} />
                            <Select allowClear showSearch placeholder="全部模型" className="min-w-[140px]" value={modelFilter || undefined} options={modelOptions.map((name) => ({ value: name, label: name }))} onChange={(value) => patchParams({ model: value || "" })} />
                            <Select allowClear showSearch optionFilterProp="label" placeholder="全部渠道" className="min-w-[140px]" value={channelId || undefined} options={channelOptions} onChange={(value) => patchParams({ channelId: value || "" })} />
                            <Select
                                allowClear
                                placeholder="全部能力"
                                className="min-w-[110px]"
                                value={capability || undefined}
                                options={[
                                    { value: "text", label: "文本" },
                                    { value: "image", label: "图片" },
                                    { value: "video", label: "视频" },
                                    { value: "audio", label: "音频" },
                                ]}
                                onChange={(value) => patchParams({ capability: value || "" })}
                            />
                        </Flex>
                        <Flex gap={8} wrap="wrap" align="center">
                            <Tooltip title="请求类指标按模型生成根日志计算，不含状态查询与下载；日期按当前浏览器时区统计">
                                <QuestionCircleOutlined className="cursor-help text-zinc-400" />
                            </Tooltip>
                            {RANGE_PRESETS.map((preset) => (
                                <Button key={preset.value} onClick={() => applyPreset(preset.value)}>{preset.label}</Button>
                            ))}
                            <DatePicker.RangePicker
                                value={[dayjs(filters.from), dayjs(filters.to)]}
                                onChange={(dates) => applyRange(dates?.[0] || null, dates?.[1] || null)}
                            />
                            <Tooltip title="刷新">
                                <Button icon={<ReloadOutlined />} loading={refreshing} onClick={() => { load(true); if (token) void fetchAdminSmsStats(token).then(setSmsStats).catch(() => undefined); }} aria-label="刷新" />
                            </Tooltip>
                            <Button icon={<DownloadOutlined />} loading={exporting} onClick={() => void runExport()} aria-label="导出 CSV">导出</Button>
                        </Flex>
                    </Flex>
                </Card>

                {error ? (
                    <Card variant="borderless">
                        <Flex align="center" gap={8}>
                            <Typography.Text type="danger">统计数据读取失败：{error}</Typography.Text>
                            <Button onClick={() => load()}>重试</Button>
                        </Flex>
                    </Card>
                ) : null}

                <Card variant="borderless" loading={loading && !data}>
                    <Row gutter={[24, 20]}>
                        <Col xs={12} md={6}>
                            <Statistic title="活跃用户" value={kpi?.activeUsers ?? 0} />
                        </Col>
                        <Col xs={12} md={6}>
                            <Statistic title="用户总余额（算力）" value={(kpi?.totalBalanceMicrocredits ?? 0) / SCALE} precision={2} />
                        </Col>
                        <Col xs={12} md={6}>
                            <Statistic title="范围消耗（算力）" value={(finance?.revenueMicrocredits ?? 0) / SCALE} precision={2} />
                        </Col>
                        <Col xs={12} md={6}>
                            <Statistic title="生成任务" value={kpi?.generationTasks ?? 0} suffix={<Typography.Text type="secondary" className="text-xs">请求 {kpi?.upstreamRequests ?? 0}</Typography.Text>} />
                        </Col>
                        <Col xs={12} md={6}>
                            <Statistic title="请求成功率" value={kpi && kpi.upstreamRequests > 0 && kpi.successRate != null ? `${(kpi.successRate * 100).toFixed(1)}%` : "--"} />
                        </Col>
                        <Col xs={12} md={6}>
                            <Statistic title="P95 请求耗时" value={formatDuration(kpi?.p95DurationMs ?? 0)} />
                        </Col>
                        <Col xs={12} md={6}>
                            <Statistic title="当前排队" value={kpi?.currentQueuedTasks ?? 0} />
                        </Col>
                        <Col xs={12} md={6}>
                            <Statistic
                                title="收入 / 成本 / 毛利"
                                value={finance ? `${(finance.revenueMicrocredits / SCALE).toFixed(2)} / ${(finance.costMicrocredits / SCALE).toFixed(2)} / ${finance.profitMicrocredits == null ? "-" : (finance.profitMicrocredits / SCALE).toFixed(2)}` : "--"}
                                suffix={finance?.profitMargin == null ? undefined : <Typography.Text type="secondary" className="text-xs">（{finance.profitMargin.toFixed(1)}%）</Typography.Text>}
                            />
                        </Col>
                    </Row>
                </Card>

                <Card variant="borderless" title="今日短信发送">
                    <Row gutter={[24, 20]}>
                        <Col xs={12} md={6}>
                            <Statistic title="发送" value={smsStats?.todayTotal ?? 0} />
                        </Col>
                        <Col xs={12} md={6}>
                            <Statistic title="成功" value={smsStats?.todaySent ?? 0} valueStyle={{ color: "#16a34a" }} />
                        </Col>
                        <Col xs={12} md={6}>
                            <Statistic title="失败" value={smsStats?.todayFailed ?? 0} valueStyle={{ color: "#dc2626" }} />
                        </Col>
                        <Col xs={12} md={6}>
                            <Statistic title="成功率" value={smsStats?.successRate ?? 0} suffix="%" />
                        </Col>
                    </Row>
                </Card>

                <Card
                    variant="borderless"
                    title="趋势"
                    extra={
                        <Select value={trendMetric} onChange={setTrendMetric} options={TREND_OPTIONS} className="w-32" />
                    }
                >
                    {hasTrend ? (
                        <div className="h-72 w-full">
                            <ResponsiveContainer width="100%" height="100%">
                                <AreaChart data={data?.trend || []} margin={{ top: 8, right: 12, bottom: 0, left: -16 }}>
                                    <CartesianGrid strokeDasharray="3 3" stroke="#e4e4e7" />
                                    <XAxis dataKey="day" tick={{ fontSize: 11 }} />
                                    <YAxis
                                        allowDecimals={false}
                                        tick={{ fontSize: 11 }}
                                        tickFormatter={(value) => (trendMetric === "quality" ? `${Math.round(Number(value) * 100)}%` : String(value))}
                                    />
                                    <RechartsTooltip formatter={(value) => (trendMetric === "quality" ? `${(Number(value) * 100).toFixed(1)}%` : value)} />
                                    {trendMetric === "volume" ? <Legend /> : null}
                                    {trendMetric === "volume" ? (
                                        <>
                                            <Area type="monotone" dataKey="tasks" name="生成任务" stroke="#71717a" fill="#71717a" fillOpacity={0.12} />
                                            <Area type="monotone" dataKey="requests" name="模型生成请求" stroke="#2563eb" fill="#2563eb" fillOpacity={0.08} />
                                        </>
                                    ) : null}
                                    {trendMetric === "quality" ? <Line type="monotone" dataKey="requestSuccessRate" name="请求成功率" stroke="#d97706" dot={false} strokeWidth={2} connectNulls={false} /> : null}
                                    {trendMetric === "activity" ? <Area type="monotone" dataKey="activeUsers" name="活跃用户" stroke="#16a34a" fill="#16a34a" fillOpacity={0.1} /> : null}
                                </AreaChart>
                            </ResponsiveContainer>
                        </div>
                    ) : (
                        <Empty description="当前范围暂无趋势数据" />
                    )}
                </Card>

                <Card variant="borderless">
                    <Tabs
                        activeKey={analysisTab}
                        onChange={setAnalysisTab}
                        items={[
                            {
                                key: "models",
                                label: "模型分析",
                                children: (
                                    <Table<AnalyticsModelRow>
                                        rowKey={(row) => `${row.model}:${row.capability}`}
                                        size="small"
                                        loading={loading}
                                        columns={modelColumns}
                                        dataSource={data?.models || []}
                                        scroll={{ x: 1400 }}
                                        pagination={{ pageSize: 10, showSizeChanger: false }}
                                        locale={{ emptyText: "暂无模型数据" }}
                                    />
                                ),
                            },
                            {
                                key: "users",
                                label: "用户分析",
                                children: (
                                    <Table<AnalyticsUserRow>
                                        rowKey="userId"
                                        size="small"
                                        loading={loading}
                                        columns={userColumns}
                                        dataSource={data?.users || []}
                                        scroll={{ x: 1000 }}
                                        pagination={{ pageSize: 10, showSizeChanger: false }}
                                        locale={{ emptyText: "暂无用户数据" }}
                                    />
                                ),
                            },
                            {
                                key: "failures",
                                label: "异常汇总",
                                children: (
                                    <Table<AnalyticsFailureRow>
                                        rowKey={(row) => `${row.type}:${row.model}`}
                                        size="small"
                                        loading={loading}
                                        columns={failureColumns}
                                        dataSource={data?.failures || []}
                                        scroll={{ x: 800 }}
                                        pagination={{ pageSize: 10, showSizeChanger: false }}
                                        locale={{ emptyText: "当前范围未记录异常" }}
                                    />
                                ),
                            },
                        ]}
                    />
                </Card>
            </Flex>
        </main>
    );
}

function formatPercent(value: number | null) {
    if (value == null) return "--";
    return `${(value * 100).toFixed(1)}%`;
}

function financeText(finance?: { revenueMicrocredits: number; costMicrocredits: number; profitMicrocredits?: number | null } | null) {
    if (!finance) return "-";
    return `${(finance.revenueMicrocredits / SCALE).toFixed(2)} / ${(finance.costMicrocredits / SCALE).toFixed(2)} / ${finance.profitMicrocredits == null ? "-" : (finance.profitMicrocredits / SCALE).toFixed(2)}`;
}

function formatDuration(value: number) {
    if (!Number.isFinite(value) || value <= 0) return "--";
    if (value < 1000) return `${value} ms`;
    if (value < 60_000) return `${(value / 1000).toFixed(1)} s`;
    return `${(value / 60_000).toFixed(1)} min`;
}

function formatTime(value?: string) {
    if (!value) return "--";
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? value : date.toLocaleString("zh-CN", { hour12: false });
}

function capabilityText(value?: string) {
    return { text: "文本", image: "图片", video: "视频", audio: "音频" }[value || ""] || "未分类";
}

function utcDefaultRange() {
    const today = new Date();
    const start = new Date(Date.UTC(today.getUTCFullYear(), today.getUTCMonth(), today.getUTCDate() - 29));
    return { from: start.toISOString().slice(0, 10), to: today.toISOString().slice(0, 10) };
}
