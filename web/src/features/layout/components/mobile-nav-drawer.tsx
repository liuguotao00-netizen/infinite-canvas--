import { Drawer } from "antd";
import { Link } from "react-router";

import { navigationTools, type NavigationToolSlug } from "@/features/layout/constants/navigation-tools";
import { cn } from "@/shared/lib/utils";
import { useConfigStore } from "@/shared/stores/use-config-store";

type MobileNavDrawerProps = {
    open: boolean;
    activeToolSlug?: NavigationToolSlug;
    onClose: () => void;
};

export function MobileNavDrawer({ open, activeToolSlug, onClose }: MobileNavDrawerProps) {
    const pluginCenterEnabled = useConfigStore((state) => state.publicSettings?.features?.pluginCenterEnabled);
    const localBridgeEnabled = useConfigStore((state) => state.publicSettings?.features?.localBridgeEnabled);
    return (
        <Drawer title="导航" placement="left" size={280} open={open} onClose={onClose} className="md:hidden">
            <div className="space-y-1">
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
                            onClick={onClose}
                            className={cn(
                                "flex items-center gap-3 rounded-lg px-3 py-3 text-base transition",
                                active
                                    ? "bg-zinc-100 font-medium text-zinc-950 dark:bg-zinc-800 dark:text-zinc-100"
                                    : "text-zinc-600 hover:bg-zinc-100 hover:text-zinc-950 dark:text-zinc-300 dark:hover:bg-zinc-800 dark:hover:text-zinc-100",
                            )}
                        >
                            <Icon className="size-5" />
                            <span>{tool.label}</span>
                        </Link>
                    );
                })}
            </div>
        </Drawer>
    );
}
