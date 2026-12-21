"use client";

import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import { X } from "lucide-react";
import { useNavigate } from "react-router";
import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";

import {
    BannerAnnouncementLinkHint,
    BannerAnnouncementTitle,
    bannerAnnouncementBarStyle,
} from "@/features/layout/components/banner-announcement-content";
import { fetchActiveBannerAnnouncements, type BannerAnnouncement } from "@/shared/api/banner-announcements";
import { useUserStore } from "@/shared/stores/use-user-store";

const BANNER_AUTO_SLIDE_MS = 4000;
const BANNER_DISMISS_STORAGE_PREFIX = "mfncanvas:banner-announcements.dismissed";

export function AnnouncementBanner() {
    const navigate = useNavigate();
    const reducedMotion = useReducedMotion();
    const userId = useUserStore((state) => state.user?.id);
    const [currentIndex, setCurrentIndex] = useState(0);
    const [dismissed, setDismissed] = useState(false);

    const { data } = useQuery({
        queryKey: ["active-banner-announcements"],
        queryFn: ({ signal }) => fetchActiveBannerAnnouncements(signal),
        staleTime: 60_000,
        refetchInterval: 3 * 60_000,
    });

    const banners = data?.banners || [];
    const fingerprint = bannerFeedFingerprint(banners);
    const hasLink = Boolean(banners[currentIndex % Math.max(banners.length, 1)]?.link);

    useEffect(() => {
        if (banners.length <= 1) return;
        const timer = window.setInterval(() => {
            setCurrentIndex((prev) => (prev + 1) % banners.length);
        }, BANNER_AUTO_SLIDE_MS);
        return () => window.clearInterval(timer);
    }, [banners.length]);

    useEffect(() => {
        if (banners.length > 0 && currentIndex >= banners.length) {
            setCurrentIndex(0);
        }
    }, [banners.length, currentIndex]);

    useEffect(() => {
        setDismissed(fingerprint ? hasBannerDismissal(userId, fingerprint) : false);
    }, [fingerprint, userId]);

    const handleClick = () => {
        const current = banners[currentIndex % Math.max(banners.length, 1)];
        if (!current?.link) return;
        if (/^https?:\/\//i.test(current.link)) {
            window.open(current.link, "_blank", "noopener,noreferrer");
            return;
        }
        navigate(current.link);
    };

    const handleDismiss = () => {
        rememberBannerDismissal(userId, fingerprint);
        setDismissed(true);
    };

    if (!banners.length || dismissed) return null;
    const currentBanner = banners[currentIndex % banners.length];

    return (
        <div
            className="relative flex min-h-10 w-full shrink-0 items-center justify-center px-4 py-2 text-white transition-colors duration-200 ease-out"
            style={bannerAnnouncementBarStyle(currentBanner.noticeType)}
            aria-label="常驻通知"
        >
            <button
                type="button"
                onClick={handleClick}
                disabled={!hasLink}
                className="group flex h-full w-full min-w-0 items-center justify-center px-8 transition-opacity enabled:hover:opacity-90 disabled:cursor-default"
                title={hasLink ? "查看详情" : undefined}
            >
                <span className="flex min-w-0 items-center justify-center gap-2">
                    <span className="relative flex min-w-0 items-center justify-center">
                        <AnimatePresence mode="wait">
                            <motion.span
                                key={currentBanner.id}
                                initial={reducedMotion ? { opacity: 0, y: 0 } : { opacity: 0, y: 10 }}
                                animate={{ opacity: 1, y: 0 }}
                                exit={reducedMotion ? { opacity: 0, y: 0 } : { opacity: 0, y: -10 }}
                                transition={{ duration: 0.2, ease: "easeOut" }}
                                className="inline-flex items-center justify-center truncate text-xs font-semibold tracking-wide drop-shadow-sm"
                            >
                                <BannerAnnouncementTitle runs={currentBanner.titleRuns} fallbackText={currentBanner.title} />
                            </motion.span>
                        </AnimatePresence>
                    </span>
                    {hasLink ? <BannerAnnouncementLinkHint chevronClassName="size-3.5 opacity-80 transition-opacity duration-150 group-hover:opacity-100" /> : null}
                </span>
            </button>
            <button
                type="button"
                onClick={handleDismiss}
                aria-label="关闭常驻通知"
                title="关闭"
                className="absolute right-3 top-1/2 grid size-6 -translate-y-1/2 place-items-center rounded-full text-white transition-colors hover:bg-white/20"
            >
                <X className="size-3.5" aria-hidden="true" />
            </button>
        </div>
    );
}

function bannerFeedFingerprint(banners: BannerAnnouncement[]) {
    if (!banners.length) return "";
    return banners
        .map((item) => `${item.id}:${item.updatedAt || ""}`)
        .sort()
        .join("|");
}

function dismissStorageKey(userId: string | undefined, fingerprint: string) {
    return `${BANNER_DISMISS_STORAGE_PREFIX}.${userId || "anonymous"}.${fingerprint}`;
}

function hasBannerDismissal(userId: string | undefined, fingerprint: string) {
    if (!fingerprint || typeof window === "undefined") return false;
    try {
        return localStorage.getItem(dismissStorageKey(userId, fingerprint)) === "1";
    } catch {
        return false;
    }
}

function rememberBannerDismissal(userId: string | undefined, fingerprint: string) {
    if (!fingerprint || typeof window === "undefined") return;
    try {
        localStorage.setItem(dismissStorageKey(userId, fingerprint), "1");
    } catch {
        // ignore quota / private mode
    }
}
