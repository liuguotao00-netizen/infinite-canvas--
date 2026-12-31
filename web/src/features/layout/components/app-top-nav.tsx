import { Menu } from "lucide-react";
import { Link } from "react-router";
import { useLocation } from "react-router";

import { navigationTools, type NavigationToolSlug } from "@/features/layout/constants/navigation-tools";
import { BRAND_LOGO_URL, BRAND_NAME } from "@/shared/constant/brand";
import { QuickPreferencesModal } from "@/features/layout/components/quick-preferences-modal";
import { AnnouncementBanner } from "@/features/layout/components/announcement-banner";
import { MobileNavDrawer } from "@/features/layout/components/mobile-nav-drawer";
import { DailyCheckinButton } from "@/features/layout/components/daily-checkin-button";
import { UserStatusActions } from "@/shared/components/user-status-actions";
import { cn } from "@/shared/lib/utils";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useState } from "react";

export function AppTopNav() {
    const pathname = useLocation().pathname;
    const [mobileNavOpen, setMobileNavOpen] = useState(false);
    const pluginCenterEnabled = useConfigStore((state) => state.publicSettings?.features?.pluginCenterEnabled);
    const localBridgeEnabled = useConfigStore((state) => state.publicSettings?.features?.localBridgeEnabled);
    const hideHeader = /^\/canvas\/[^/]+/.test(pathname);
    const slug = pathname.split("/").filter(Boolean)[0];
    const activeToolSlug = navigationTools.some((tool) => tool.slug === slug) ? (slug as NavigationToolSlug) : undefined;

    return (
        <>
            {!hideHeader && <AnnouncementBanner />}
            {!hideHeader ? (
                <header className="sticky top-0 z-20 h-16 shrink-0 border-b border-zinc-200 bg-background/90 backdrop-blur-xl dark:border-zinc-800">
                    <div className="mx-auto flex h-full max-w-7xl items-stretch justify-between gap-5 px-6">
                        <div className="flex min-w-0 items-center">
                            <Link to="/" className="flex h-full shrink-0 items-center gap-2 text-sm font-semibold leading-none tracking-tight text-zinc-950 transition hover:text-zinc-600 dark:text-zinc-100 dark:hover:text-zinc-300">
                                <img src={BRAND_LOGO_URL} alt={BRAND_NAME} className="size-5 shrink-0 object-contain" />
                                <span className="text-base font-medium">没烦恼创作</span>
                            </Link>

                            <button
                                type="button"
                                className="ml-3 inline-flex size-8 shrink-0 items-center justify-center text-zinc-600 transition hover:text-zinc-950 md:hidden dark:text-zinc-300 dark:hover:text-white"
                                onClick={() => setMobileNavOpen(true)}
                                aria-label="打开导航菜单"
                                title="导航菜单"
                            >
                                <Menu className="size-5" />
                            </button>

                            <nav className="hide-scrollbar ml-8 hidden h-16 min-w-0 items-center gap-7 overflow-x-auto md:flex">
                                {navigationTools
                                    .filter(
                                        (tool) =>
                                            (tool.slug !== "plugins" || pluginCenterEnabled === true) &&
                                            (tool.slug !== "bridge" || localBridgeEnabled === true),
                                    )
                                    .map((tool) => {
                                    const Icon = tool.icon;
                                    const active = tool.slug === activeToolSlug;
                                    return (
                                        <Link
                                            key={tool.slug}
                                            to={`/${tool.slug}`}
                                            className={cn(
                                                "relative flex h-16 shrink-0 items-center gap-2 text-sm leading-6 transition after:absolute after:inset-x-0 after:bottom-0 after:h-px",
                                                active
                                                    ? "font-medium text-zinc-950 after:bg-zinc-950 dark:text-zinc-100 dark:after:bg-zinc-100"
                                                    : "text-zinc-500 after:bg-transparent hover:text-zinc-950 dark:text-zinc-400 dark:hover:text-zinc-100",
                                            )}
                                        >
                                            <Icon className="size-4" />
                                            <span className="truncate">{tool.label}</span>
                                        </Link>
                                    );
                                })}
                            </nav>
                        </div>

                        <div className="my-auto flex h-9 min-w-0 items-center justify-end gap-2 justify-self-end whitespace-nowrap">
                            <DailyCheckinButton />
                            <UserStatusActions />
                        </div>
                    </div>
                </header>
            ) : null}

            <MobileNavDrawer open={mobileNavOpen} activeToolSlug={activeToolSlug} onClose={() => setMobileNavOpen(false)} />
            <QuickPreferencesModal />
        </>
    );
}
