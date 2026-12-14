"use client";

import type { CSSProperties } from "react";
import { Avatar, Tooltip } from "antd";
import { Keyboard } from "lucide-react";
import Link from "next/link";
import { useEffect } from "react";

import { CreditSymbol } from "@/constant/credits";
import { canvasThemes } from "@/lib/canvas-theme";
import { cn } from "@/lib/utils";
import { useAccountCenterStore } from "@/stores/use-account-center-store";
import { useThemeStore } from "@/stores/use-theme-store";
import { useUserStore } from "@/stores/use-user-store";

type UserStatusActionsProps = {
    variant?: "default" | "canvas";
    onOpenShortcuts?: () => void;
};

export function UserStatusActions({ variant = "default", onOpenShortcuts }: UserStatusActionsProps) {
    const theme = useThemeStore((state) => state.theme);
    const user = useUserStore((state) => state.user);
    const openAccountCenter = useAccountCenterStore((state) => state.openAccountCenter);
    const setShortcutsHandler = useAccountCenterStore((state) => state.setShortcutsHandler);
    const canvasTheme = canvasThemes[theme];
    const userName = user?.username || "";
    const credits = user?.credits ?? 0;
    const avatarUrl = user?.avatarUrl?.trim();
    const avatarText = (userName.trim()[0] || "U").toUpperCase();
    const naturalIconClass = "inline-flex size-7 shrink-0 items-center justify-center text-stone-600 transition hover:text-stone-950 dark:text-stone-300 dark:hover:text-white [&_svg]:size-4";
    const iconStyle: CSSProperties | undefined = variant === "canvas" ? { color: canvasTheme.node.text } : undefined;
    const avatarStyle: CSSProperties | undefined = variant === "canvas" ? { borderColor: canvasTheme.toolbar.border, color: canvasTheme.node.text, background: "transparent" } : undefined;

    useEffect(() => {
        if (!onOpenShortcuts) return;
        setShortcutsHandler(onOpenShortcuts);
        return () => setShortcutsHandler(null);
    }, [onOpenShortcuts, setShortcutsHandler]);

    return (
        <div className="inline-flex shrink-0 items-center gap-1">
            {user ? (
                <div
                    className={cn(
                        "inline-flex h-8 shrink-0 overflow-hidden rounded-full border text-xs font-medium",
                        variant === "default" && "border-stone-300 bg-stone-50/80 dark:border-stone-600 dark:bg-stone-900/40",
                        variant === "canvas" && "opacity-90",
                    )}
                    style={variant === "canvas" ? { borderColor: canvasTheme.toolbar.border } : undefined}
                >
                    <Tooltip title="查看账单" placement="bottom">
                        <button
                            type="button"
                            onClick={() => openAccountCenter("billing")}
                            className={cn(
                                "flex h-full items-center gap-1 px-2.5 tabular-nums",
                                variant === "default" && "text-stone-600 hover:bg-stone-100 hover:text-stone-950 dark:text-stone-300 dark:hover:bg-stone-800 dark:hover:text-white",
                            )}
                            style={variant === "canvas" ? { color: canvasTheme.node.text } : undefined}
                            aria-label="查看账单"
                        >
                            <CreditSymbol className="text-sm leading-none" />
                            <span>{credits.toLocaleString()}</span>
                        </button>
                    </Tooltip>
                    <button
                        type="button"
                        onClick={() => openAccountCenter("recharge")}
                        className={cn(
                            "flex h-full items-center border-l px-2.5 transition",
                            variant === "default" &&
                                "border-stone-300 text-stone-700 hover:bg-stone-100 hover:text-stone-950 dark:border-stone-600 dark:text-stone-200 dark:hover:bg-stone-800 dark:hover:text-white",
                            variant === "canvas" && "hover:opacity-100",
                        )}
                        style={
                            variant === "canvas"
                                ? { color: canvasTheme.node.text, borderColor: canvasTheme.toolbar.border }
                                : undefined
                        }
                    >
                        充值
                    </button>
                </div>
            ) : null}
            {!user && onOpenShortcuts ? (
                <button type="button" className={naturalIconClass} style={iconStyle} onClick={onOpenShortcuts} aria-label="快捷键" title="快捷键">
                    <Keyboard className="size-4" />
                </button>
            ) : null}
            {!user ? (
                <Link href="/login" className="px-1.5 text-sm font-medium text-stone-600 underline-offset-4 transition hover:text-stone-950 hover:underline dark:text-stone-300 dark:hover:text-stone-100" style={iconStyle}>
                    登录
                </Link>
            ) : null}
            {user ? (
                <button
                    type="button"
                    className="flex size-7 shrink-0 items-center justify-center rounded-full bg-transparent p-0 text-[0] leading-[0] transition"
                    aria-label="账户中心"
                    title="账户中心"
                    onClick={() => openAccountCenter("overview")}
                >
                    <Avatar
                        size={24}
                        src={avatarUrl ? <img src={avatarUrl} alt={userName} referrerPolicy="no-referrer" /> : undefined}
                        alt={userName}
                        className="!flex !items-center !justify-center border border-stone-300 bg-transparent text-[11px] font-semibold text-stone-800 transition hover:border-stone-500 hover:text-stone-950 dark:border-stone-700 dark:text-stone-100 dark:hover:border-stone-400 dark:hover:text-white"
                        style={avatarStyle}
                    >
                        {avatarText}
                    </Avatar>
                </button>
            ) : null}
        </div>
    );
}
