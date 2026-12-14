"use client";

import { App, Spin } from "antd";
import { useCallback, useEffect, useState } from "react";

import { HomeBannerSection } from "@/app/(admin)/admin/public/site/home-banner-section";
import { normalizeSite } from "@/app/(admin)/admin/public/site/site-normalize";
import { fetchAdminSiteSetting, type AdminSiteHomeBanner } from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

export default function AdminHomeBannersPage() {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [loading, setLoading] = useState(false);
    const [homeBanners, setHomeBanners] = useState<AdminSiteHomeBanner[]>([]);

    const load = useCallback(async () => {
        if (!token) return;
        setLoading(true);
        try {
            const site = normalizeSite(await fetchAdminSiteSetting(token));
            setHomeBanners(site.homeBanners);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取首页走马灯失败");
        } finally {
            setLoading(false);
        }
    }, [message, token]);

    useEffect(() => {
        void load();
    }, [load]);

    return (
        <main className="p-3 md:p-6">
            <Spin spinning={loading}>
                <HomeBannerSection token={token} value={homeBanners} onSaved={setHomeBanners} />
            </Spin>
        </main>
    );
}
