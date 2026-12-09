"use client";

import { Tabs } from "antd";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { Suspense, useMemo } from "react";

import { MembershipPanel } from "./membership-panel";
import { PaymentOrdersPanel } from "./payment-orders-panel";
import { TopupProductsPanel } from "./topup-products-panel";

const TAB_KEYS = ["credits", "storage", "membership", "orders"] as const;
type BillingTab = (typeof TAB_KEYS)[number];

function normalizeTab(value: string | null): BillingTab {
    if (value && (TAB_KEYS as readonly string[]).includes(value)) return value as BillingTab;
    return "credits";
}

function BillingTabs() {
    const router = useRouter();
    const pathname = usePathname();
    const searchParams = useSearchParams();
    const active = useMemo(() => normalizeTab(searchParams.get("tab")), [searchParams]);

    return (
        <main className="p-3 md:p-6">
            <Tabs
                activeKey={active}
                onChange={(key) => {
                    const next = new URLSearchParams(searchParams.toString());
                    next.set("tab", key);
                    router.replace(`${pathname}?${next.toString()}`);
                }}
                items={[
                    { key: "credits", label: "算力套餐", children: <TopupProductsPanel kind="credits" /> },
                    { key: "storage", label: "存储套餐", children: <TopupProductsPanel kind="storage" /> },
                    { key: "membership", label: "会员卡", children: <MembershipPanel /> },
                    { key: "orders", label: "支付订单", children: <PaymentOrdersPanel /> },
                ]}
            />
        </main>
    );
}

export default function AdminBillingPage() {
    return (
        <Suspense fallback={<main className="p-3 md:p-6">加载中…</main>}>
            <BillingTabs />
        </Suspense>
    );
}
