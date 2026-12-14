"use client";

import { Space } from "antd";
import { useEffect, useState } from "react";

import { AdminFinanceKpiCard } from "@/components/admin/admin-finance-kpi-card";
import { fetchAdminFinanceKPI, type AdminFinanceKPI } from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

export function AdminOverviewView() {
    const authToken = useUserStore((state) => state.token);
    const [kpi, setKpi] = useState<AdminFinanceKPI | null>(null);
    const [loading, setLoading] = useState(true);

    useEffect(() => {
        if (!authToken) {
            setLoading(false);
            return;
        }
        setLoading(true);
        void fetchAdminFinanceKPI(authToken)
            .then(setKpi)
            .catch(() => setKpi(null))
            .finally(() => setLoading(false));
    }, [authToken]);

    return (
        <main style={{ padding: 24 }}>
            <Space orientation="vertical" size={16} style={{ width: "100%" }}>
                <AdminFinanceKpiCard kpi={kpi} loading={loading} />
            </Space>
        </main>
    );
}