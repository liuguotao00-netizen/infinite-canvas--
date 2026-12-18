import { lazy, Suspense, type ComponentType, type ReactNode } from "react";
import { Navigate, createBrowserRouter, useSearchParams } from "react-router";

import { RootLayout } from "@/root-layout";

const UserLayout = lazy(() => import("@/app/(user)/layout"));
const AdminLayout = lazy(() => import("@/app/(admin)/admin/layout"));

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
const AssetLibraryPage = lazy(() => import("@/app/(user)/asset-library/page"));
const RechargePage = lazy(() => import("@/app/(user)/recharge/page"));
const AccountSecurityPage = lazy(() => import("@/app/(user)/account/security/page"));
const AccountBillingPage = lazy(() => import("@/app/(user)/account/billing/page"));

const AdminHomePage = lazy(() => import("@/app/(admin)/admin/page"));
const AdminLogsPage = lazy(() => import("@/app/(admin)/admin/logs/page"));
const AdminSecurityLogsPage = lazy(() => import("@/app/(admin)/admin/security-logs/page"));
const AdminUsersPage = lazy(() => import("@/app/(admin)/admin/users/page"));
const AdminUserGroupsPage = lazy(() => import("@/app/(admin)/admin/user-groups/page"));
const AdminAnnouncementsPage = lazy(() => import("@/app/(admin)/admin/announcements/page"));
const AdminHomeBannersPage = lazy(() => import("@/app/(admin)/admin/home-banners/page"));
const AdminCreditOperationsPage = lazy(() => import("@/app/(admin)/admin/credit-operations/page"));
const AdminPaymentsPage = lazy(() => import("@/app/(admin)/admin/payments/page"));
const AdminRedeemCodesPage = lazy(() => import("@/app/(admin)/admin/redeem-codes/page"));
const AdminCreditLogsPage = lazy(() => import("@/app/(admin)/admin/credit-logs/page"));
const AdminStorageSettingsPage = lazy(() => import("@/app/(admin)/admin/storage-settings/page"));
const AdminUserStoragePage = lazy(() => import("@/app/(admin)/admin/user-storage/page"));
const AdminStorageResourcesPage = lazy(() => import("@/app/(admin)/admin/storage-resources/page"));
const AdminRuntimePolicyPage = lazy(() => import("@/app/(admin)/admin/runtime-policy/page"));
const AdminOffloadJobsPage = lazy(() => import("@/app/(admin)/admin/offload-jobs/page"));
const AdminChannelsPage = lazy(() => import("@/app/(admin)/admin/channels/page"));
const AdminModelsPage = lazy(() => import("@/app/(admin)/admin/models/page"));
const AdminLogicalModelsPage = lazy(() => import("@/app/(admin)/admin/logical-models/page"));
const AdminPluginsPage = lazy(() => import("@/app/(admin)/admin/plugins/page"));
const AdminRequestProtocolsPage = lazy(() => import("@/app/(admin)/admin/request-protocols/page"));
const AdminPublicPage = lazy(() => import("@/app/(admin)/admin/public/page"));
const AdminPromptsPage = lazy(() => import("@/app/(admin)/admin/prompts/page"));
const AdminSkillsPage = lazy(() => import("@/app/(admin)/admin/skills/page"));
const AdminWorkflowsPage = lazy(() => import("@/app/(admin)/admin/workflows/page"));
const AdminAssetsPage = lazy(() => import("@/app/(admin)/admin/assets/page"));
const AdminSettingsPage = lazy(() => import("@/app/(admin)/admin/settings/page"));
const AdminFeaturesPage = lazy(() => import("@/app/(admin)/admin/features/page"));
const AdminAuditEventsPage = lazy(() => import("@/app/(admin)/admin/audit-events/page"));

const NotFoundPage = lazy(() => import("@/app/not-found"));

function lazyPage(Page: ComponentType) {
    return (
        <Suspense fallback={null}>
            <Page />
        </Suspense>
    );
}

function layoutElement(Layout: ComponentType<{ children?: ReactNode }>) {
    return (
        <Suspense fallback={null}>
            <Layout />
        </Suspense>
    );
}

const billingTabMap: Record<string, string> = {
    settings: "providers",
    plugins: "providers",
    providers: "providers",
    credits: "credits",
    storage: "storage",
    membership: "membership",
    orders: "orders",
    reconciliation: "reconciliation",
};

