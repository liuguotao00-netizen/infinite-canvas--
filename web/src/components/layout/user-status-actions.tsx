"use client";

import type { CSSProperties, RefObject } from "react";
import { Avatar, Dropdown, Tooltip } from "antd";
import { Keyboard, LogOut, Settings2, Shield, UserRound, Wallet } from "lucide-react";
import type { ItemType } from "antd/es/menu/interface";
import Link from "next/link";

import { AnimatedThemeToggler } from "@/components/ui/animated-theme-toggler";
import { VersionReleaseModal } from "@/components/layout/version-release-modal";
import { CreditSymbol } from "@/constant/credits";
import { canvasThemes } from "@/lib/canvas-theme";
import { cn } from "@/lib/utils";
import { useConfigStore } from "@/stores/use-config-store";
import { useQwenEmbedStore } from "@/stores/use-qwen-embed-store";
import { useThemeStore } from "@/stores/use-theme-store";
import { useUserStore } from "@/stores/use-user-store";

type UserStatusActionsProps = {
    showConfig?: boolean;
    variant?: "default" | "canvas";
    onOpenShortcuts?: () => void;
    accountOpen?: boolean;
    onAccountOpenChange?: (open: boolean) => void;
    accountRef?: RefObject<HTMLDivElement | null>;
    getPopupContainer?: (node: HTMLElement) => HTMLElement;
};

export function UserStatusActions({ showConfig = true, variant = "default", onOpenShortcuts, accountOpen, onAccountOpenChange, accountRef, getPopupContainer }: UserStatusActionsProps) {
    const theme = useThemeStore((state) => state.theme);
    const setTheme = useThemeStore((state) => state.setTheme);
    const user = useUserStore((state) => state.user);
    const logout = useUserStore((state) => state.clearSession);
    const openConfigDialog = useConfigStore((state) => state.openConfigDialog);
    const qwenEmbed = useQwenEmbedStore((state) => state.active);
    const hideLocalBilling = qwenEmbed || Boolean(user?.qwenLinked);
    const canvasTheme = canvasThemes[theme];
    const userName = user?.username || "";
    const credits = user?.credits ?? 0;
    const avatarUrl = user?.avatarUrl?.trim();
    const avatarText = (userName.trim()[0] || "U").toUpperCase();
    const naturalIconClass = "inline-flex size-7 shrink-0 items-center justify-center text-stone-600 transition hover:text-stone-950 dark:text-stone-300 dark:hover:text-white [&_svg]:size-4";
    const iconStyle: CSSProperties | undefined = variant === "canvas" ? { color: canvasTheme.node.text } : undefined;
    const versionStyle = iconStyle;
    const avatarStyle: CSSProperties | undefined = variant === "canvas" ? { borderColor: canvasTheme.toolbar.border, color: canvasTheme.node.text, background: "transparent" } : undefined;
    const menuItems: ItemType[] = [
        { key: "user", disabled: true, label: <span className="font-medium text-current">{hideLocalBilling ? `${userName}（千问）` : userName}</span> },
        ...(hideLocalBilling ? [] : [
            { key: "security", icon: <UserRound className="size-4" />, label: <Link href="/account/security">账号安全</Link> },
            { key: "recharge", icon: <Wallet className="size-4" />, label: <Link href="/recharge">算力充值</Link> },
            { key: "billing", icon: <UserRound className="size-4" />, label: <Link href="/account/billing">账单</Link> },
        ]),
        ...(user?.role === "admin" ? [{ key: "admin", icon: <Shield className="size-4" />, label: <Link href="/admin">管理后台</Link> }] : []),
        ...(onOpenShortcuts ? [{ key: "shortcuts", icon: <Keyboard className="size-4" />, label: "快捷键", onClick: onOpenShortcuts }] : []),
        { type: "divider" },
        { key: "logout", icon: <LogOut className="size-4" />, label: hideLocalBilling ? "断开会话" : "退出登录", onClick: () => void logout() },
    ];

    return (
        <div className="inline-flex shrink-0 items-center gap-1">
            {showConfig ? (
                <button type="button" className={naturalIconClass} style={iconStyle} onClick={() => openConfigDialog(false)} aria-label="配置" title="配置">
                    <Settings2 className="size-4" />
                </button>
            ) : null}
            <AnimatedThemeToggler theme={theme} onThemeChange={setTheme} className={naturalIconClass} style={iconStyle} aria-label={theme === "dark" ? "切换到浅色主题" : "切换到深色主题"} title={theme === "dark" ? "切换到浅色主题" : "切换到深色主题"} />
            <VersionReleaseModal style={versionStyle} />
            {user && !hideLocalBilling ? (
                <div
                    className={cn(
                        "inline-flex h-8 shrink-0 overflow-hidden rounded-full border text-xs font-medium",
                        variant === "default" && "border-stone-300 bg-stone-50/80 dark:border-stone-600 dark:bg-stone-900/40",
                        variant === "canvas" && "opacity-90",
                    )}
                    style={variant === "canvas" ? { borderColor: canvasTheme.toolbar.border } : undefined}
                >
                    <Tooltip title="当前算力点余额" placement="bottom">
                        <div
                            className={cn(
                                "flex h-full cursor-default items-center gap-1 px-2.5 tabular-nums",
                                variant === "default" && "text-stone-600 dark:text-stone-300",
                            )}
                            style={variant === "canvas" ? { color: canvasTheme.node.text } : undefined}
                        >
                            <CreditSymbol className="text-sm leading-none" />
                            <span>{credits.toLocaleString()}</span>
                        </div>
                    </Tooltip>
                    <Link
                        href="/recharge"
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
                    </Link>
                </div>
            ) : user && hideLocalBilling ? (
                <div
                    className={cn(
                        "inline-flex h-8 items-center rounded-full border px-2.5 text-xs",
                        variant === "default" && "border-stone-300 text-stone-600 dark:border-stone-600 dark:text-stone-300",
                    )}
                    style={variant === "canvas" ? { borderColor: canvasTheme.toolbar.border, color: canvasTheme.node.text } : undefined}
                    title="算力由千问积分结算"
                >
                    千问积分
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
                <div ref={accountRef}>
                    <Dropdown open={accountOpen} onOpenChange={onAccountOpenChange} trigger={["click"]} placement="bottomRight" getPopupContainer={getPopupContainer} styles={{ root: { minWidth: 150 } }} menu={{ items: menuItems }}>
                        <button type="button" className="flex size-7 shrink-0 items-center justify-center rounded-full bg-transparent p-0 text-[0] leading-[0] transition" aria-label="账户菜单">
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
                    </Dropdown>
                </div>
            ) : null}
        </div>
    );
}
