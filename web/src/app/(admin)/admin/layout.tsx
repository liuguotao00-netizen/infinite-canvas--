"use client";

import {
    ApiOutlined,
    AppstoreOutlined,
    AuditOutlined,
    CloudServerOutlined,
    CloudSyncOutlined,
    ClusterOutlined,
    DashboardOutlined,
    DatabaseOutlined,
    HddOutlined,
    FileSearchOutlined,
    FileTextOutlined,
    GlobalOutlined,
    HomeOutlined,
    KeyOutlined,
    LogoutOutlined,
    MessageOutlined,
    PictureOutlined,
    SettingOutlined,
    SafetyOutlined,
    ShoppingOutlined,
    TeamOutlined,
    ThunderboltOutlined,
    ToolOutlined,
    TransactionOutlined,
    UserOutlined,
    PartitionOutlined,
    UnorderedListOutlined,
} from "@ant-design/icons";
import { Button, Flex, Layout, Menu, Typography, theme } from "antd";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import type { ReactNode } from "react";
import { useEffect, useMemo, useState } from "react";

import { AccountCenterModal } from "@/components/layout/account-center-modal";
import { UserStatusActions } from "@/components/layout/user-status-actions";
import { BRAND_LOGO_URL, BRAND_NAME } from "@/constant/brand";
import { adminLayoutStyle } from "@/lib/app-theme";
import { useUserStore } from "@/stores/use-user-store";

// 分组对齐计划六域 + Yingce「用户与运营 / 模型与渠道 / 系统设置」口径；标题用语避免实现黑话。
const adminMenuGroups = [
    {
        key: "user-ops",
        label: "用户与运营",
        icon: <UserOutlined />,
        children: [
            { key: "/admin/users", label: "用户管理", icon: <UserOutlined />, title: "用户管理" },
            { key: "/admin/user-groups", label: "用户分组", icon: <TeamOutlined />, title: "用户分组" },
            { key: "/admin/user-storage", label: "用户存储", icon: <CloudServerOutlined />, title: "用户存储" },
            { key: "/admin/storage-resources", label: "存储资源", icon: <HddOutlined />, title: "存储资源" },
            { key: "/admin/billing", label: "充值与订单", icon: <ShoppingOutlined />, title: "充值与订单" },
            { key: "/admin/redeem-codes", label: "兑换码", icon: <KeyOutlined />, title: "兑换码" },
            { key: "/admin/credit-logs", label: "算力流水", icon: <TransactionOutlined />, title: "算力流水" },
            { key: "/admin/sms-logs", label: "短信记录", icon: <MessageOutlined />, title: "短信记录" },
            { key: "/admin/security-logs", label: "登录日志", icon: <SafetyOutlined />, title: "登录日志" },
            { key: "/admin/audit-events", label: "审计日志", icon: <FileSearchOutlined />, title: "审计日志" },
        ],
    },
    {
        key: "model-channel",
        label: "模型与渠道",
        icon: <ClusterOutlined />,
        children: [
            { key: "/admin/channels", label: "渠道管理", icon: <ApiOutlined />, title: "渠道管理" },
            { key: "/admin/open-models", label: "模型开放", icon: <UnorderedListOutlined />, title: "模型开放" },
            { key: "/admin/credit-policy", label: "算力设置", icon: <ThunderboltOutlined />, title: "算力设置" },
            { key: "/admin/ai-logs", label: "请求明细", icon: <AuditOutlined />, title: "请求明细" },
        ],
    },
    {
        key: "creative",
        label: "创作与扩展",
        icon: <AppstoreOutlined />,
        children: [
            { key: "/admin/prompts", label: "提示词模板", icon: <FileTextOutlined />, title: "提示词模板" },
            { key: "/admin/skills", label: "技能管理", icon: <ToolOutlined />, title: "技能管理" },
            { key: "/admin/workflows", label: "工作流管理", icon: <PartitionOutlined />, title: "工作流管理" },
            { key: "/admin/assets", label: "素材库", icon: <PictureOutlined />, title: "素材库" },
        ],
    },
    {
        key: "system",
        label: "系统设置",
        icon: <SettingOutlined />,
        children: [
            { key: "/admin/public", label: "站点及外观", icon: <GlobalOutlined />, title: "站点及外观" },
            { key: "/admin/storage-settings", label: "存储服务", icon: <DatabaseOutlined />, title: "存储服务" },
            { key: "/admin/runtime-policy", label: "运行时配额", icon: <DashboardOutlined />, title: "运行时配额" },
            { key: "/admin/offload-jobs", label: "补传队列", icon: <CloudSyncOutlined />, title: "补传队列" },
            { key: "/admin/settings", label: "登录与支付", icon: <SettingOutlined />, title: "登录与支付" },
        ],
    },
];

