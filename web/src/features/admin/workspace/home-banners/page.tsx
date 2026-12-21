"use client";

import { queryErrorMessage } from "@/shared/api/client";

import { useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Spin } from "antd";
import { useEffect } from "react";

import { HomeBannerSection } from "@/features/admin/workspace/public/site/home-banner-section";
import { normalizeSite } from "@/features/admin/workspace/public/site/site-normalize";
import { fetchAdminSiteSetting, type AdminSiteHomeBanner, type AdminPublicSiteSettings } from "@/features/admin";
import { useUserStore } from "@/shared/stores/use-user-store";

export default function AdminHomeBannersPage() {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const queryKey = ["admin", "site", token] as const;

    const query = useQuery({
        queryKey,
        queryFn: ({ signal }) => fetchAdminSiteSetting(signal),
        select: normalizeSite,
        enabled: Boolean(token),
        retry: false,
    });

    useEffect(() => {
        const text = queryErrorMessage(query.error, "读取首页走马灯失败");
        if (text) message.error(text);
    }, [message, query.error, query.isError]);

    const homeBanners = query.data?.homeBanners || [];
    const handleSaved = (next: AdminSiteHomeBanner[]) => {
        queryClient.setQueryData<AdminPublicSiteSettings>(queryKey, (previous) => ({ ...normalizeSite(previous), homeBanners: next }));
    };

    return (
        <main className="p-3 md:p-6">
            <Spin spinning={query.isFetching}>
                <HomeBannerSection token={token} value={homeBanners} onSaved={handleSaved} />
            </Spin>
        </main>
    );
}
