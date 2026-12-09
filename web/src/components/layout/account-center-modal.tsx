"use client";

import { App, Avatar, Button, Modal } from "antd";
import {
    History,
    Keyboard,
    LogOut,
    Palette,
    Receipt,
    ScrollText,
    Settings2,
    Shield,
    Wallet,
    LayoutDashboard,
} from "lucide-react";
import { useRouter } from "next/navigation";
import { useEffect } from "react";

import { SecurityView } from "@/app/(user)/account/security/security-view";
import { BillingView } from "@/app/(user)/account/billing/billing-view";
import { RechargeView } from "@/app/(user)/recharge/recharge-view";
import { AppPreferencesPanel } from "@/components/layout/app-config-modal";
import { VersionReleaseContent } from "@/components/layout/version-release-content";
import { StorageCapacityBar } from "@/components/storage/storage-capacity-bar";
import { AnimatedThemeToggler } from "@/components/ui/animated-theme-toggler";
import { CreditSymbol } from "@/constant/credits";
import { APP_VERSION } from "@/constant/env";
import { useUserStorageUsage } from "@/hooks/use-user-storage-usage";
import { cn } from "@/lib/utils";
import { type AccountCenterSection, type AccountRechargeTab, useAccountCenterStore } from "@/stores/use-account-center-store";
import { useConfigStore } from "@/stores/use-config-store";
import { useThemeStore } from "@/stores/use-theme-store";
import { useUserStore } from "@/stores/use-user-store";

type NavItem = {
    key: AccountCenterSection;
    label: string;
    icon: typeof LayoutDashboard;
    adminOnly?: boolean;
    shortcutsOnly?: boolean;
};

function formatMembershipEndsAt(value: string) {
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return value;
    return date.toLocaleString("zh-CN", { hour12: false });
}

const navItems: NavItem[] = [
    { key: "overview", label: "概览", icon: LayoutDashboard },
    { key: "sessions", label: "登录记录", icon: History },
    { key: "preferences", label: "AI 与偏好", icon: Settings2 },
    { key: "appearance", label: "外观", icon: Palette },
    { key: "version", label: "版本说明", icon: ScrollText },
    { key: "billing", label: "账单", icon: Receipt },
    { key: "recharge", label: "算力充值", icon: Wallet },
    { key: "shortcuts", label: "快捷键", icon: Keyboard, shortcutsOnly: true },
    { key: "admin", label: "管理后台", icon: Shield, adminOnly: true },
];

