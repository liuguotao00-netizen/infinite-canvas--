import axios from "axios";

import { AUTH_TOKEN_KEY } from "@/services/api/auth";
import { apiDelete, apiGet, apiPut } from "@/services/api/request";
import { useUserStore } from "@/stores/use-user-store";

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

export type PluginManagement = {
    origin: "official" | "system" | "uploaded" | string;
    kind: "protocol" | "application" | "payment" | string;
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

export type AdminPluginsResponse = {
    plugins: AdminPlugin[];
    states: Record<string, AdminPluginState>;
};

export async function fetchAdminPlugins(token?: string) {
    return apiGet<AdminPluginsResponse>("/api/admin/plugins", undefined, token);
}

export async function setPluginPlatformAvailability(id: string, available: boolean, token?: string) {
    return apiPut<{ state: AdminPluginState }>(
        `/api/admin/plugins/${encodeURIComponent(id)}/availability`,
        { available },
        token,
    ).then((res) => res.state);
}

export async function uploadAdminPlugin(file: File, token?: string) {
    const form = new FormData();
    form.append("file", file);
    const bearer =
        token || useUserStore.getState().token || (typeof localStorage !== "undefined" ? localStorage.getItem(AUTH_TOKEN_KEY) : "") || "";
    const response = await axios.post<{ code: number; data: { plugin: AdminPlugin }; msg: string }>("/api/plugins", form, {
        headers: bearer ? { Authorization: `Bearer ${bearer}` } : undefined,
        validateStatus: () => true,
    });
    const payload = response.data;
    if (response.status < 200 || response.status >= 300 || payload.code !== 0) {
        throw new Error(payload.msg || "安装插件失败");
    }
    return payload.data.plugin;
}

export async function uninstallAdminPlugin(id: string, token?: string) {
    await apiDelete<{ deleted: boolean }>(`/api/plugins/${encodeURIComponent(id)}`, token);
}

export async function fetchPluginRuntimeState(token?: string) {
    const bearer =
        token || useUserStore.getState().token || (typeof localStorage !== "undefined" ? localStorage.getItem(AUTH_TOKEN_KEY) : "") || "";
    if (!bearer) return { statuses: {} as Record<string, string>, states: {} as Record<string, import("@/services/api/user-plugins").UserPluginState> };
    return apiGet<{ statuses: Record<string, string>; states: Record<string, import("@/services/api/user-plugins").UserPluginState> }>(
        "/api/plugins/status",
        undefined,
        bearer,
    );
}