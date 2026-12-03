import type { AdminPublicSiteSettings } from "@/services/api/admin";

export function normalizeSite(site: Partial<AdminPublicSiteSettings> = {}): AdminPublicSiteSettings {
    return {
        announcements: (site.announcements || []).map((item) => ({
            content: item?.content || "",
            enabled: item?.enabled !== false,
        })),
        homeBanners: (site.homeBanners || []).map((item) => ({
            imageUrl: item?.imageUrl || "",
            videoUrl: item?.videoUrl || "",
            linkUrl: item?.linkUrl || "",
            alt: item?.alt || "",
            enabled: item?.enabled !== false,
        })),
    };
}
