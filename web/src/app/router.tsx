import { lazy, Suspense, type ComponentType, type ReactNode } from "react";
import { createBrowserRouter, Navigate } from "react-router";

import {
    AdminAgentMemoryPage,
    AdminAgentSkillsPage,
    AdminAgentToolsPage,
    AdminAnnouncementsPage,
    AdminAssetsPage,
    AdminAuditEventsPage,
    AdminChannelsPage,
    AdminCreditOperationsPage,
    AdminFeaturesPage,
    AdminGatewayPolicyPage,
    AdminHomeBannersPage,
    AdminHomePage,
    AdminKnowledgePage,
    AdminLayout,
    AdminLogicalModelsPage,
    AdminLogsPage,
    AdminModelDetailPage,
    AdminModelPerformancePage,
    AdminModelsPage,
    AdminOffloadJobsPage,
    AdminPaymentsPage,
    AdminPluginsPage,
    AdminPoseLibraryPage,
    AdminPromptsPage,
    AdminPublicPage,
    AdminRedeemCodesPage,
    AdminRequestProtocolsPage,
    AdminRuntimePolicyPage,
    AdminSecurityLogsPage,
    AdminSettingsPage,
    AdminStorageResourcesPage,
    AdminStorageSettingsPage,
    AdminUserGroupsPage,
    AdminUsersPage,
    AdminUserStoragePage,
    AdminWorkflowsPage,
} from "@/features/admin/pages";
import { BridgeAuthorizePage, BridgePage } from "@/features/bridge/pages";
import { RootLayout, RouteErrorPage } from "@/features/layout";
import UserLayout from "@/app/(user)/layout";
import { RouteFallback } from "./route-fallback";

const HomePage = lazy(() => import("@/app/(user)/page"));
const LoginPage = lazy(() => import("@/app/(user)/login/page"));
const CanvasListPage = lazy(() => import("@/app/(user)/canvas/page"));
const CanvasDetailPage = lazy(() => import("@/app/(user)/canvas/[id]/page"));
const SharedCanvasPage = lazy(() => import("@/app/(user)/share/canvas/[token]/page"));
const ImagePage = lazy(() => import("@/app/(user)/image/page"));
const VideoPage = lazy(() => import("@/app/(user)/video/page"));
const InspirationPage = lazy(() => import("@/app/(user)/inspiration/page"));
const PluginsPage = lazy(() => import("@/app/(user)/plugins/page"));
const AssetsPage = lazy(() => import("@/app/(user)/assets/page"));
const RechargePage = lazy(() => import("@/app/(user)/recharge/page"));
const AccountLayout = lazy(() => import("@/features/account").then((mod) => ({ default: mod.AccountLayout })));
const AccountSecurityPage = lazy(() => import("@/features/account").then((mod) => ({ default: mod.SecurityView })));
const AccountBillingPage = lazy(() => import("@/features/account").then((mod) => ({ default: mod.BillingView })));
const AccountPreferencesPage = lazy(() => import("@/features/account").then((mod) => ({ default: mod.AppPreferencesPanel })));
const AccountMemoryPage = lazy(() => import("@/features/account").then((mod) => ({ default: mod.AccountMemoryView })));
const AccountVersionPage = lazy(() => import("@/features/layout").then((mod) => ({ default: mod.VersionReleaseContent })));

const NotFoundPage = lazy(() => import("@/app/not-found"));

function lazyPage(Page: ComponentType) {
    return (
        <Suspense fallback={<RouteFallback />}>
            <Page />
        </Suspense>
    );
}

function layoutElement(Layout: ComponentType<{ children?: ReactNode }>) {
    return (
        <Suspense fallback={<RouteFallback />}>
            <Layout />
        </Suspense>
    );
}

