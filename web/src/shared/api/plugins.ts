
import { apiDelete, apiGet, apiPut, uploadFormData } from "@/shared/api/client";

export type PluginManifestView = {
    apiVersion?: string;
    id: string;
    surfaces?: string[];
    name: string;
    version: string;
    description?: string;
    documentation?: string;
    author?: string;
    trusted?: boolean;
    permissions?: string[];
    runtime?: { backend?: string; backendEntry?: string; web?: string };
    configuration?: {
        fields?: Array<{
            name?: string;
            type?: string;
            label?: string;
            required?: boolean;
            secret?: boolean;
            description?: string;
        }>;
    };
    contributes?: {
        providers?: Array<Record<string, unknown>>;
        paymentProviders?: unknown[];
        workflows?: unknown[];
        smsProviders?: unknown[];
    };
};

type PluginManagement = {
    origin: "official" | "system" | "uploaded" | string;
    kind: "protocol" | "application" | "payment" | "sms" | string;
    activationScope: "system" | "user";
    configurationScope?: "none" | "system" | "user";
};

export type AdminPlugin = {
    manifest: PluginManifestView;
    source: string;
    fileName?: string;
    package?: string;
    sha256?: string;
    installedAt?: string;
    updatedAt?: string;
    status: "enabled" | "disabled" | "invalid" | string;
    error?: string;
    management: PluginManagement;
};

export type AdminPluginState = {
    pluginId: string;
    platformAvailable: boolean;
    userEnabled: boolean;
    userConfigured: boolean;
    effectiveEnabled: boolean;
    canToggle: boolean;
    canConfigure: boolean;
    blockedReason?: string;
    enabledUserCount: number;
};

type AdminPluginsResponse = {
    plugins: AdminPlugin[];
    states: Record<string, AdminPluginState>;
};

export async function fetchAdminPlugins(signal?: AbortSignal) {
    return apiGet<AdminPluginsResponse>("/api/admin/plugins", undefined, signal);
}

export async function setPluginPlatformAvailability(id: string, available: boolean) {
    return apiPut<{ state: AdminPluginState }>(
        `/api/admin/plugins/${encodeURIComponent(id)}/availability`,
        { available },
    ).then((res) => res.state);
}

export async function uploadAdminPlugin(file: File) {
    const form = new FormData();
    form.append("file", file);
    // 统一走 uploadWithProgress/uploadFormData（Cookie、进度、401 刷新、网络重试、信封解析）。
    const data = await uploadFormData<{ plugin: AdminPlugin }>("/api/plugins", form);
    if (!data?.plugin) throw new Error("安装插件失败");
    return data.plugin;
}

export async function uninstallAdminPlugin(id: string) {
    await apiDelete<{ deleted: boolean }>(`/api/plugins/${encodeURIComponent(id)}`);
}

export async function fetchPluginRuntimeState(signal?: AbortSignal) {
    return apiGet<{ statuses: Record<string, string>; states: Record<string, import("@/shared/types/plugin-types").UserPluginState> }>(
        "/api/plugins/status",
        undefined,
        signal,
    );
}