import { Card, Col, Empty, Row } from "antd";
import { useMemo } from "react";
import {
    Area,
    Bar,
    CartesianGrid,
    ComposedChart,
    Legend,
    Line,
    ResponsiveContainer,
    Tooltip as RechartsTooltip,
    XAxis,
    YAxis,
} from "recharts";

import type { ModelPerformanceBucket } from "@/features/admin/services/model-performance";

import { formatPerfMs, formatTokensPerSec, normalizePerformanceSeries } from "./perf-format";

/** 模型性能双趋势图：复用 Recharts 与 /admin 运行总览保持完全一致的视觉质感，无数据时优雅显示 Empty。 */
export function ModelPerformanceCharts({ series, loading }: { series: ModelPerformanceBucket[]; loading?: boolean }) {
    const chartSeries = useMemo(() => normalizePerformanceSeries(series), [series]);
    const hasRequests = chartSeries.some((b) => b.requests > 0);
    const hasSpeedData = chartSeries.some((b) => (b.avgFirstTokenMs ?? 0) > 0 || (b.avgTokensPerSec ?? 0) > 0);

    return (
        <Row gutter={[16, 16]}>
            <Col xs={24} lg={12}>
                <Card variant="borderless" title="调用量与成功率趋势" loading={loading && series.length === 0}>
                    {hasRequests ? (
                        <div className="h-64 w-full">
                            <ResponsiveContainer width="100%" height="100%">
                                <ComposedChart data={chartSeries} margin={{ top: 8, right: 8, bottom: 0, left: -12 }}>
                                    <CartesianGrid strokeDasharray="3 3" strokeOpacity={0.14} />
                                    <XAxis dataKey="label" tick={{ fontSize: 11 }} />
                                    <YAxis yAxisId="req" allowDecimals={false} tick={{ fontSize: 11 }} />
                                    <YAxis
                                        yAxisId="rate"
                                        orientation="right"
                                        domain={[0, 100]}
                                        tick={{ fontSize: 11 }}
                                        tickFormatter={(v) => `${v}%`}
                                    />
                                    <RechartsTooltip
                                        formatter={(value, name) => {
                                            if (name === "成功率") {
                                                return [value == null ? "-" : `${Number(value).toFixed(2)}%`, name];
                                            }
                                            return [Number(value ?? 0).toLocaleString(), name];
                                        }}
                                    />
                                    <Legend />
                                    <Bar yAxisId="req" dataKey="requests" name="调用量" fill="#3b82f6" fillOpacity={0.35} radius={[3, 3, 0, 0]} maxBarSize={24} />
                                    <Line yAxisId="rate" type="monotone" dataKey="successRate" name="成功率" stroke="#10b981" strokeWidth={2} dot={false} connectNulls={false} />
                                </ComposedChart>
                            </ResponsiveContainer>
                        </div>
                    ) : (
                        <div className="flex h-64 items-center justify-center">
                            <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="当前时间范围暂无调用趋势数据" />
                        </div>
                    )}
                </Card>
            </Col>

            <Col xs={24} lg={12}>
                <Card variant="borderless" title="首字延迟 (TTFT) 与输出速度趋势" loading={loading && series.length === 0}>
                    {hasSpeedData ? (
                        <div className="h-64 w-full">
                            <ResponsiveContainer width="100%" height="100%">
                                <ComposedChart data={chartSeries} margin={{ top: 8, right: 8, bottom: 0, left: -12 }}>
                                    <CartesianGrid strokeDasharray="3 3" strokeOpacity={0.14} />
                                    <XAxis dataKey="label" tick={{ fontSize: 11 }} />
                                    <YAxis yAxisId="ttft" tick={{ fontSize: 11 }} tickFormatter={(v) => formatPerfMs(Number(v))} />
                                    <YAxis yAxisId="tps" orientation="right" tick={{ fontSize: 11 }} tickFormatter={(v) => `${v}t/s`} />
                                    <RechartsTooltip
                                        formatter={(value, name) => {
                                            if (value == null) return ["-", name];
                                            if (name === "首字延迟 (TTFT)") return [formatPerfMs(Number(value)), name];
                                            return [formatTokensPerSec(Number(value)), name];
                                        }}
                                    />
                                    <Legend />
                                    <Area yAxisId="ttft" type="monotone" dataKey="avgFirstTokenMs" name="首字延迟 (TTFT)" stroke="#0ea5e9" fill="#0ea5e9" fillOpacity={0.12} strokeWidth={2} connectNulls={false} />
                                    <Line yAxisId="tps" type="monotone" dataKey="avgTokensPerSec" name="输出速度 (tok/s)" stroke="#f59e0b" strokeWidth={2} dot={false} connectNulls={false} />
                                </ComposedChart>
                            </ResponsiveContainer>
                        </div>
                    ) : (
                        <div className="flex h-64 items-center justify-center">
                            <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="当前时间范围暂无流式 TTFT / 吞吐样本" />
                        </div>
                    )}
                </Card>
            </Col>
        </Row>
    );
}