export function AccountCenterModal() {
    const { modal } = App.useApp();
    const router = useRouter();
    const open = useAccountCenterStore((state) => state.open);
    const section = useAccountCenterStore((state) => state.section);
    const shortcutsHandler = useAccountCenterStore((state) => state.shortcutsHandler);
    const closeAccountCenter = useAccountCenterStore((state) => state.closeAccountCenter);
    const setSection = useAccountCenterStore((state) => state.setSection);
    const rechargeTab = useAccountCenterStore((state) => state.rechargeTab);
    const rechargeEntry = useAccountCenterStore((state) => state.rechargeEntry);
    const setConfigDialogOpen = useConfigStore((state) => state.setConfigDialogOpen);
    const theme = useThemeStore((state) => state.theme);
    const setTheme = useThemeStore((state) => state.setTheme);
    const user = useUserStore((state) => state.user);
    const logout = useUserStore((state) => state.clearSession);
    const { usage: storageUsage, loading: storageUsageLoading } = useUserStorageUsage(open && section === "overview");

    const allowCustomChannel = Boolean(user?.allowCustomChannel);
    const membershipGroup = user?.userGroup;
    const membershipName = membershipGroup?.name || membershipGroup?.code || "";
    const membershipEndsAt = membershipGroup?.membershipEndsAt?.trim() || "";

    useEffect(() => {
        if (!open) {
            useConfigStore.setState({ isConfigOpen: false });
            return;
        }
        useConfigStore.setState({ isConfigOpen: section === "preferences" });
    }, [open, section]);

    useEffect(() => {
        if (!open || !user || allowCustomChannel || section !== "preferences") return;
        setSection("overview");
    }, [open, user, allowCustomChannel, section, setSection]);

    if (!user) return null;

    const userName = user.username || "";
    const avatarUrl = user.avatarUrl?.trim();
    const avatarText = (userName.trim()[0] || "U").toUpperCase();
    const credits = user.credits ?? 0;
    const visibleNav = navItems.filter((item) => {
        if (item.adminOnly && user.role !== "admin") return false;
        if (item.shortcutsOnly && !shortcutsHandler) return false;
        if (item.key === "preferences" && !allowCustomChannel) return false;
        return true;
    });

    const openRecharge = (tab: AccountRechargeTab) => setSection("recharge", tab);

    const selectSection = (key: AccountCenterSection) => {
        if (key === "admin") {
            closeAccountCenter();
            router.push("/admin");
            return;
        }
        if (key === "shortcuts") {
            closeAccountCenter();
            shortcutsHandler?.();
            return;
        }
        setSection(key);
    };

    const confirmLogout = () => {
        modal.confirm({
            title: "退出登录",
            content: "确定退出当前账号吗？",
            okText: "退出",
            cancelText: "取消",
            onOk: () => {
                closeAccountCenter();
                void logout();
            },
        });
    };

    return (
        <Modal
            open={open}
            onCancel={() => {
                setConfigDialogOpen(false);
                closeAccountCenter();
            }}
            width={1040}
            centered
            footer={null}
            destroyOnHidden
            styles={{
                container: { padding: 0, overflow: "hidden" },
                header: { display: "none" },
                body: { padding: 0, height: "min(78vh, 720px)" },
            }}
            title={null}
            closable
        >
            <div className="relative flex h-full min-h-0 overflow-hidden">
                <aside className="flex w-[200px] shrink-0 flex-col border-r border-stone-200 bg-stone-50/80 dark:border-stone-800 dark:bg-stone-900/40">
                    <div className="border-b border-stone-200 px-4 py-4 dark:border-stone-800">
                        <div className="text-sm font-semibold text-stone-950 dark:text-stone-100">账户中心</div>
                        <div className="mt-0.5 truncate text-xs text-stone-500">{userName}</div>
                    </div>
                    <nav className="flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto p-2">
                        {visibleNav.map((item) => {
                            const Icon = item.icon;
                            const active = section === item.key;
                            return (
                                <button
                                    key={item.key}
                                    type="button"
                                    onClick={() => selectSection(item.key)}
                                    className={cn(
                                        "flex items-center gap-2 rounded-md px-2.5 py-2 text-left text-sm transition",
                                        active
                                            ? "bg-stone-200/80 font-medium text-stone-950 dark:bg-stone-800 dark:text-stone-100"
                                            : "text-stone-600 hover:bg-stone-200/50 hover:text-stone-950 dark:text-stone-400 dark:hover:bg-stone-800/60 dark:hover:text-stone-100",
                                    )}
                                >
                                    <Icon className="size-4 shrink-0 opacity-80" />
                                    <span className="truncate">{item.label}</span>
                                </button>
                            );
                        })}
                    </nav>
                    <div className="border-t border-stone-200 p-2 dark:border-stone-800">
                        <button
                            type="button"
                            onClick={confirmLogout}
                            className="flex w-full items-center gap-2 rounded-md px-2.5 py-2 text-left text-sm text-stone-600 transition hover:bg-red-50 hover:text-red-600 dark:text-stone-400 dark:hover:bg-red-950/40 dark:hover:text-red-400"
                        >
                            <LogOut className="size-4 shrink-0" />
                            退出登录
                        </button>
                    </div>
                </aside>

                <section className="relative flex min-w-0 flex-1 flex-col">
                    <div className={cn("min-h-0 flex-1 p-5", section === "preferences" ? "flex flex-col overflow-hidden" : "overflow-y-auto")}>
                        {section === "overview" ? (
                            <div className="space-y-4">
                                <div className="flex flex-wrap items-center gap-4 rounded-xl border border-stone-200 p-4 dark:border-stone-800">
                                    <Avatar
                                        size={56}
                                        src={avatarUrl ? <img src={avatarUrl} alt={userName} referrerPolicy="no-referrer" /> : undefined}
                                        className="!flex !items-center !justify-center border border-stone-300 bg-transparent text-lg font-semibold dark:border-stone-700"
                                    >
                                        {avatarText}
                                    </Avatar>
                                    <div className="min-w-0 flex-1">
                                        <div className="truncate text-lg font-semibold text-stone-950 dark:text-stone-100">{userName}</div>
                                        <div className="mt-1 text-xs text-stone-500">{user.role === "admin" ? "管理员" : "用户"} · v{APP_VERSION}</div>
                                        <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-sm text-stone-700 dark:text-stone-300">
                                            <span className="inline-flex items-center gap-1.5">
                                                <CreditSymbol className="text-base" />
                                                <span className="font-medium tabular-nums">{credits.toLocaleString()}</span>
                                                <span className="text-stone-500">算力</span>
                                            </span>
                                            {membershipName ? (
                                                <span>
                                                    当前权益 <span className="font-medium">{membershipName}</span>
                                                    {membershipEndsAt ? <span className="text-stone-500">，至 {formatMembershipEndsAt(membershipEndsAt)}</span> : null}
                                                </span>
                                            ) : null}
                                        </div>
                                        <div className="mt-3 max-w-md">
                                            <StorageCapacityBar
                                                loading={storageUsageLoading || !storageUsage}
                                                usedBytes={storageUsage?.bytes ?? 0}
                                                quotaBytes={storageUsage?.quotaBytes ?? 0}
                                                grantedBytes={storageUsage?.grantedBytes ?? 0}
                                                unlimited={storageUsage?.unlimited}
                                                overLimit={storageUsage?.overLimit}
                                                readOnly={storageUsage?.readOnly}
                                                readOnlyAt={storageUsage?.readOnlyAt}
                                            />
                                            {storageUsage?.readOnly ? (
                                                <p className="mt-1 mb-0 text-xs text-red-600 dark:text-red-400">账号文件已超额且宽限期结束，当前为只读。</p>
                                            ) : storageUsage?.overLimit ? (
                                                <p className="mt-1 mb-0 text-xs text-amber-700 dark:text-amber-400">
                                                    账号文件已超额，宽限期至 {storageUsage.readOnlyAt ? formatMembershipEndsAt(storageUsage.readOnlyAt) : "到期"} 后将只读。
                                                </p>
                                            ) : null}
                                        </div>
                                    </div>
                                    <div className="flex flex-col gap-2">
                                        <Button type="primary" onClick={() => openRecharge("credits")}>
                                            去充值
                                        </Button>
                                        <Button onClick={() => openRecharge("storage")}>存储扩容</Button>
                                        <Button onClick={() => openRecharge("membership")}>{membershipEndsAt ? "续费会员" : "开通会员"}</Button>
                                    </div>
                                </div>
                                <SecurityView hideTitle showSessions={false} />
                            </div>
                        ) : null}

                        {section === "sessions" ? <SecurityView hideTitle showAccount={false} /> : null}

                        {section === "appearance" ? (
                            <div>
                                <div className="mb-4">
                                    <div className="text-base font-semibold text-stone-950 dark:text-stone-100">外观</div>
                                    <div className="mt-1 text-xs text-stone-500">切换浅色 / 深色主题</div>
                                </div>
                                <div className="flex items-center justify-between gap-4 rounded-xl border border-stone-200 px-4 py-3 dark:border-stone-800">
                                    <div>
                                        <div className="text-sm font-medium text-stone-950 dark:text-stone-100">当前主题</div>
                                        <div className="mt-1 text-xs text-stone-500">{theme === "dark" ? "深色" : "浅色"}</div>
                                    </div>
                                    <AnimatedThemeToggler
                                        theme={theme}
                                        onThemeChange={setTheme}
                                        className="inline-flex size-9 items-center justify-center rounded-md border border-stone-200 text-stone-700 transition hover:bg-stone-100 dark:border-stone-700 dark:text-stone-200 dark:hover:bg-stone-800"
                                        aria-label={theme === "dark" ? "切换到浅色主题" : "切换到深色主题"}
                                        title={theme === "dark" ? "切换到浅色主题" : "切换到深色主题"}
                                    />
                                </div>
                            </div>
                        ) : null}

                        {section === "version" ? <VersionReleaseContent /> : null}
                        {section === "billing" ? <BillingView compact /> : null}
                        {section === "recharge" ? <RechargeView key={rechargeEntry} compact initialTab={rechargeTab} /> : null}

                        <div className={cn("min-h-0 w-full flex-1", section === "preferences" ? "flex" : "hidden")}>
                            <div className="flex h-full min-h-0 w-full flex-col">
                                <AppPreferencesPanel active={open && section === "preferences"} />
                            </div>
                        </div>
                    </div>
                </section>
            </div>
        </Modal>
    );
}
