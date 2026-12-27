import { App, Avatar, Button, Modal } from "antd";
import {
    Brain,
    History,
    Keyboard,
    LogOut,
    Receipt,
    ScrollText,
    Settings2,
    Shield,
    LayoutDashboard,
} from "lucide-react";
import { useNavigate } from "react-router";

import { SecurityView } from "@/features/account";
import { BillingView } from "@/features/account";
import { AppPreferencesPanel } from "@/features/layout/components/app-config-modal";
import { AgentMemoryPane } from "./agent-memory-pane";
import { AgentProfileEditor } from "@/shared/components/agent-memory/agent-profile-editor";
import { VersionReleaseContent } from "@/features/layout/components/version-release-content";
import { StorageCapacityBar } from "@/shared/components/storage-capacity-bar";
import { getAuthUserDisplayName } from "@/shared/api/auth";
import { CreditSymbol } from "@/shared/constant/credits";
import { APP_VERSION } from "@/shared/constant/env";
import { useUserStorageUsage } from "@/shared/hooks/use-user-storage-usage";
import { cn } from "@/shared/lib/utils";
import { type AccountCenterSection, useAccountCenterStore } from "@/shared/stores/use-account-center-store";
import { useUserStore } from "@/shared/stores/use-user-store";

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
    { key: "memory", label: "Agent 记忆", icon: Brain },
    { key: "version", label: "版本说明", icon: ScrollText },
    { key: "billing", label: "账单", icon: Receipt },
    { key: "shortcuts", label: "快捷键", icon: Keyboard, shortcutsOnly: true },
    { key: "admin", label: "管理后台", icon: Shield, adminOnly: true },
];

export function AccountCenterModal() {
    const { modal, message } = App.useApp();
    const navigate = useNavigate();
    const closeAccountCenter = useAccountCenterStore((state) => state.closeAccountCenter);
    const open = useAccountCenterStore((state) => state.open);
    const section = useAccountCenterStore((state) => state.section);
    const shortcutsHandler = useAccountCenterStore((state) => state.shortcutsHandler);
    const setSection = useAccountCenterStore((state) => state.setSection);
    const user = useUserStore((state) => state.user);
    const logout = useUserStore((state) => state.clearSession);
    const { usage: storageUsage, loading: storageUsageLoading } = useUserStorageUsage(open && section === "overview");

    if (!user) return null;

    const userName = getAuthUserDisplayName(user);
    const avatarUrl = user.avatarUrl?.trim();
    const avatarText = (userName.trim()[0] || "U").toUpperCase();
    const credits = user.credits ?? 0;
    const visibleNav = navItems.filter((item) => {
        if (item.adminOnly && user.role !== "admin") return false;
        if (item.shortcutsOnly && !shortcutsHandler) return false;
        return true;
    });

    const selectSection = (key: AccountCenterSection) => {
        if (key === "admin") {
            closeAccountCenter();
            navigate("/admin");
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
            onOk: async () => {
                try {
                    await logout();
                } catch (error) {
                    message.warning(error instanceof Error ? `服务端退出异常，已清理本地登录态：${error.message}` : "服务端退出异常，已清理本地登录态");
                } finally {
                    closeAccountCenter();
                }
            },
        });
    };

    return (
        <Modal
            open={open}
            onCancel={() => {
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
                <aside className="flex w-[200px] shrink-0 flex-col border-r border-zinc-200 bg-zinc-50/80 dark:border-zinc-800 dark:bg-zinc-900/40">
                    <div className="border-b border-zinc-200 px-4 py-4 dark:border-zinc-800">
                        <div className="text-sm font-semibold text-zinc-950 dark:text-zinc-100">账户中心</div>
                        <div className="mt-0.5 truncate text-xs text-zinc-500">{userName}</div>
                    </div>
                    <nav className="hover-scrollbar flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto p-2">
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
                                            ? "bg-zinc-200/80 font-medium text-zinc-950 dark:bg-zinc-800 dark:text-zinc-100"
                                            : "text-zinc-600 hover:bg-zinc-200/50 hover:text-zinc-950 dark:text-zinc-400 dark:hover:bg-zinc-800/60 dark:hover:text-zinc-100",
                                    )}
                                >
                                    <Icon className="size-4 shrink-0 opacity-80" />
                                    <span className="truncate">{item.label}</span>
                                </button>
                            );
                        })}
                    </nav>
                    <div className="border-t border-zinc-200 p-2 dark:border-zinc-800">
                        <button
                            type="button"
                            onClick={confirmLogout}
                            className="flex w-full items-center gap-2 rounded-md px-2.5 py-2 text-left text-sm text-zinc-600 transition hover:bg-red-50 hover:text-red-600 dark:text-zinc-400 dark:hover:bg-red-950/40 dark:hover:text-red-400"
                        >
                            <LogOut className="size-4 shrink-0" />
                            退出登录
                        </button>
                    </div>
                </aside>

                <section className="relative flex min-w-0 flex-1 flex-col">
                    <div className={cn("hover-scrollbar min-h-0 flex-1 p-5", section === "preferences" ? "flex flex-col overflow-hidden" : "overflow-y-auto")}>
                        {section === "overview" ? (
                            <div className="space-y-4">
                                <div className="flex flex-wrap items-center gap-4 rounded-xl border border-zinc-200 p-4 dark:border-zinc-800">
                                    <Avatar
                                        size={56}
                                        src={avatarUrl ? <img src={avatarUrl} alt={userName} referrerPolicy="no-referrer" /> : undefined}
                                        className="!flex !items-center !justify-center border border-zinc-300 bg-transparent text-lg font-semibold dark:border-zinc-700"
                                    >
                                        {avatarText}
                                    </Avatar>
                                    <div className="min-w-0 flex-1">
                                        <div className="truncate text-lg font-semibold text-zinc-950 dark:text-zinc-100">{userName}</div>
                                        <div className="mt-1 text-xs text-zinc-500">{user.role === "admin" ? "管理员" : "用户"} · v{APP_VERSION}</div>
                                        <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-sm text-zinc-700 dark:text-zinc-300">
                                            <span className="inline-flex items-center gap-1.5">
                                                <CreditSymbol className="text-base" />
                                                <span className="font-medium tabular-nums">{credits.toLocaleString()}</span>
                                                <span className="text-zinc-500">算力</span>
                                            </span>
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
                                            <div className="mt-2 flex flex-wrap gap-2">
                                                <Button
                                                    size="small"
                                                    onClick={() => {
                                                        closeAccountCenter();
                                                        navigate("/assets");
                                                    }}
                                                >
                                                    清理素材
                                                </Button>
                                                <Button
                                                    size="small"
                                                    type="primary"
                                                    onClick={() => {
                                                        closeAccountCenter();
                                                        navigate("/recharge?tab=storage");
                                                    }}
                                                >
                                                    购买空间
                                                </Button>
                                            </div>
                                        </div>
                                    </div>
                                </div>
                                <SecurityView hideTitle showSessions={false} />
                            </div>
                        ) : null}

                        {section === "sessions" ? <SecurityView hideTitle showAccount={false} /> : null}
                        {section === "memory" ? (
                            <div className="space-y-4">
                                <AgentMemoryPane userId={user.id} active={open && section === "memory"} />
                                <AgentProfileEditor
                                    userId={user.id}
                                    scope="user"
                                    title="我的长期偏好"
                                    active={open && section === "memory"}
                                />
                            </div>
                        ) : null}

                        {section === "version" ? <VersionReleaseContent /> : null}
                        {section === "billing" ? <BillingView compact /> : null}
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
