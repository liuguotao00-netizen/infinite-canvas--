"use client";

import { Card, Col, Row, Statistic, Typography } from "antd";

import { ADMIN_CREDIT_SCALE, type AdminFinanceKPI } from "@/services/api/admin";

type AdminFinanceKpiCardProps = {
    kpi: AdminFinanceKPI | null;
    loading?: boolean;
};

export function AdminFinanceKpiCard({ kpi, loading }: AdminFinanceKpiCardProps) {
    return (
        <Card variant="borderless" loading={loading && !kpi}>
            {kpi ? (
                <Row gutter={24}>
                    <Col xs={12} md={6}>
                        <Statistic title="已结算笔数" value={kpi.settledOrders} />
                    </Col>
                    <Col xs={12} md={6}>
                        <Statistic title="收入（算力）" value={(kpi.revenueMicrocredits || 0) / ADMIN_CREDIT_SCALE} precision={2} />
                    </Col>
                    <Col xs={12} md={6}>
                        <Statistic title="成本（算力）" value={(kpi.costMicrocredits || 0) / ADMIN_CREDIT_SCALE} precision={2} />
                    </Col>
                    <Col xs={12} md={6}>
                        <Statistic
                            title="毛利 / 毛利率"
                            value={kpi.profitMicrocredits == null ? "-" : (kpi.profitMicrocredits || 0) / ADMIN_CREDIT_SCALE}
                            precision={kpi.profitMicrocredits == null ? 0 : 2}
                            suffix={kpi.profitMargin == null ? undefined : `（${kpi.profitMargin.toFixed(1)}%）`}
                        />
                    </Col>
                </Row>
            ) : loading ? null : (
                <Typography.Text type="secondary">暂无财务汇总数据</Typography.Text>
            )}
        </Card>
    );
}