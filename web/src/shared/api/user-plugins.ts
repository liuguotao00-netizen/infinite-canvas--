import type { UserPluginState } from "@/shared/types/plugin-types";
export type { UserPluginState } from "@/shared/types/plugin-types";
import type { PluginManifestView } from "./plugins";
import { apiGet, apiPut } from "@/shared/api/client";

type UserPluginManagement = {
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


export async function fetchUserPlugins() {
    return apiGet<{ plugins: UserBackendPlugin[]; states: Record<string, UserPluginState> }>("/api/plugins", undefined);
}

export async function setUserPluginEnabled(id: string, enabled: boolean) {
    return apiPut<{ state: UserPluginState }>(`/api/plugins/${encodeURIComponent(id)}/activation`, { enabled }).then(
        (res) => res.state,
    );
}