const adminNavItems = adminMenuGroups.flatMap((group) => group.children);

function matchAdminNavItem(pathname: string) {
    return adminNavItems.filter((item) => pathname === item.key || pathname.startsWith(`${item.key}/`)).sort((a, b) => b.key.length - a.key.length)[0];
}

export default function AdminLayout({ children }: { children: ReactNode }) {
    const { token: antToken } = theme.useToken();
    const router = useRouter();
    const pathname = usePathname();
    const token = useUserStore((state) => state.token);
    const user = useUserStore((state) => state.user);
    const isReady = useUserStore((state) => state.isReady);
    const logout = useUserStore((state) => state.clearSession);
    const activeNavItem = useMemo(() => matchAdminNavItem(pathname), [pathname]);
    const activeKey = activeNavItem?.key || "";
    const pageTitle = activeNavItem?.title || "管理后台";
    const routeOpenKeys = useMemo(() => {
        const group = adminMenuGroups.find((entry) => entry.children.some((item) => pathname === item.key || pathname.startsWith(`${item.key}/`)));
        return group ? [group.key] : ["user-ops"];
    }, [pathname]);
    const [menuOpenKeys, setMenuOpenKeys] = useState<string[]>(routeOpenKeys);
    useEffect(() => {
        setMenuOpenKeys(routeOpenKeys);
    }, [routeOpenKeys]);

    useEffect(() => {
        if (!isReady) return;
        if (!token) {
            router.replace("/login?redirect=/admin");
            return;
        }
        if (user?.role !== "admin") {
            router.replace("/");
        }
    }, [isReady, router, token, user?.role]);

    if (!isReady || !token || user?.role !== "admin") {
        return (
            <div style={{ display: "flex", minHeight: "100vh", alignItems: "center", justifyContent: "center", background: antToken.colorBgLayout }}>
                <span />
            </div>
        );
    }

    return (
        <Layout hasSider style={{ height: "100vh", overflow: "hidden", background: antToken.colorBgLayout }}>
            <Layout.Sider width={adminLayoutStyle.siderWidth} style={{ height: "100vh", overflow: "hidden", background: antToken.colorBgContainer, borderRight: `1px solid ${antToken.colorBorder}` }}>
                <Flex align="center" gap={12} style={{ height: adminLayoutStyle.brandHeight, padding: "0 20px", borderBottom: `1px solid ${antToken.colorBorderSecondary}` }}>
                    <img src={BRAND_LOGO_URL} alt={BRAND_NAME} style={{ display: "inline-block", width: 30, height: 30, objectFit: "contain" }} />
                    <Typography.Text strong style={{ fontSize: 18, letterSpacing: 0 }}>
                        没烦恼创作
                    </Typography.Text>
                </Flex>
                <Menu
                    mode="inline"
                    selectedKeys={activeKey ? [activeKey] : []}
                    openKeys={menuOpenKeys}
                    onOpenChange={setMenuOpenKeys}
                    style={adminLayoutStyle.menu}
                    items={adminMenuGroups.map((group) => ({
                        key: group.key,
                        icon: group.icon,
                        label: group.label,
                        children: group.children.map((item) => ({
                            key: item.key,
                            icon: item.icon,
                            label: (
                                <Link href={item.key} style={{ color: "inherit" }}>
                                    {item.label}
                                </Link>
                            ),
                            style: adminLayoutStyle.menuItem,
                        })),
                    }))}
                />
                <Flex vertical gap={8} style={{ position: "absolute", bottom: 0, insetInline: 0, padding: 12, borderTop: `1px solid ${antToken.colorBorder}`, background: antToken.colorBgContainer }}>
                    <Button block icon={<HomeOutlined />} href="/canvas" target="_blank" rel="noreferrer">
                        前往画布
                    </Button>
                    <Button block icon={<LogoutOutlined />} onClick={logout}>
                        退出登录
                    </Button>
                </Flex>
            </Layout.Sider>
            <Layout style={{ background: antToken.colorBgLayout }}>
                <Layout.Header
                    style={{ display: "flex", alignItems: "center", justifyContent: "space-between", height: adminLayoutStyle.headerHeight, padding: "0 24px", background: antToken.colorBgContainer, borderBottom: `1px solid ${antToken.colorBorder}` }}
                >
                    <Typography.Title level={5} style={{ margin: 0 }}>
                        {pageTitle}
                    </Typography.Title>
                    <Flex align="center" gap={4}>
                        <UserStatusActions />
                    </Flex>
                </Layout.Header>
                <Layout.Content style={{ minHeight: 0, overflow: "auto" }}>{children}</Layout.Content>
            </Layout>
            <AccountCenterModal />
        </Layout>
    );
}
