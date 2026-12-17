"use client";

import {
    ApiOutlined,
    AppstoreOutlined,
    AuditOutlined,
    BarChartOutlined,
    CloudServerOutlined,
    CloudSyncOutlined,
    DashboardOutlined,
    DatabaseOutlined,
    FileSearchOutlined,
    FileTextOutlined,
    FundOutlined,
    GlobalOutlined,
    HddOutlined,
    HomeOutlined,
    KeyOutlined,
    LogoutOutlined,
    MessageOutlined,
    NotificationOutlined,
    PartitionOutlined,
    PictureOutlined,
    ClusterOutlined,
    SafetyOutlined,
    SettingOutlined,
    ShoppingOutlined,
    TeamOutlined,
    ThunderboltOutlined,
    ToolOutlined,
    TransactionOutlined,
    UserOutlined,
} from "@ant-design/icons";
import { ProConfigProvider } from "@ant-design/pro-components";
import { Button, Flex, Layout, Menu, Typography, theme } from "antd";
import { Outlet } from "react-router";
import { useEffect, useMemo, useState } from "react";

import { Link } from "react-router";
import { useLocation, useNavigate } from "react-router";

import { AccountCenterModal } from "@/components/layout/account-center-modal-lazy";
import { UserStatusActions } from "@/components/layout/user-status-actions";
import { BRAND_LOGO_URL, BRAND_NAME } from "@/constant/brand";
import { adminLayoutStyle } from "@/lib/app-theme";
import { useThemeStore } from "@/stores/use-theme-store";
import { useUserStore } from "@/stores/use-user-store";

// 分组：运营监控 / 用户与运营 / 存储管理 / 模型与渠道 / 创作与扩展 / 登录管理。
const adminMenuGroups = [
    {
        key: "ops-monitor",
        label: "运营监控",
        children: [
            { key: "/admin", label: "运行总览", icon: <BarChartOutlined />, title: "运行总览" },
            { key: "/admin/ai-logs", label: "请求明细", icon: <AuditOutlined />, title: "请求明细" },
            { key: "/admin/security-logs", label: "登录日志", icon: <SafetyOutlined />, title: "登录日志" },
            { key: "/admin/sms-logs", label: "短信记录", icon: <MessageOutlined />, title: "短信记录" },
        ],
    },
    {
        key: "user-ops",
        label: "用户与运营",
        children: [
            { key: "/admin/users", label: "用户管理", icon: <UserOutlined />, title: "用户管理" },
            { key: "/admin/user-groups", label: "用户分组", icon: <TeamOutlined />, title: "用户分组" },
            { key: "/admin/announcements", label: "常驻通知", icon: <NotificationOutlined />, title: "常驻通知" },
            { key: "/admin/home-banners", label: "首页走马灯", icon: <PictureOutlined />, title: "首页走马灯" },
            { key: "/admin/credit-operations", label: "算力运营", icon: <FundOutlined />, title: "算力运营" },
            { key: "/admin/payments", label: "支付与充值", icon: <ShoppingOutlined />, title: "支付与充值" },
            { key: "/admin/redeem-codes", label: "兑换码", icon: <KeyOutlined />, title: "兑换码" },
            { key: "/admin/credit-logs", label: "算力流水", icon: <TransactionOutlined />, title: "算力流水" },
        ],
    },
    {
        key: "storage",
        label: "存储管理",
        children: [
            { key: "/admin/storage-settings", label: "存储服务", icon: <DatabaseOutlined />, title: "存储服务" },
            { key: "/admin/user-storage", label: "用户存储", icon: <CloudServerOutlined />, title: "用户存储" },
            { key: "/admin/storage-resources", label: "存储资源", icon: <HddOutlined />, title: "存储资源" },
            { key: "/admin/runtime-policy", label: "运行时配额", icon: <DashboardOutlined />, title: "运行时配额" },
            { key: "/admin/offload-jobs", label: "补传队列", icon: <CloudSyncOutlined />, title: "补传队列" },
        ],
    },
    {
        key: "model-channel",
        label: "模型与渠道",
        children: [
            { key: "/admin/channels", label: "渠道管理", icon: <ApiOutlined />, title: "渠道管理" },
            { key: "/admin/models", label: "模型管理", icon: <ThunderboltOutlined />, title: "模型管理" },
            { key: "/admin/logical-models", label: "前台模型", icon: <PartitionOutlined />, title: "前台模型" },
            { key: "/admin/plugins", label: "插件管理", icon: <ClusterOutlined />, title: "插件管理" },
            { key: "/admin/request-protocols", label: "请求协议", icon: <ApiOutlined />, title: "请求协议" },
        ],
    },
    {
        key: "creative",
        label: "创作与扩展",
        children: [
            { key: "/admin/public", label: "公开配置", icon: <GlobalOutlined />, title: "公开配置" },
            { key: "/admin/prompts", label: "提示词模板", icon: <FileTextOutlined />, title: "提示词模板" },
            { key: "/admin/skills", label: "技能管理", icon: <ToolOutlined />, title: "技能管理" },
            { key: "/admin/workflows", label: "工作流管理", icon: <PartitionOutlined />, title: "工作流管理" },
            { key: "/admin/assets", label: "素材库", icon: <AppstoreOutlined />, title: "素材库" },
        ],
    },
    {
        key: "system",
        label: "登录管理",
        children: [
            { key: "/admin/settings", label: "登录与注册", icon: <SettingOutlined />, title: "登录与注册" },
            { key: "/admin/features", label: "功能开放", icon: <SafetyOutlined />, title: "功能开放" },
            { key: "/admin/audit-events", label: "审计日志", icon: <FileSearchOutlined />, title: "审计日志" },
        ],
    },
];

