// 由原 services/api/admin.ts 按领域拆分，统一通过 ./index 对外导出。
import { apiGet, apiPost, apiPut } from "@/shared/api/client";
import type { AdminSettings, AdminPublicSettings, AdminSmsSettingsSavePayload, AdminPublicSiteSettings, AdminSiteSettingPayload, AdminRuntimePolicy } from "./types";

export async function fetchAdminSettings(signal?: AbortSignal) {
    return apiGet<AdminSettings>("/api/admin/settings", undefined, signal);
}

export async function saveAdminPublicSettings(settings: AdminPublicSettings) {
    return apiPost<AdminPublicSettings>("/api/admin/settings/public", settings);
}

export async function saveAdminBasicSettings(settings: AdminSettings) {
    return apiPost<AdminSettings>("/api/admin/settings/basic", settings);
}

export async function saveAdminSmsSettings(payload: AdminSmsSettingsSavePayload) {
    return apiPost<AdminSettings>("/api/admin/settings/sms", payload);
}

export async function saveAdminStorageSettings(settings: AdminSettings) {
    return apiPost<AdminSettings>("/api/admin/settings/storage", settings);
}

export async function saveAdminChannelSettings(settings: AdminSettings) {
    return apiPost<AdminSettings>("/api/admin/settings/channels", settings);
}

export async function saveAdminPaymentSettings(settings: AdminSettings) {
    return apiPost<AdminSettings>("/api/admin/settings/payment", settings);
}

export function fetchAdminSiteSetting(signal?: AbortSignal) {
    return apiGet<AdminPublicSiteSettings>("/api/admin/site", undefined, signal);
}

export function saveAdminSiteSetting(site: AdminSiteSettingPayload) {
    return apiPost<AdminPublicSiteSettings>("/api/admin/site", site);
}

export async function fetchAdminRuntimePolicy(signal?: AbortSignal) {
    return apiGet<AdminRuntimePolicy>("/api/admin/runtime-policy", undefined, signal);
}

export async function saveAdminRuntimePolicy(body: AdminRuntimePolicy) {
    return apiPut<AdminRuntimePolicy>("/api/admin/runtime-policy", body);
}

export async function resetAdminRuntimePolicy() {
    return apiPost<AdminRuntimePolicy>("/api/admin/runtime-policy/reset", {});
}
