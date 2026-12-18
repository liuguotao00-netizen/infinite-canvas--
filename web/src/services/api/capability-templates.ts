import { readAccessToken } from "@/lib/auth-token";
import { apiDelete, apiGet, apiPatch, apiPost } from "@/services/api/request";

export type AdminCapabilityTemplate = {
    id: string;
    name: string;
    capability: string;
    capabilityConfig: Record<string, unknown>;
    createdBy?: string;
    createdAt?: string;
    updatedAt?: string;
};

function resolveToken(token?: string) {
    return token || readAccessToken();
}

export async function listAdminCapabilityTemplates(capability?: string, token?: string) {
    const auth = resolveToken(token);
    return apiGet<{ templates: AdminCapabilityTemplate[] }>(
        "/api/admin/channels/model-capability-templates",
        capability ? { capability } : undefined,
        auth,
    );
}

export async function createAdminCapabilityTemplate(
    body: {
        name: string;
        capability: string;
        protocol: string;
        modelKey?: string;
        capabilityConfig: Record<string, unknown>;
    },
    token?: string,
) {
    const auth = resolveToken(token);
    return apiPost<AdminCapabilityTemplate>("/api/admin/channels/model-capability-templates", body, auth);
}

export async function renameAdminCapabilityTemplate(id: string, name: string, token?: string) {
    const auth = resolveToken(token);
    return apiPatch<AdminCapabilityTemplate>(`/api/admin/channels/model-capability-templates/${encodeURIComponent(id)}`, { name }, auth);
}

export async function deleteAdminCapabilityTemplate(id: string, token?: string) {
    const auth = resolveToken(token);
    return apiDelete<{ ok: boolean }>(`/api/admin/channels/model-capability-templates/${encodeURIComponent(id)}`, auth);
}

export async function fetchAdminCapabilityDefaults(protocol: string, capability: string, modelKey?: string, token?: string) {
    const auth = resolveToken(token);
    return apiGet<{ capabilityConfig: Record<string, unknown> }>(
        "/api/admin/channels/model-capability-defaults",
        { protocol, capability, ...(modelKey ? { modelKey } : {}) },
        auth,
    );
}


export type AdminVideoModelPreset = {
    provider: string;
    models: string[];
    video: Record<string, unknown>;
};

export async function fetchAdminVideoModelPresets(token?: string) {
    const auth = resolveToken(token);
    return apiGet<AdminVideoModelPreset[]>("/api/admin/channels/model-capability-presets", undefined, auth);
}