const adminNavItems = adminMenuGroups.flatMap((group) => group.children);

function matchAdminNavItem(pathname: string) {
    return adminNavItems.filter((item) => pathname === item.key || pathname.startsWith(`${item.key}/`)).sort((a, b) => b.key.length - a.key.length)[0];
}

export default function AdminLayout() {
    const { token: antToken } = theme.useToken();
    const navigate = useNavigate();
    const pathname = useLocation().pathname;
    const dark = useThemeStore((state) => state.theme) === "dark";
    const token = useUserStore((state) => state.token);
    const user = useUserStore((state) => state.user);
    const isReady = useUserStore((state) => state.isReady);
    const logout = useUserStore((state) => state.clearSession);
    const activeNavItem = useMemo(() => matchAdminNavItem(pathname), [pathname]);
    const activeKey = activeNavItem?.key || "";
    const pageTitle = activeNavItem?.title || "管理后台";
    // 按最长匹配的二级路由反查分组；避免 /admin 的 startsWith 误吞所有 /admin/*。
    const routeOpenKeys = useMemo(() => {
        const nav = matchAdminNavItem(pathname);
        if (!nav) return ["ops-monitor"];
        const group = adminMenuGroups.find((entry) => entry.children.some((item) => item.key === nav.key));
        return group ? [group.key] : ["ops-monitor"];
    }, [pathname]);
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

    if (!isReady || !token || user?.role !== "admin") {
        return (
            <div style={{ display: "flex", minHeight: "100vh", alignItems: "center", justifyContent: "center", background: antToken.colorBgLayout }}>
                <span />
            </div>
        );
    }

    return (
        <ProConfigProvider dark={dark}>
            <Layout hasSider style={{ height: "100vh", overflow: "hidden", background: antToken.colorBgLayout }}>
                <Layout.Sider width={adminLayoutStyle.siderWidth} style={{ height: "100vh", overflow: "hidden", background: antToken.colorBgContainer, borderRight: `1px solid ${antToken.colorBorder}` }}>
                    <Flex align="center" gap={8} style={{ height: adminLayoutStyle.brandHeight, padding: "0 12px", borderBottom: `1px solid ${antToken.colorBorderSecondary}` }}>
                        <img src={BRAND_LOGO_URL} alt={BRAND_NAME} style={{ display: "inline-block", width: 22, height: 22, objectFit: "contain" }} />
                        <Typography.Text strong style={{ fontSize: 14, letterSpacing: 0 }}>
                            没烦恼创作
                        </Typography.Text>
                    </Flex>
                    <div className="hover-scrollbar" style={{ height: `calc(100vh - ${adminLayoutStyle.brandHeight}px)`, overflow: "auto" }}>
                        <Menu
                            mode="inline"
                            className="admin-sider-menu"
                            selectedKeys={activeKey ? [activeKey] : []}
                            openKeys={menuOpenKeys}
                            onOpenChange={setMenuOpenKeys}
                            style={adminLayoutStyle.menu}
                            items={adminMenuGroups.map((group) => ({
                                key: group.key,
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
                    <Flex vertical gap={6} style={{ position: "absolute", bottom: 0, insetInline: 0, padding: 8, borderTop: `1px solid ${antToken.colorBorder}`, background: antToken.colorBgContainer }}>
                        <Button size="small" block icon={<HomeOutlined />} href="/canvas" target="_blank" rel="noreferrer">
                            前往画布
                        </Button>
                        <Button size="small" block icon={<LogoutOutlined />} onClick={logout}>
                            退出登录
                        </Button>
                    </Flex>
                </Layout.Sider>
                <Layout style={{ background: antToken.colorBgLayout }}>
                    <Layout.Header
                        style={{ display: "flex", alignItems: "center", justifyContent: "space-between", height: adminLayoutStyle.headerHeight, padding: "0 16px", background: antToken.colorBgContainer, borderBottom: `1px solid ${antToken.colorBorder}` }}
                    >
                        <Typography.Title level={5} style={{ margin: 0 }}>
                            {pageTitle}
                        </Typography.Title>
                        <Flex align="center" gap={4}>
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
