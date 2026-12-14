import type { PluginManifestView } from "@/services/api/plugins";
import { apiGet, apiPut } from "@/services/api/request";

export type UserPluginManagement = {
    origin: string;
    kind: string;
    activationScope: string;
    configurationScope?: string;
};

export type UserBackendPlugin = {
    manifest: PluginManifestView;
    source: string;
    fileName?: string;
    package?: string;
    sha256?: string;
    installedAt?: string;
    updatedAt?: string;
    status: string;
    error?: string;
    management: UserPluginManagement;
};

export type UserPluginState = {
    pluginId: string;
    platformAvailable: boolean;
    userEnabled: boolean;
    userConfigured: boolean;
    effectiveEnabled: boolean;
    canToggle: boolean;
    canConfigure: boolean;
    blockedReason?: string;
};

export async function fetchUserPlugins(token?: string) {
    return apiGet<{ plugins: UserBackendPlugin[]; states: Record<string, UserPluginState> }>("/api/plugins", undefined, token);
}

export async function fetchUserPluginStatus(token?: string) {
    return apiGet<{ statuses: Record<string, string>; states: Record<string, UserPluginState> }>(
        "/api/plugins/status",
        undefined,
        token,
    );
}

export async function setUserPluginEnabled(id: string, enabled: boolean, token?: string) {
    return apiPut<{ state: UserPluginState }>(`/api/plugins/${encodeURIComponent(id)}/activation`, { enabled }, token).then(
        (res) => res.state,
    );
}

export async function fetchUserPluginCatalog(token?: string) {
    return apiGet<{ plugins: UserBackendPlugin[] }>("/api/plugins/catalog", undefined, token);
}