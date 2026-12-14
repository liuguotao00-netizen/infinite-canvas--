import type { AdminPublicSiteSettings } from "@/services/api/admin";

export function normalizeSite(site: Partial<AdminPublicSiteSettings> = {}): AdminPublicSiteSettings {
    return {
        homeBanners: (site.homeBanners || []).map((item) => ({
            imageUrl: item.imageUrl || "",
            videoUrl: item.videoUrl || "",
            linkUrl: item.linkUrl || "",
            alt: item.alt || "",
            enabled: item.enabled !== false,
        })),
    };
}