function AdminBillingRedirect() {
    const [params] = useSearchParams();
    const raw = params.get("tab") || "";
    const tab = billingTabMap[raw] || "providers";
    return <Navigate to={`/admin/payments?tab=${tab}`} replace />;
}

export const router = createBrowserRouter([
    {
        element: <RootLayout />,
        children: [
            { path: "share/canvas/:token", element: lazyPage(SharedCanvasPage) },
            {
                element: layoutElement(UserLayout),
                children: [
                    { index: true, element: lazyPage(HomePage) },
                    { path: "login", element: lazyPage(LoginPage) },
                    { path: "canvas", element: lazyPage(CanvasListPage) },
                    { path: "canvas/:id", element: lazyPage(CanvasDetailPage) },
                    { path: "teams/:teamId/canvas", element: lazyPage(CanvasListPage) },
                    { path: "teams/:teamId/canvas/:id", element: lazyPage(CanvasDetailPage) },
                    { path: "image", element: lazyPage(ImagePage) },
                    { path: "video", element: lazyPage(VideoPage) },
                    { path: "inspiration", element: lazyPage(InspirationPage) },
                    { path: "plugins", element: lazyPage(PluginsPage) },
                    { path: "assets", element: lazyPage(AssetsPage) },
                    { path: "asset-library", element: lazyPage(AssetLibraryPage) },
                    { path: "recharge", element: lazyPage(RechargePage) },
                    { path: "account/security", element: lazyPage(AccountSecurityPage) },
                    { path: "account/billing", element: lazyPage(AccountBillingPage) },
                ],
            },
            {
                path: "admin",
                element: layoutElement(AdminLayout),
                children: [
                    { index: true, element: lazyPage(AdminHomePage) },
                    { path: "logs", element: lazyPage(AdminLogsPage) },
                    { path: "security-logs", element: lazyPage(AdminSecurityLogsPage) },
                    { path: "users", element: lazyPage(AdminUsersPage) },
                    { path: "user-groups", element: lazyPage(AdminUserGroupsPage) },
                    { path: "announcements", element: lazyPage(AdminAnnouncementsPage) },
                    { path: "home-banners", element: lazyPage(AdminHomeBannersPage) },
                    { path: "credit-operations", element: lazyPage(AdminCreditOperationsPage) },
                    { path: "payments", element: lazyPage(AdminPaymentsPage) },
                    { path: "redeem-codes", element: lazyPage(AdminRedeemCodesPage) },
                    { path: "credit-logs", element: lazyPage(AdminCreditLogsPage) },
                    { path: "storage-settings", element: lazyPage(AdminStorageSettingsPage) },
                    { path: "user-storage", element: lazyPage(AdminUserStoragePage) },
                    { path: "storage-resources", element: lazyPage(AdminStorageResourcesPage) },
                    { path: "runtime-policy", element: lazyPage(AdminRuntimePolicyPage) },
                    { path: "offload-jobs", element: lazyPage(AdminOffloadJobsPage) },
                    { path: "channels", element: lazyPage(AdminChannelsPage) },
                    { path: "models", element: lazyPage(AdminModelsPage) },
                    { path: "logical-models", element: lazyPage(AdminLogicalModelsPage) },
                    { path: "plugins", element: lazyPage(AdminPluginsPage) },
                    { path: "request-protocols", element: lazyPage(AdminRequestProtocolsPage) },
                    { path: "public", element: lazyPage(AdminPublicPage) },
                    { path: "prompts", element: lazyPage(AdminPromptsPage) },
                    { path: "skills", element: lazyPage(AdminSkillsPage) },
                    { path: "workflows", element: lazyPage(AdminWorkflowsPage) },
                    { path: "assets", element: lazyPage(AdminAssetsPage) },
                    { path: "settings", element: lazyPage(AdminSettingsPage) },
                    { path: "features", element: lazyPage(AdminFeaturesPage) },
                    { path: "audit-events", element: lazyPage(AdminAuditEventsPage) },
                    { path: "site", element: <Navigate to="/admin/public" replace /> },
                    { path: "storage-packages", element: <Navigate to="/admin/payments?tab=storage" replace /> },
                    { path: "payment-orders", element: <Navigate to="/admin/payments?tab=orders" replace /> },
                    { path: "membership", element: <Navigate to="/admin/payments?tab=membership" replace /> },
                    { path: "credit-packages", element: <Navigate to="/admin/payments?tab=credits" replace /> },
                    { path: "billing", element: <AdminBillingRedirect /> },
                ],
            },
            { path: "*", element: lazyPage(NotFoundPage) },
        ],
    },
]);
