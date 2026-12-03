"use client";

import { AuditOutlined, CloudOutlined, FileTextOutlined, GiftOutlined, GlobalOutlined, HomeOutlined, LogoutOutlined, MessageOutlined, PictureOutlined, SettingOutlined, SafetyOutlined, ShoppingOutlined, ToolOutlined, TransactionOutlined, UserOutlined } from "@ant-design/icons";
import { Button, Flex, Layout, Menu, Typography, theme } from "antd";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import type { ReactNode } from "react";
import { useEffect } from "react";

import { UserStatusActions } from "@/components/layout/user-status-actions";
import { BRAND_LOGO_URL, BRAND_NAME } from "@/constant/brand";
import { adminLayoutStyle } from "@/lib/app-theme";
import { useUserStore } from "@/stores/use-user-store";

const adminMenus = [
    { key: "/admin/users", icon: <UserOutlined />, label: "用户管理" },
    { key: "/admin/credit-logs", icon: <TransactionOutlined />, label: "算力点日志" },
    { key: "/admin/credit-packages", icon: <GiftOutlined />, label: "算力套餐" },
    { key: "/admin/payment-orders", icon: <ShoppingOutlined />, label: "充值订单" },
    { key: "/admin/ai-logs", icon: <AuditOutlined />, label: "AI 日志" },
    { key: "/admin/sms-logs", icon: <MessageOutlined />, label: "短信记录" },
    { key: "/admin/security-logs", icon: <SafetyOutlined />, label: "安全日志" },
    { key: "/admin/prompts", icon: <FileTextOutlined />, label: "提示词管理" },
    { key: "/admin/skills", icon: <ToolOutlined />, label: "Skill 管理" },
    { key: "/admin/assets", icon: <PictureOutlined />, label: "素材库" },
    { key: "/admin/public", icon: <CloudOutlined />, label: "公开配置" },
    { key: "/admin/site", icon: <GlobalOutlined />, label: "站点展示" },
    { key: "/admin/settings", icon: <SettingOutlined />, label: "系统设置" },
];

export default function AdminLayout({ children }: { children: ReactNode }) {
    const { token: antToken } = theme.useToken();
    const router = useRouter();
    const pathname = usePathname();
    const token = useUserStore((state) => state.token);
    const user = useUserStore((state) => state.user);
    const isReady = useUserStore((state) => state.isReady);
    const logout = useUserStore((state) => state.clearSession);
    const activeKey = pathname.startsWith("/admin/settings")
        ? "/admin/settings"
        : pathname.startsWith("/admin/public")
          ? "/admin/public"
          : pathname.startsWith("/admin/site")
            ? "/admin/site"
            : pathname.startsWith("/admin/assets")
              ? "/admin/assets"
              : pathname.startsWith("/admin/skills")
                ? "/admin/skills"
                : pathname.startsWith("/admin/prompts")
                  ? "/admin/prompts"
                  : pathname.startsWith("/admin/sms-logs")
                    ? "/admin/sms-logs"
                    : pathname.startsWith("/admin/security-logs")
                      ? "/admin/security-logs"
                      : pathname.startsWith("/admin/ai-logs")
                        ? "/admin/ai-logs"
                        : pathname.startsWith("/admin/credit-logs")
                          ? "/admin/credit-logs"
                          : pathname.startsWith("/admin/credit-packages")
                            ? "/admin/credit-packages"
                            : pathname.startsWith("/admin/payment-orders")
                              ? "/admin/payment-orders"
                              : pathname.startsWith("/admin/users")
                            ? "/admin/users"
                            : "";
    const pageTitle = pathname.startsWith("/admin/settings")
        ? "系统设置"
        : pathname.startsWith("/admin/public")
          ? "公开配置"
          : pathname.startsWith("/admin/site")
            ? "站点展示"
            : pathname.startsWith("/admin/assets")
              ? "素材库管理"
              : pathname.startsWith("/admin/skills")
                ? "Skill 管理"
                : pathname.startsWith("/admin/prompts")
                  ? "提示词管理"
                  : pathname.startsWith("/admin/sms-logs")
                    ? "短信记录"
                    : pathname.startsWith("/admin/security-logs")
                      ? "安全日志"
                      : pathname.startsWith("/admin/ai-logs")
                        ? "AI 日志"
                        : pathname.startsWith("/admin/credit-logs")
                          ? "算力点日志"
                          : pathname.startsWith("/admin/credit-packages")
                            ? "算力套餐"
                            : pathname.startsWith("/admin/payment-orders")
                              ? "充值订单"
                              : "用户管理";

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
                    selectedKeys={[activeKey]}
                    style={adminLayoutStyle.menu}
                    items={adminMenus.map((item) => ({
                        ...item,
                        label: (
                            <Link href={item.key} style={{ color: "inherit" }}>
                                {item.label}
                            </Link>
                        ),
                        style: adminLayoutStyle.menuItem,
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
                        <UserStatusActions showConfig={false} />
                    </Flex>
                </Layout.Header>
                <Layout.Content style={{ minHeight: 0, overflow: "auto" }}>{children}</Layout.Content>
            </Layout>
        </Layout>
    );
}
