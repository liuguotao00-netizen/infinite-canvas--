import { apiDelete, apiGet, apiPost, apiPut, compactApiParams } from "@/services/api/request";
import type { BannerTitleRun } from "@/lib/announcements/banner-title";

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

export type BannerAnnouncementPayload = {
    title: string;
    titleRuns?: BannerTitleRun[];
    noticeType: string;
    link?: string;
    status: "active" | "disabled";
    sortOrder?: number;
    startsAt?: string;
    endsAt?: string;
};

export type BannerAnnouncementPage = {
    banners: BannerAnnouncement[];
    total: number;
    page: number;
    pageSize: number;
};

export function fetchActiveBannerAnnouncements() {
    return apiGet<{ banners: BannerAnnouncement[] }>("/api/banner-announcements");
}

export function listAdminBanners(
    token: string,
    query: { keyword?: string; status?: string; page?: number; pageSize?: number } = {},
) {
    return apiGet<BannerAnnouncementPage>("/api/admin/banner-announcements", compactApiParams(query), token);
}

export function createAdminBanner(token: string, payload: BannerAnnouncementPayload) {
    return apiPost<{ banner: BannerAnnouncement }>("/api/admin/banner-announcements", payload, token);
}

export function updateAdminBanner(token: string, id: string, payload: BannerAnnouncementPayload) {
    return apiPut<{ banner: BannerAnnouncement }>(`/api/admin/banner-announcements/${encodeURIComponent(id)}`, payload, token);
}

export function deleteAdminBanner(token: string, id: string) {
    return apiDelete<{ ok: boolean }>(`/api/admin/banner-announcements/${encodeURIComponent(id)}`, token);
}
