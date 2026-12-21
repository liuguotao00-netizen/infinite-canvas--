"use client";

import { Tabs, Typography } from "antd";
import { useLocation, useNavigate, useSearchParams } from "react-router";
import { Suspense, useMemo } from "react";

import { MembershipPanel } from "../billing/membership-panel";
import { PaymentAnomaliesPanel } from "../billing/payment-anomalies-panel";
import { PaymentOrdersPanel } from "../billing/payment-orders-panel";
import { PaymentReconciliationPanel } from "../billing/payment-reconciliation-panel";
import { PaymentSettingsPanel } from "../billing/payment-settings-panel";
import { TopupProductsPanel } from "../billing/topup-products-panel";

const TAB_KEYS = ["providers", "credits", "storage", "membership", "orders", "reconciliation", "anomalies"] as const;
type PaymentsTab = (typeof TAB_KEYS)[number];

function normalizeTab(value: string | null): PaymentsTab {
    if (value === "settings" || value === "plugins") return "providers";
    if (value && (TAB_KEYS as readonly string[]).includes(value)) return value as PaymentsTab;
    return "providers";
}

function PaymentsTabs() {
    const navigate = useNavigate();
    const pathname = useLocation().pathname;
    const [searchParams] = useSearchParams();
    const active = useMemo(() => normalizeTab(searchParams.get("tab")), [searchParams]);

    return (
        <main className="p-3 md:p-6">
            <Typography.Title level={4} style={{ marginTop: 0 }}>
                支付与充值
            </Typography.Title>
            <Typography.Paragraph type="secondary" style={{ marginBottom: 16 }}>
                影策对齐单页：支付渠道、充值商品、会员卡、订单与 T+1 对账（硬切，不再使用旧 billing 多入口）。
            </Typography.Paragraph>
            <Tabs
                activeKey={active}
                onChange={(key) => {
                    const next = new URLSearchParams(searchParams.toString());
                    next.set("tab", key);
                    navigate(`${pathname}?${next.toString()}`, { replace: true });
                }}
                items={[
                    { key: "providers", label: "支付渠道", children: <PaymentSettingsPanel /> },
                    { key: "credits", label: "算力套餐", children: <TopupProductsPanel kind="credits" /> },
                    { key: "storage", label: "存储套餐", children: <TopupProductsPanel kind="storage" /> },
                    { key: "membership", label: "会员卡", children: <MembershipPanel /> },
                    { key: "orders", label: "支付订单", children: <PaymentOrdersPanel /> },
                    { key: "reconciliation", label: "支付对账", children: <PaymentReconciliationPanel /> },
                    { key: "anomalies", label: "支付异常", children: <PaymentAnomaliesPanel /> },
                ]}
            />
        </main>
    );
}

export default function AdminPaymentsPage() {
    return (
        <Suspense fallback={<main className="p-3 md:p-6">加载中…</main>}>
            <PaymentsTabs />
        </Suspense>
    );
}