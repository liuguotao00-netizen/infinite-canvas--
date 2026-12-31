import type { FeatureAvailability } from "@/features/admin/services/types/finance";

/** 功能开放配置的共享查询键：功能开放页保存后侧栏与入口立即同步。 */
export function adminFeaturesQueryKey(token: string) {
    return ["admin", "features", token] as const;
}

/** 归一化后端返回的功能开关，缺省值与后端默认值保持一致。 */
export function normalizeAdminFeatures(features: FeatureAvailability): FeatureAvailability {
    return {
        creditsEnabled: features.creditsEnabled,
        frontendModelsEnabled: features.frontendModelsEnabled ?? false,
        pluginCenterEnabled: features.pluginCenterEnabled ?? false,
        systemPluginsVisibleToUsers: features.systemPluginsVisibleToUsers ?? true,
        localBridgeEnabled: features.localBridgeEnabled ?? false,
    };
}