export const router = createBrowserRouter([
    {
        element: <RootLayout />,
        errorElement: <RouteErrorPage />,
        children: [
            { path: "share/canvas/:token", element: lazyPage(SharedCanvasPage) },
            {
                element: <UserLayout />,
                children: [
                    { index: true, element: lazyPage(HomePage) },
                    { path: "login", element: lazyPage(LoginPage) },
                    { path: "canvas", element: lazyPage(CanvasListPage) },
                    { path: "canvas/:id", element: lazyPage(CanvasDetailPage) },
                    { path: "image", element: lazyPage(ImagePage) },
                    { path: "video", element: lazyPage(VideoPage) },
                    { path: "inspiration", element: lazyPage(InspirationPage) },
                    { path: "plugins", element: lazyPage(PluginsPage) },
                    { path: "bridge", element: lazyPage(BridgePage) },
                    { path: "bridge/authorize", element: lazyPage(BridgeAuthorizePage) },
                    { path: "assets", element: lazyPage(AssetsPage) },
                    { path: "asset-library", element: <Navigate to="/inspiration" replace /> },
                    { path: "recharge", element: lazyPage(RechargePage) },
                    {
                        path: "account",
                        element: layoutElement(AccountLayout),
                        children: [
                            { index: true, element: <Navigate to="/account/security" replace /> },
                            { path: "security", element: lazyPage(AccountSecurityPage) },
                            { path: "billing", element: lazyPage(AccountBillingPage) },
                            { path: "preferences", element: lazyPage(AccountPreferencesPage) },
                            { path: "memory", element: lazyPage(AccountMemoryPage) },
                            { path: "external-agent", element: <Navigate to="/bridge" replace /> },
                            { path: "version", element: lazyPage(AccountVersionPage) },
                        ],
                    },
                ],
            },
            {
                path: "admin",
                element: layoutElement(AdminLayout),
                children: [
                    { index: true, element: lazyPage(AdminHomePage) },
                    { path: "model-performance", element: lazyPage(AdminModelPerformancePage) },
                    { path: "logs", element: lazyPage(AdminLogsPage) },
                    { path: "security-logs", element: lazyPage(AdminSecurityLogsPage) },
                    { path: "users", element: lazyPage(AdminUsersPage) },
                    { path: "user-groups", element: lazyPage(AdminUserGroupsPage) },
                    { path: "announcements", element: lazyPage(AdminAnnouncementsPage) },
                    { path: "home-banners", element: lazyPage(AdminHomeBannersPage) },
                    { path: "credit-operations", element: lazyPage(AdminCreditOperationsPage) },
                    { path: "payments", element: lazyPage(AdminPaymentsPage) },
                    { path: "redeem-codes", element: lazyPage(AdminRedeemCodesPage) },
                    { path: "storage-settings", element: lazyPage(AdminStorageSettingsPage) },
                    { path: "user-storage", element: lazyPage(AdminUserStoragePage) },
                    { path: "storage-resources", element: lazyPage(AdminStorageResourcesPage) },
                    { path: "runtime-policy", element: lazyPage(AdminRuntimePolicyPage) },
                    { path: "offload-jobs", element: lazyPage(AdminOffloadJobsPage) },
                    { path: "channels", element: lazyPage(AdminChannelsPage) },
                    { path: "gateway-policy", element: lazyPage(AdminGatewayPolicyPage) },
                    { path: "models", element: lazyPage(AdminModelsPage) },
                    { path: "models/new", element: lazyPage(AdminModelDetailPage) },
                    { path: "models/:id", element: lazyPage(AdminModelDetailPage) },
                    { path: "logical-models", element: lazyPage(AdminLogicalModelsPage) },
                    { path: "plugins", element: lazyPage(AdminPluginsPage) },
                    { path: "request-protocols", element: lazyPage(AdminRequestProtocolsPage) },
                    { path: "public", element: lazyPage(AdminPublicPage) },
                    { path: "prompts", element: lazyPage(AdminPromptsPage) },
                    { path: "pose-library", element: lazyPage(AdminPoseLibraryPage) },
                    {
                        path: "agent",
                        children: [
                            { index: true, element: <Navigate to="/admin/agent/tools" replace /> },
                            { path: "tools", element: lazyPage(AdminAgentToolsPage) },
                            { path: "skills", element: lazyPage(AdminAgentSkillsPage) },
                            { path: "memory", element: lazyPage(AdminAgentMemoryPage) },
                            { path: "knowledge", element: lazyPage(AdminKnowledgePage) },
                        ],
                    },
                    { path: "workflows", element: lazyPage(AdminWorkflowsPage) },
                    { path: "assets", element: lazyPage(AdminAssetsPage) },
                    { path: "settings", element: lazyPage(AdminSettingsPage) },
                    { path: "features", element: lazyPage(AdminFeaturesPage) },
                    { path: "audit-events", element: lazyPage(AdminAuditEventsPage) },
                ],
            },
            { path: "*", element: lazyPage(NotFoundPage) },
        ],
    },
]);
