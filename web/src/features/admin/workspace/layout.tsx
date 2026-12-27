import {
    ArrowLeftRight,
    BarChart3,
    Bell,
    BookOpen,
    Bot,
    ClipboardCheck,
    CloudCog,
    Database,
    FileSearch,
    FileText,
    GitBranch,
    Globe,
    HardDrive,
    Home,
    Image as ImageIcon,
    KeyRound,
    LayoutDashboard,
    LayoutGrid,
    Network,
    PanelLeftClose,
    PanelLeftOpen,
    Plug,
    Server,
    Settings,
    ShieldCheck,
    ShoppingBag,
    TrendingUp,
    User,
    Users,
    Wrench,
    Zap,
} from "lucide-react";
import { ProConfigProvider } from "@ant-design/pro-components";
import { Button, Flex, Layout, Menu, Tooltip, Typography, theme } from "antd";
import { Outlet } from "react-router";
import { useEffect, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";

import { Link } from "react-router";
import { useLocation, useNavigate } from "react-router";

import { queryErrorMessage } from "@/shared/api/client";
import { fetchAdminFeatureAvailability } from "@/features/admin";
import { adminFeaturesQueryKey, normalizeAdminFeatures } from "@/features/admin/lib/admin-features";
import { filterAdminMenuGroups, isAdminLogicalModelsPath } from "@/features/admin/lib/admin-menu";
import { AccountCenterModal } from "@/features/layout";
import { UserStatusActions } from "@/shared/components/user-status-actions";
import { BRAND_LOGO_URL, BRAND_NAME } from "@/shared/constant/brand";
import { adminLayoutStyle } from "@/shared/lib/app-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { useUserStore } from "@/shared/stores/use-user-store";

// 分组：运营监控 / 用户与运营 / 存储管理 / 模型与渠道 / 创作与扩展 / 登录管理。
const ADMIN_SIDER_COLLAPSED_KEY = "admin-sider-collapsed";

function readAdminSiderCollapsed() {
    try {
        return window.localStorage.getItem(ADMIN_SIDER_COLLAPSED_KEY) === "1";
    } catch {
        return false;
    }
}

function writeAdminSiderCollapsed(collapsed: boolean) {
    try {
        window.localStorage.setItem(ADMIN_SIDER_COLLAPSED_KEY, collapsed ? "1" : "0");
    } catch {
        /* 侧栏折叠只是界面偏好，读写失败时保持当前会话状态 */
    }
}

const adminMenuGroups = [
    {
        key: "ops-monitor",
        label: "运营监控",
        icon: <BarChart3 size={15} />,
        children: [
            { key: "/admin", label: "运行总览", icon: <BarChart3 size={15} />, title: "运行总览" },
            { key: "/admin/logs", label: "请求明细", icon: <ClipboardCheck size={15} />, title: "请求明细" },
            { key: "/admin/security-logs", label: "登录日志", icon: <ShieldCheck size={15} />, title: "登录日志" },
        ],
    },
    {
        key: "user-ops",
        label: "用户与运营",
        icon: <Users size={15} />,
        children: [
            { key: "/admin/users", label: "用户管理", icon: <User size={15} />, title: "用户管理" },
            { key: "/admin/user-groups", label: "用户分组", icon: <Users size={15} />, title: "用户分组" },
            { key: "/admin/announcements", label: "常驻通知", icon: <Bell size={15} />, title: "常驻通知" },
            { key: "/admin/home-banners", label: "首页走马灯", icon: <ImageIcon size={15} />, title: "首页走马灯" },
            { key: "/admin/credit-operations", label: "算力运营", icon: <TrendingUp size={15} />, title: "算力运营" },
            { key: "/admin/payments", label: "支付与充值", icon: <ShoppingBag size={15} />, title: "支付与充值" },
            { key: "/admin/redeem-codes", label: "兑换码", icon: <KeyRound size={15} />, title: "兑换码" },
            { key: "/admin/credit-logs", label: "算力流水", icon: <ArrowLeftRight size={15} />, title: "算力流水" },
        ],
    },
    {
        key: "storage",
        label: "存储管理",
        icon: <Database size={15} />,
        children: [
            { key: "/admin/storage-settings", label: "存储服务", icon: <Database size={15} />, title: "存储服务" },
            { key: "/admin/user-storage", label: "用户存储", icon: <Server size={15} />, title: "用户存储" },
            { key: "/admin/storage-resources", label: "存储资源", icon: <HardDrive size={15} />, title: "存储资源" },
            { key: "/admin/runtime-policy", label: "运行时配额", icon: <LayoutDashboard size={15} />, title: "运行时配额" },
            { key: "/admin/offload-jobs", label: "补传队列", icon: <CloudCog size={15} />, title: "补传队列" },
        ],
    },
    {
        key: "model-channel",
        label: "模型与渠道",
        icon: <Plug size={15} />,
        children: [
            { key: "/admin/channels", label: "渠道管理", icon: <Plug size={15} />, title: "渠道管理" },
            { key: "/admin/models", label: "模型管理", icon: <Zap size={15} />, title: "模型管理" },
            { key: "/admin/logical-models", label: "前台模型", icon: <GitBranch size={15} />, title: "前台模型" },
            { key: "/admin/plugins", label: "插件管理", icon: <Network size={15} />, title: "插件管理" },
            { key: "/admin/request-protocols", label: "请求协议", icon: <Plug size={15} />, title: "请求协议" },
        ],
    },
    {
        key: "agent-config",
        label: "Agent 配置",
        icon: <Bot size={15} />,
        children: [
            { key: "/admin/agent/tools", label: "工具调用", icon: <Wrench size={15} />, title: "Agent 工具调用配置" },
            { key: "/admin/agent/skills", label: "技能管理", icon: <LayoutGrid size={15} />, title: "技能管理" },
            { key: "/admin/agent/memory", label: "记忆管理", icon: <BookOpen size={15} />, title: "记忆管理" },
        ],
    },
    {
        key: "creative",
        label: "创作与扩展",
        icon: <LayoutGrid size={15} />,
        children: [
            { key: "/admin/public", label: "公开配置", icon: <Globe size={15} />, title: "公开配置" },
            { key: "/admin/prompts", label: "提示词模板", icon: <FileText size={15} />, title: "提示词模板" },
            { key: "/admin/workflows", label: "工作流管理", icon: <GitBranch size={15} />, title: "工作流管理" },
            { key: "/admin/assets", label: "素材库", icon: <LayoutGrid size={15} />, title: "素材库" },
        ],
    },
    {
        key: "system",
        label: "登录管理",
        icon: <Settings size={15} />,
        children: [
            { key: "/admin/settings", label: "登录与注册", icon: <Settings size={15} />, title: "登录与注册" },
            { key: "/admin/features", label: "功能开放", icon: <ShieldCheck size={15} />, title: "功能开放" },
            { key: "/admin/audit-events", label: "审计日志", icon: <FileSearch size={15} />, title: "审计日志" },
        ],
    },
];

function matchAdminNavItem(pathname: string, groups: typeof adminMenuGroups = adminMenuGroups) {
    return groups
        .flatMap((group) => group.children)
        .filter((item) => pathname === item.key || pathname.startsWith(`${item.key}/`))
        .sort((a, b) => b.key.length - a.key.length)[0];
}

export default function AdminLayout() {
    const { token: antToken } = theme.useToken();
    const navigate = useNavigate();
    const pathname = useLocation().pathname;
    const dark = useThemeStore((state) => state.theme) === "dark";
    const token = useUserStore((state) => state.user?.id ?? "");
    const user = useUserStore((state) => state.user);
    const isReady = useUserStore((state) => state.isReady);
    const [siderCollapsed, setSiderCollapsed] = useState(readAdminSiderCollapsed);
    const featuresQuery = useQuery({
        queryKey: adminFeaturesQueryKey(token),
        queryFn: async ({ signal }) => normalizeAdminFeatures((await fetchAdminFeatureAvailability(signal)).features),
        enabled: Boolean(token) && user?.role === "admin",
    });
    // 功能开关读取失败不能等同于「已关闭」：失败时保留管理入口并提示，避免误隐藏前台模型菜单或重定向。
    const featuresError = featuresQuery.isError ? queryErrorMessage(featuresQuery.error, "读取功能开放配置失败") : "";
    const frontendModelsEnabled = featuresQuery.isSuccess ? featuresQuery.data?.frontendModelsEnabled === true : true;
    const visibleMenuGroups = useMemo(() => filterAdminMenuGroups(adminMenuGroups, frontendModelsEnabled), [frontendModelsEnabled]);
    const activeNavItem = useMemo(() => matchAdminNavItem(pathname, visibleMenuGroups), [pathname, visibleMenuGroups]);
    const activeKey = activeNavItem?.key || "";
    const pageTitle = activeNavItem?.title || "管理后台";
    // 按最长匹配的二级路由反查分组；避免 /admin 的 startsWith 误吞所有 /admin/*。
    const routeOpenKeys = useMemo(() => {
        const nav = matchAdminNavItem(pathname, visibleMenuGroups);
        if (!nav) return ["ops-monitor"];
        const group = visibleMenuGroups.find((entry) => entry.children.some((item) => item.key === nav.key));
        return group ? [group.key] : ["ops-monitor"];
    }, [pathname, visibleMenuGroups]);
    const [menuOpenKeys, setMenuOpenKeys] = useState<string[]>(routeOpenKeys);
    useEffect(() => {
        // 只保证当前路由所在分组保持展开，不强制收起用户已打开的其他分组。
        setMenuOpenKeys((prev) => Array.from(new Set([...prev, ...routeOpenKeys])));
    }, [routeOpenKeys]);

    useEffect(() => {
        if (!isReady) return;
        if (!token) {
            navigate("/login?redirect=/admin", { replace: true });
            return;
        }
        if (user?.role !== "admin") {
            navigate("/", { replace: true });
        }
    }, [isReady, navigate, token, user?.role]);

    useEffect(() => {
        if (!featuresQuery.isSuccess) return;
        if (!frontendModelsEnabled && isAdminLogicalModelsPath(pathname)) {
            navigate("/admin/features", { replace: true });
        }
    }, [featuresQuery.isSuccess, frontendModelsEnabled, navigate, pathname]);

    if (!isReady || !token || user?.role !== "admin") {
        return (
            <div style={{ display: "flex", minHeight: "100vh", alignItems: "center", justifyContent: "center", background: antToken.colorBgLayout }}>
                <span />
            </div>
        );
    }

    if (isAdminLogicalModelsPath(pathname) && (featuresQuery.isPending || (featuresQuery.isSuccess && !frontendModelsEnabled))) {
        return (
            <div style={{ display: "flex", minHeight: "100vh", alignItems: "center", justifyContent: "center", background: antToken.colorBgLayout }}>
                <span />
            </div>
        );
    }

    return (
        <ProConfigProvider dark={dark}>
            <Layout hasSider style={{ height: "100vh", overflow: "hidden", background: antToken.colorBgLayout }}>
                <Layout.Sider
                    width={adminLayoutStyle.siderWidth}
                    collapsedWidth={64}
                    collapsed={siderCollapsed}
                    trigger={null}
                    style={{ height: "100vh", overflow: "hidden", background: antToken.colorBgContainer, borderRight: `1px solid ${antToken.colorBorder}` }}
                >
                    <Flex align="center" justify={siderCollapsed ? "center" : "flex-start"} gap={8} style={{ height: adminLayoutStyle.brandHeight, padding: siderCollapsed ? 0 : "0 12px", borderBottom: `1px solid ${antToken.colorBorderSecondary}` }}>
                        <img src={BRAND_LOGO_URL} alt={BRAND_NAME} style={{ display: "inline-block", width: 22, height: 22, objectFit: "contain" }} />
                        {siderCollapsed ? null : (
                            <Typography.Text strong style={{ fontSize: 14, letterSpacing: 0 }}>
                                没烦恼创作
                            </Typography.Text>
                        )}
                    </Flex>
                    <div className="hover-scrollbar" style={{ height: `calc(100vh - ${adminLayoutStyle.brandHeight}px)`, overflow: "auto" }}>
                        <Menu
                            mode="inline"
                            inlineCollapsed={siderCollapsed}
                            className="admin-sider-menu"
                            selectedKeys={activeKey ? [activeKey] : []}
                            openKeys={siderCollapsed ? undefined : menuOpenKeys}
                            onOpenChange={setMenuOpenKeys}
                            style={{ ...adminLayoutStyle.menu, padding: siderCollapsed ? "8px 0 88px" : adminLayoutStyle.menu.padding }}
                            items={visibleMenuGroups.map((group) => ({
                                key: group.key,
                                icon: group.icon,
                                label: group.label,
                                children: group.children.map((item) => ({
                                    key: item.key,
                                    icon: item.icon,
                                    label: (
                                        <Link to={item.key} style={{ color: "inherit" }}>
                                            {item.label}
                                        </Link>
                                    ),
                                    style: adminLayoutStyle.menuItem,
                                })),
                            }))}
                        />
                    </div>
                    <Flex vertical={siderCollapsed} align="center" gap={6} style={{ position: "absolute", bottom: 0, insetInline: 0, padding: 8, borderTop: `1px solid ${antToken.colorBorder}`, background: antToken.colorBgContainer }}>
                        <Tooltip title={siderCollapsed ? "前往画布" : undefined}>
                            <Button
                                block={!siderCollapsed}
                                icon={<Home size={14} />}
                                href="/canvas"
                                target="_blank"
                                rel="noreferrer"
                                aria-label="前往画布"
                                style={siderCollapsed ? { width: 32, height: 32 } : { flex: 1, height: 32 }}
                            >
                                {siderCollapsed ? null : "前往画布"}
                            </Button>
                        </Tooltip>
                        <Tooltip title={siderCollapsed ? "展开导航" : "折叠导航"}>
                            <Button
                                icon={siderCollapsed ? <PanelLeftOpen size={14} /> : <PanelLeftClose size={14} />}
                                aria-label={siderCollapsed ? "展开导航" : "折叠导航"}
                                onClick={() => {
                                    const next = !siderCollapsed;
                                    setSiderCollapsed(next);
                                    writeAdminSiderCollapsed(next);
                                }}
                                style={{ width: 32, height: 32, flex: "none" }}
                            />
                        </Tooltip>
                    </Flex>
                </Layout.Sider>
                <Layout style={{ background: antToken.colorBgLayout }}>
                    <Layout.Header
                        style={{ display: "flex", alignItems: "center", justifyContent: "space-between", height: adminLayoutStyle.headerHeight, padding: "0 16px", background: antToken.colorBgContainer, borderBottom: `1px solid ${antToken.colorBorder}` }}
                    >
                        <Typography.Title level={5} style={{ margin: 0 }}>
                            {pageTitle}
                        </Typography.Title>
                        <Flex align="center" gap={8}>
                            {featuresError ? (
                                <Tooltip title={`${featuresError}；已保留全部管理入口，请到「功能开放」重新读取。`}>
                                    <Typography.Text type="warning" role="alert" style={{ fontSize: 12 }}>
                                        功能开关读取失败
                                    </Typography.Text>
                                </Tooltip>
                            ) : null}
                            <UserStatusActions />
                        </Flex>
                    </Layout.Header>
                    <Layout.Content className="admin-scroll-main hover-scrollbar" style={{ minHeight: 0, overflow: "auto" }}>
                        <Outlet />
                    </Layout.Content>
                </Layout>
                <AccountCenterModal />
            </Layout>
        </ProConfigProvider>
    );
}
