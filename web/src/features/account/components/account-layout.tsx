import { App } from "antd";
import {
    ArrowUpRight,
    Brain,
    LogOut,
    Receipt,
    ScrollText,
    Shield,
    ShieldCheck,
    SlidersHorizontal,
} from "lucide-react";
import type { ComponentType } from "react";
import { NavLink, Outlet } from "react-router";

import { cn } from "@/shared/lib/utils";
import { useUserStore } from "@/shared/stores/use-user-store";

type AccountNavItem = {
    to: string;
    label: string;
    icon: ComponentType<{ className?: string }>;
    end?: boolean;
    externalJump?: boolean;
    adminOnly?: boolean;
};

type AccountNavGroup = {
    title: string;
    items: AccountNavItem[];
};

const navGroups: AccountNavGroup[] = [
    {
        title: "账户",
        items: [
            { to: "/account/security", label: "账号与安全", icon: ShieldCheck },
            { to: "/account/billing", label: "账单与订单", icon: Receipt },
        ],
    },
    {
        title: "创作",
        items: [
            { to: "/account/preferences", label: "AI 与偏好", icon: SlidersHorizontal },
            { to: "/account/memory", label: "Agent 记忆", icon: Brain },
        ],
    },
    {
        title: "系统",
        items: [
            { to: "/account/version", label: "更新日志", icon: ScrollText },
            { to: "/admin", label: "管理后台", icon: Shield, externalJump: true, adminOnly: true },
        ],
    },
];

/**
 * 独立个人中心外壳（`/account/*`）：
 * 与顶部导航 `max-w-7xl` 基准线严格对齐，消除宽屏左右割裂空白；
 * 桌面端左侧固定分区导航（显式 `!bg-*` / `!text-*` 避免被 antd reset 覆盖），移动端折叠为横向滚动标签栏。
 */
