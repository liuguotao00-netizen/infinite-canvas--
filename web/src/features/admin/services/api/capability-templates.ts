
import { apiDelete, apiGet, apiPatch, apiPost } from "@/shared/api/client";

export type AdminCapabilityTemplate = {
    id: string;
    name: string;
    capability: string;
    capabilityConfig: Record<string, unknown>;
    createdBy?: string;
    createdAt?: string;
    updatedAt?: string;
};

export async function listAdminCapabilityTemplates(capability?: string, signal?: AbortSignal) {
    return apiGet<{ templates: AdminCapabilityTemplate[] }>(
        "/api/admin/channels/model-capability-templates",
        capability ? { capability } : undefined,
        signal,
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
    ) {
    return apiPost<AdminCapabilityTemplate>("/api/admin/channels/model-capability-templates", body);
}

export async function renameAdminCapabilityTemplate(id: string, name: string) {
    return apiPatch<AdminCapabilityTemplate>(`/api/admin/channels/model-capability-templates/${encodeURIComponent(id)}`, { name });
}

export async function deleteAdminCapabilityTemplate(id: string) {
    return apiDelete<{ ok: boolean }>(`/api/admin/channels/model-capability-templates/${encodeURIComponent(id)}`);
}

export async function fetchAdminCapabilityDefaults(protocol: string, capability: string, modelKey?: string, signal?: AbortSignal) {
    return apiGet<{ capabilityConfig: Record<string, unknown> }>(
        "/api/admin/channels/model-capability-defaults",
        { protocol, capability, ...(modelKey ? { modelKey } : {}) },
        signal,
    );
}


export type AdminVideoModelPreset = {
    provider: string;
    models: string[];
    video: Record<string, unknown>;
};

export async function fetchAdminVideoModelPresets(signal?: AbortSignal) {
    return apiGet<AdminVideoModelPreset[]>("/api/admin/channels/model-capability-presets", undefined, signal);
}
