"use client";

import { ApiOutlined, AppstoreOutlined, AuditOutlined, CloudServerOutlined, ClusterOutlined, DatabaseOutlined, FileTextOutlined, GiftOutlined, GlobalOutlined, HomeOutlined, LogoutOutlined, MessageOutlined, PictureOutlined, SettingOutlined, SafetyOutlined, ShoppingOutlined, ThunderboltOutlined, ToolOutlined, TransactionOutlined, UserOutlined, PartitionOutlined, UnorderedListOutlined } from "@ant-design/icons";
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

const adminMenuGroups = [
    {
        key: "user-mgmt",
        label: "用户管理",
        icon: <UserOutlined />,
        children: [
            { key: "/admin/users", label: "用户列表", icon: <UserOutlined />, title: "用户管理" },
            { key: "/admin/user-storage", label: "用户存储", icon: <CloudServerOutlined />, title: "用户存储" },
            { key: "/admin/sms-logs", label: "短信记录", icon: <MessageOutlined />, title: "短信记录" },
            { key: "/admin/security-logs", label: "安全日志", icon: <SafetyOutlined />, title: "安全日志" },
        ],
    },
    {
        key: "package-mgmt",
        label: "套餐管理",
        icon: <GiftOutlined />,
        children: [
            { key: "/admin/credit-packages", label: "算力套餐", icon: <GiftOutlined />, title: "算力套餐" },
            { key: "/admin/payment-orders", label: "充值订单", icon: <ShoppingOutlined />, title: "充值订单" },
            { key: "/admin/credit-logs", label: "算力点日志", icon: <TransactionOutlined />, title: "算力点日志" },
        ],
    },
    {
        key: "ai-assets",
        label: "AI 资产管理",
        icon: <AppstoreOutlined />,
        children: [
            { key: "/admin/ai-logs", label: "AI 日志", icon: <AuditOutlined />, title: "AI 日志" },
            { key: "/admin/prompts", label: "提示词管理", icon: <FileTextOutlined />, title: "提示词管理" },
            { key: "/admin/skills", label: "Skill 管理", icon: <ToolOutlined />, title: "Skill 管理" },
            { key: "/admin/workflows", label: "工作流管理", icon: <PartitionOutlined />, title: "工作流管理" },
            { key: "/admin/assets", label: "素材库", icon: <PictureOutlined />, title: "素材库管理" },
        ],
    },
    {
        key: "model-channel",
        label: "模型与渠道",
        icon: <ClusterOutlined />,
        children: [
            { key: "/admin/channels", label: "渠道设置", icon: <ApiOutlined />, title: "渠道设置" },
            { key: "/admin/open-models", label: "模型开放", icon: <UnorderedListOutlined />, title: "模型开放" },
            { key: "/admin/model-config", label: "算力点配置", icon: <ThunderboltOutlined />, title: "算力点配置" },
        ],
    },
    {
        key: "system",
        label: "系统配置",
        icon: <SettingOutlined />,
        children: [
            { key: "/admin/public", label: "公开配置", icon: <GlobalOutlined />, title: "公开配置" },
            { key: "/admin/storage-settings", label: "存储设置", icon: <DatabaseOutlined />, title: "存储设置" },
            { key: "/admin/settings", label: "系统设置", icon: <SettingOutlined />, title: "系统设置" },
        ],
    },
];

const adminNavItems = adminMenuGroups.flatMap((group) => group.children);

function matchAdminNavItem(pathname: string) {
    return adminNavItems
        .filter((item) => pathname === item.key || pathname.startsWith(`${item.key}/`))
        .sort((a, b) => b.key.length - a.key.length)[0];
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
        return group ? [group.key] : ["user-mgmt"];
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