export function AccountLayout() {
    const { modal, message } = App.useApp();
    const user = useUserStore((state) => state.user);
    const logout = useUserStore((state) => state.clearSession);

    if (!user) return null;

    const isAdmin = user.role === "admin";
    const visibleGroups = navGroups
        .map((group) => ({
            ...group,
            items: group.items.filter((item) => !item.adminOnly || isAdmin),
        }))
        .filter((group) => group.items.length > 0);
    const flatItems = visibleGroups.flatMap((group) => group.items);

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
                    message.warning(
                        error instanceof Error
                            ? `服务端退出异常，已清理本地登录态：${error.message}`
                            : "服务端退出异常，已清理本地登录态",
                    );
                }
            },
        });
    };

    return (
        <div className="hover-scrollbar h-full overflow-y-auto bg-white dark:bg-zinc-950">
            <div className="mx-auto flex min-h-full w-full max-w-7xl flex-col px-4 md:flex-row md:px-6">
                {/* 移动端顶部横向导航 */}
                <div className="-mx-4 mb-6 shrink-0 border-b border-zinc-200/80 bg-zinc-50/80 px-4 pt-3 pb-2.5 md:hidden dark:border-zinc-800 dark:bg-zinc-900/40">
                    <div className="mb-2.5 flex items-center justify-between gap-2">
                        <span className="text-sm font-semibold text-zinc-950 dark:text-zinc-100">个人中心</span>
                        <button
                            type="button"
                            onClick={confirmLogout}
                            className="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs !text-zinc-500 transition-colors hover:!bg-red-50 hover:!text-red-600 dark:!text-zinc-400 dark:hover:!bg-red-950/40 dark:hover:!text-red-400"
                        >
                            <LogOut className="size-3.5" />
                            退出登录
                        </button>
                    </div>
                    <nav aria-label="账户中心导航" className="hide-scrollbar -mx-4 flex items-center gap-1 overflow-x-auto px-4">
                        {flatItems.map((item) => {
                            const Icon = item.icon;
                            return (
                                <NavLink
                                    key={item.to}
                                    to={item.to}
                                    end={item.end}
                                    className={({ isActive }) =>
                                        cn(
                                            "inline-flex shrink-0 items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-xs transition-colors",
                                            isActive
                                                ? "!bg-zinc-900 font-medium !text-white dark:!bg-zinc-100 dark:!text-zinc-950"
                                                : "!text-zinc-600 hover:!bg-zinc-200/70 hover:!text-zinc-950 dark:!text-zinc-400 dark:hover:!bg-zinc-800 dark:hover:!text-zinc-100",
                                        )
                                    }
                                >
                                    <Icon className="size-3.5 shrink-0" />
                                    <span>{item.label}</span>
                                </NavLink>
                            );
                        })}
                    </nav>
                </div>

                {/* 桌面端固定左侧导航（与顶栏 Logo 精准左对齐） */}
                <aside className="hidden w-[228px] shrink-0 flex-col border-r border-zinc-200/80 py-8 pr-5 md:sticky md:top-0 md:flex md:h-[calc(100dvh-4rem)] dark:border-zinc-800/90">
                    <nav aria-label="账户中心侧边导航" className="hover-scrollbar flex-1 space-y-6 overflow-y-auto pb-4">
                        {visibleGroups.map((group) => (
                            <div key={group.title}>
                                <div className="mb-1.5 px-2.5 text-[11px] font-medium text-zinc-400 dark:text-zinc-500">
                                    {group.title}
                                </div>
                                <div className="space-y-0.5">
                                    {group.items.map((item) => {
                                        const Icon = item.icon;
                                        return (
                                            <NavLink
                                                key={item.to}
                                                to={item.to}
                                                end={item.end}
                                                className={({ isActive }) =>
                                                    cn(
                                                        "group relative flex h-9 items-center gap-2.5 rounded-lg px-2.5 text-[13.5px] transition-colors",
                                                        isActive
                                                            ? "!bg-zinc-100 font-medium !text-zinc-950 dark:!bg-zinc-800/90 dark:!text-zinc-50"
                                                            : "!text-zinc-600 hover:!bg-zinc-100/70 hover:!text-zinc-950 dark:!text-zinc-400 dark:hover:!bg-zinc-900 dark:hover:!text-zinc-100",
                                                    )
                                                }
                                            >
                                                {({ isActive }) => (
                                                    <>
                                                        <Icon
                                                            className={cn(
                                                                "size-4 shrink-0 stroke-[1.75] transition-colors",
                                                                isActive
                                                                    ? "text-zinc-950 dark:text-zinc-50"
                                                                    : "text-zinc-400 group-hover:text-zinc-700 dark:text-zinc-500 dark:group-hover:text-zinc-300",
                                                            )}
                                                        />
                                                        <span className="flex-1 truncate">{item.label}</span>
                                                        {item.externalJump ? (
                                                            <ArrowUpRight className="size-3.5 shrink-0 text-zinc-400 transition-transform group-hover:translate-x-0.5 group-hover:-translate-y-0.5" />
                                                        ) : null}
                                                    </>
                                                )}
                                            </NavLink>
                                        );
                                    })}
                                </div>
                            </div>
                        ))}
                    </nav>

                    <div className="border-t border-zinc-200/80 pt-3 dark:border-zinc-800/90">
                        <button
                            type="button"
                            onClick={confirmLogout}
                            className="flex h-9 w-full items-center gap-2.5 rounded-lg px-2.5 text-left text-[13.5px] !text-zinc-500 transition-colors hover:!bg-red-50 hover:!text-red-600 dark:!text-zinc-400 dark:hover:!bg-red-950/40 dark:hover:!text-red-400"
                        >
                            <LogOut className="size-4 shrink-0 stroke-[1.75]" />
                            <span>退出登录</span>
                        </button>
                    </div>
                </aside>

                {/* 右侧主内容区：紧贴侧栏舒适留白，消除宽屏割裂 */}
                <main className="min-w-0 flex-1 pb-14 md:py-8 md:pl-12 lg:pl-16">
                    <div className="w-full max-w-4xl">
                        <Outlet />
                    </div>
                </main>
            </div>
        </div>
    );
}
