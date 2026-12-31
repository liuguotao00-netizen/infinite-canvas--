import { lazy } from "react";

/**
 * 管理端路由页懒加载公共出口：供 app/router.tsx 直接按路由分包加载，
 * 替代原 web/src/app/(admin)/admin/* 下 32 个单行转发壳文件，且避免 app/ 深层穿透 workspace 内部目录。
 */
export const AdminLayout = lazy(() => import("./workspace/layout"));

export const AdminHomePage = lazy(() => import("./workspace/page"));
export const AdminModelPerformancePage = lazy(() => import("./workspace/model-performance/page"));
export const AdminLogsPage = lazy(() => import("./workspace/logs/page"));
export const AdminSecurityLogsPage = lazy(() => import("./workspace/security-logs/page"));
export const AdminUsersPage = lazy(() => import("./workspace/users/page"));
export const AdminUserGroupsPage = lazy(() => import("./workspace/user-groups/page"));
export const AdminAnnouncementsPage = lazy(() => import("./workspace/announcements/page"));
export const AdminHomeBannersPage = lazy(() => import("./workspace/home-banners/page"));
export const AdminCreditOperationsPage = lazy(() => import("./workspace/credit-operations/page"));
export const AdminPaymentsPage = lazy(() => import("./workspace/payments/page"));
export const AdminRedeemCodesPage = lazy(() => import("./workspace/redeem-codes/page"));
export const AdminStorageSettingsPage = lazy(() => import("./workspace/storage-settings/page"));
export const AdminUserStoragePage = lazy(() => import("./workspace/user-storage/page"));
export const AdminStorageResourcesPage = lazy(() => import("./workspace/storage-resources/page"));
export const AdminRuntimePolicyPage = lazy(() => import("./workspace/runtime-policy/page"));
export const AdminOffloadJobsPage = lazy(() => import("./workspace/offload-jobs/page"));
export const AdminChannelsPage = lazy(() => import("./workspace/channels/page"));
export const AdminGatewayPolicyPage = lazy(() => import("./workspace/gateway-policy/page"));
export const AdminModelsPage = lazy(() => import("./workspace/models/page"));
export const AdminModelDetailPage = lazy(() => import("./workspace/models/detail-page"));
export const AdminLogicalModelsPage = lazy(() => import("./workspace/logical-models/page"));
export const AdminPluginsPage = lazy(() => import("./workspace/plugins/page"));
export const AdminRequestProtocolsPage = lazy(() => import("./workspace/request-protocols/page"));
export const AdminPublicPage = lazy(() => import("./workspace/public/page"));
export const AdminPromptsPage = lazy(() => import("./workspace/prompts/page"));
export const AdminPoseLibraryPage = lazy(() => import("./workspace/pose-library/page"));
export const AdminKnowledgePage = lazy(() => import("./workspace/knowledge/page"));
export const AdminAgentToolsPage = lazy(() => import("./workspace/agent/tools/page"));
export const AdminAgentSkillsPage = lazy(() => import("./workspace/agent/skills/page"));
export const AdminAgentMemoryPage = lazy(() => import("./workspace/agent/memory/page"));
export const AdminWorkflowsPage = lazy(() => import("./workspace/workflows/page"));
export const AdminAssetsPage = lazy(() => import("./workspace/assets/page"));
export const AdminSettingsPage = lazy(() => import("./workspace/settings/page"));
export const AdminFeaturesPage = lazy(() => import("./workspace/features/page"));
export const AdminAuditEventsPage = lazy(() => import("./workspace/audit-events/page"));
