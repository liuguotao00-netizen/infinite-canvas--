import { apiDelete, apiGet, apiPost, apiPut, compactApiParams } from "@/shared/api/client";
import type { BannerTitleRun } from "@/shared/lib/announcements/banner-title";

export type BannerAnnouncement = {
    id: string;
    title: string;
    titleRuns?: BannerTitleRun[];
    noticeType: string;
    link: string;
    status: "active" | "disabled" | string;
    sortOrder: number;
    startsAt?: string | null;
    endsAt?: string | null;
    createdBy?: string;
    createdAt?: string;
    updatedAt?: string;
};

type BannerAnnouncementPayload = {
    title: string;
    titleRuns?: BannerTitleRun[];
    noticeType: string;
    link?: string;
    status: "active" | "disabled";
    sortOrder?: number;
    startsAt?: string;
    endsAt?: string;
};

type BannerAnnouncementPage = {
    banners: BannerAnnouncement[];
    total: number;
    page: number;
    pageSize: number;
};

export function fetchActiveBannerAnnouncements(signal?: AbortSignal) {
    return apiGet<{ banners: BannerAnnouncement[] }>("/api/banner-announcements", undefined, signal);
}

export function listAdminBanners(
    query: { keyword?: string; status?: string; page?: number; pageSize?: number } = {},
    signal?: AbortSignal,
) {
    return apiGet<BannerAnnouncementPage>("/api/admin/banner-announcements", compactApiParams(query), signal);
}

export function createAdminBanner(payload: BannerAnnouncementPayload) {
    return apiPost<{ banner: BannerAnnouncement }>("/api/admin/banner-announcements", payload);
}

export function updateAdminBanner(id: string, payload: BannerAnnouncementPayload) {
    return apiPut<{ banner: BannerAnnouncement }>(`/api/admin/banner-announcements/${encodeURIComponent(id)}`, payload);
}

export function deleteAdminBanner(id: string) {
    return apiDelete<{ ok: boolean }>(`/api/admin/banner-announcements/${encodeURIComponent(id)}`);
}
