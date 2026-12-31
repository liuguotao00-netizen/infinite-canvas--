import type { CSSProperties } from "react";
import { App, Avatar, Popover } from "antd";
import { Laptop, LogOut, ScrollText, Shield, UserRound } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router";

import { getAuthUserDisplayName } from "@/shared/api/auth";
import { APP_VERSION } from "@/shared/constant/env";
import { useUserStorageUsage } from "@/shared/hooks/use-user-storage-usage";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { formatStorageBytes } from "@/shared/lib/storage-format";
import { cn } from "@/shared/lib/utils";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { useUserStore } from "@/shared/stores/use-user-store";

type UserAccountPopoverProps = {
    variant?: "default" | "canvas";
};

/**
 * 右上角头像悬浮菜单：
 * 保持极简分层——身份信息 + 单条全宽云端空间进度 + 核心直达入口 + 退出登录。
 * 桌面端悬停平滑展开并兼容点击打开；仅展开时按需拉取空间用量。
 */
export function UserAccountPopover({ variant = "default" }: UserAccountPopoverProps) {
    const { modal, message } = App.useApp();
    const theme = useThemeStore((state) => state.theme);
    const user = useUserStore((state) => state.user);
    const logout = useUserStore((state) => state.clearSession);
    const localBridgeEnabled = useConfigStore((state) => state.publicSettings?.features?.localBridgeEnabled === true);
    const [open, setOpen] = useState(false);

    const { usage: storageUsage, loading: storageLoading } = useUserStorageUsage(open);

    if (!user) return null;

    const canvasTheme = canvasThemes[theme];
    const userName = getAuthUserDisplayName(user);
    const avatarUrl = user.avatarUrl?.trim();
    const avatarText = (userName.trim()[0] || "U").toUpperCase();
    const isAdmin = user.role === "admin";
    const groupLabel = user.userGroup?.badgeLabel?.trim() || user.userGroup?.name?.trim() || "";
    const subIdentity = user.phoneMasked?.trim() || `@${user.username}`;
    const avatarStyle: CSSProperties | undefined =
        variant === "canvas"
            ? { borderColor: canvasTheme.toolbar.border, color: canvasTheme.node.text, background: "transparent" }
            : undefined;

    const close = () => setOpen(false);

    const usedBytes = Math.max(0, Number(storageUsage?.bytes) || 0);
    const quotaBytes = storageUsage?.unlimited ? 0 : Math.max(0, Number(storageUsage?.quotaBytes) || 0);
    const hasQuota = quotaBytes > 0;
    const usagePercent = hasQuota ? Math.min(100, (usedBytes / quotaBytes) * 100) : 0;
    const storageCritical = Boolean(
        hasQuota && (storageUsage?.readOnly || storageUsage?.overLimit || (quotaBytes - usedBytes) / quotaBytes <= 0.05),
    );

    const confirmLogout = () => {
        close();
        modal.confirm({
            title: "退出登录",
            content: "确定退出当前账号吗？",
            okText: "退出",
            cancelText: "取消",
            onOk: async () => {
                try {
                    await logout();
                } catch (error) {
                    message.warning(
                        error instanceof Error
                            ? `服务端退出异常，已清理本地登录态：${error.message}`
                            : "服务端退出异常，已清理本地登录态",
                    );
                }
            },
        });
    };

    const content = (
        <div className="w-[248px] select-none bg-popover text-popover-foreground">
            {/* 身份摘要 + 单条全宽空间进度 */}
            <div className="px-3.5 pt-3.5 pb-3">
                <Link to="/account" onClick={close} className="flex items-center gap-2.5">
                    <Avatar
                        size={36}
                        src={avatarUrl ? <img src={avatarUrl} alt={userName} referrerPolicy="no-referrer" /> : undefined}
                        className="!flex shrink-0 !items-center !justify-center border border-zinc-300 bg-zinc-50 text-sm font-semibold text-zinc-800 dark:border-zinc-700 dark:bg-zinc-900 dark:text-zinc-100"
                    >
                        {avatarText}
                    </Avatar>
                    <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-1.5">
                            <span className="truncate text-sm font-semibold text-zinc-950 dark:text-zinc-100">
                                {userName}
                            </span>
                            {isAdmin ? (
                                <span className="shrink-0 rounded bg-zinc-900 px-1.5 py-0.5 text-[10px] font-medium leading-none text-white dark:bg-zinc-100 dark:text-zinc-900">
                                    管理员
                                </span>
                            ) : groupLabel ? (
                                <span className="shrink-0 rounded border border-zinc-200 bg-zinc-100 px-1.5 py-0.5 text-[10px] font-medium leading-none text-zinc-600 dark:border-zinc-700 dark:bg-zinc-800 dark:text-zinc-300">
                                    {groupLabel}
                                </span>
                            ) : null}
                        </div>
                        <div className="mt-0.5 truncate text-xs text-zinc-500 dark:text-zinc-400">{subIdentity}</div>
                    </div>
                </Link>

                <Link to="/assets" onClick={close} className="mt-3 block group">
                    <div className="flex items-center justify-between gap-2 text-[11px]">
                        <span className="text-zinc-500 dark:text-zinc-400">云端空间</span>
                        {storageLoading || !storageUsage ? (
                            <span className="h-3 w-20 animate-pulse rounded bg-zinc-200/80 dark:bg-zinc-800" aria-hidden />
                        ) : (
                            <span className="tabular-nums text-zinc-600 dark:text-zinc-300">
                                <span className={cn("font-medium", storageCritical && "text-red-500")}>
                                    {formatStorageBytes(usedBytes)}
                                </span>
                                <span className="text-zinc-400 dark:text-zinc-500">
                                    {hasQuota ? ` / ${formatStorageBytes(quotaBytes)}` : " · 不限"}
                                </span>
                            </span>
                        )}
                    </div>
                    {hasQuota ? (
                        <div className="mt-1.5 h-1 w-full overflow-hidden rounded-full bg-zinc-200/80 dark:bg-zinc-800">
                            <div
                                className={cn(
                                    "h-full rounded-full transition-[width] duration-300",
                                    storageUsage?.readOnly
                                        ? "bg-red-500"
                                        : storageCritical
                                          ? "bg-amber-500"
                                          : "bg-zinc-900 dark:bg-zinc-200",
                                )}
                                style={{ width: `${usagePercent}%` }}
                            />
                        </div>
                    ) : null}
                </Link>
            </div>

            {/* 核心入口 */}
            <nav aria-label="个人账户导航" className="border-t border-zinc-200/80 p-1.5 dark:border-zinc-800">
                <Link
                    to="/account"
                    onClick={close}
                    className="flex items-center gap-2.5 rounded-lg px-2.5 py-2 text-[13px] !text-zinc-700 transition-colors hover:!bg-zinc-100 hover:!text-zinc-950 dark:!text-zinc-300 dark:hover:!bg-zinc-800/70 dark:hover:!text-zinc-50"
                >
                    <UserRound className="size-4 shrink-0 text-zinc-500 dark:text-zinc-400" />
                    <span className="flex-1 truncate">个人信息</span>
                </Link>

                {localBridgeEnabled ? (
                    <Link
                        to="/bridge"
                        onClick={close}
                        className="flex items-center gap-2.5 rounded-lg px-2.5 py-2 text-[13px] !text-zinc-700 transition-colors hover:!bg-zinc-100 hover:!text-zinc-950 dark:!text-zinc-300 dark:hover:!bg-zinc-800/70 dark:hover:!text-zinc-50"
                    >
                        <Laptop className="size-4 shrink-0 text-zinc-500 dark:text-zinc-400" />
                        <span className="flex-1 truncate">本地连接</span>
                    </Link>
                ) : null}

                <Link
                    to="/account/version"
                    onClick={close}
                    className="flex items-center gap-2.5 rounded-lg px-2.5 py-2 text-[13px] !text-zinc-700 transition-colors hover:!bg-zinc-100 hover:!text-zinc-950 dark:!text-zinc-300 dark:hover:!bg-zinc-800/70 dark:hover:!text-zinc-50"
                >
                    <ScrollText className="size-4 shrink-0 text-zinc-500 dark:text-zinc-400" />
                    <span className="flex-1 truncate">更新日志</span>
                    <span className="shrink-0 font-mono text-[11px] text-zinc-400 dark:text-zinc-500">{APP_VERSION}</span>
                </Link>

                {isAdmin ? (
                    <Link
                        to="/admin"
                        onClick={close}
                        className="flex items-center gap-2.5 rounded-lg px-2.5 py-2 text-[13px] !text-zinc-700 transition-colors hover:!bg-zinc-100 hover:!text-zinc-950 dark:!text-zinc-300 dark:hover:!bg-zinc-800/70 dark:hover:!text-zinc-50"
                    >
                        <Shield className="size-4 shrink-0 text-zinc-500 dark:text-zinc-400" />
                        <span className="flex-1 truncate">管理后台</span>
                    </Link>
                ) : null}
            </nav>

            {/* 退出登录 */}
            <div className="border-t border-zinc-200/80 p-1.5 dark:border-zinc-800">
                <button
                    type="button"
                    onClick={confirmLogout}
                    className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left text-[13px] !text-zinc-600 transition-colors hover:!bg-red-50 hover:!text-red-600 dark:!text-zinc-400 dark:hover:!bg-red-950/40 dark:hover:!text-red-400"
                >
                    <LogOut className="size-4 shrink-0" />
                    <span>退出登录</span>
                </button>
            </div>
        </div>
    );

    return (
        <Popover
            open={open}
            onOpenChange={setOpen}
            trigger={["hover", "click"]}
            placement="bottomRight"
            arrow={false}
            mouseEnterDelay={0.12}
            mouseLeaveDelay={0.25}
            content={content}
            styles={{
                container: {
                    padding: 0,
                    overflow: "hidden",
                    borderRadius: 12,
                },
            }}
        >
            <button
                type="button"
                className="flex size-7 shrink-0 items-center justify-center rounded-full bg-transparent p-0 text-[0] leading-[0] transition"
                aria-label="账户中心"
                aria-expanded={open}
            >
                <Avatar
                    size={24}
                    src={avatarUrl ? <img src={avatarUrl} alt={userName} referrerPolicy="no-referrer" /> : undefined}
                    alt={userName}
                    className="!flex !items-center !justify-center border border-zinc-300 bg-transparent text-[11px] font-semibold text-zinc-800 transition hover:border-zinc-500 hover:text-zinc-950 dark:border-zinc-700 dark:text-zinc-100 dark:hover:border-zinc-400 dark:hover:text-white"
                    style={avatarStyle}
                >
                    {avatarText}
                </Avatar>
            </button>
        </Popover>
    );
}
