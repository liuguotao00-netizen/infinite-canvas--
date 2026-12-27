// 管理端 5 子域对称配置 API（与后端 GET/POST /api/admin/settings/{basic,storage,payment,sms,public} 严格对称）。
import { apiGet, apiPost, apiPut } from "@/shared/api/client";
import type {
    AdminBasicSettingsPayload,
    AdminPrivatePaymentSettings,
    AdminPrivateStorageSettings,
    AdminPublicSettings,
    AdminPublicSiteSettings,
    AdminRuntimePolicy,
    AdminSiteSettingPayload,
    AdminSmsSettingsSavePayload,
} from "./types";

/** 管理端 6 域设置唯一 QueryKey 工厂，避免同域多页 QueryKey 割裂导致缓存漂移。 */
export const adminSettingsQueryKeys = {
    basic: (token: string) => ["admin", "settings", "basic", token] as const,
    storage: (token: string) => ["admin", "settings", "storage", token] as const,
    channels: (token: string) => ["admin", "settings", "channels", token] as const,
    payment: (token: string) => ["admin", "settings", "payment", token] as const,
    sms: (token: string) => ["admin", "settings", "sms", token] as const,
    public: (token: string) => ["admin", "settings", "public", token] as const,
};

/** GET /api/admin/settings/public：读取公开配置子域。 */
export async function fetchAdminPublicSettings(signal?: AbortSignal) {
    return apiGet<AdminPublicSettings>("/api/admin/settings/public", undefined, signal);
}

/** POST /api/admin/settings/public：保存公开配置子域。 */
export async function saveAdminPublicSettings(settings: AdminPublicSettings) {
    return apiPost<AdminPublicSettings>("/api/admin/settings/public", settings);
}

/** GET /api/admin/settings/basic：读取基础设置子域 { auth, apiLog }。 */
export async function fetchAdminBasicSettings(signal?: AbortSignal) {
    return apiGet<AdminBasicSettingsPayload>("/api/admin/settings/basic", undefined, signal);
}

/** POST /api/admin/settings/basic：仅提交与返回基础设置子域 { auth, apiLog }。 */
export async function saveAdminBasicSettings(payload: AdminBasicSettingsPayload) {
    return apiPost<AdminBasicSettingsPayload>("/api/admin/settings/basic", payload);
}

/** GET /api/admin/settings/sms：读取短信登录子域 { enabled, sms }（脱敏）。 */
export async function fetchAdminSmsSettings(signal?: AbortSignal) {
    return apiGet<AdminSmsSettingsSavePayload>("/api/admin/settings/sms", undefined, signal);
}

/** POST /api/admin/settings/sms：仅提交与返回短信子域 { enabled, sms }。 */
export async function saveAdminSmsSettings(payload: AdminSmsSettingsSavePayload) {
    return apiPost<AdminSmsSettingsSavePayload>("/api/admin/settings/sms", payload);
}

/** GET /api/admin/settings/storage：读取存储子域（脱敏），与 POST 对称。 */
export async function fetchAdminStorageSettings(signal?: AbortSignal) {
    return apiGet<AdminPrivateStorageSettings>("/api/admin/settings/storage", undefined, signal);
}

/** POST /api/admin/settings/storage：平铺提交与返回存储子域，与 GET /api/admin/settings/storage 对称。 */
export async function saveAdminStorageSettings(payload: AdminPrivateStorageSettings) {
    return apiPost<AdminPrivateStorageSettings>("/api/admin/settings/storage", payload);
}

/** GET /api/admin/settings/payment：读取支付结算设置子域。 */
export async function fetchAdminPaymentSettings(signal?: AbortSignal) {
    return apiGet<AdminPrivatePaymentSettings>("/api/admin/settings/payment", undefined, signal);
}

/** POST /api/admin/settings/payment：平铺提交与返回支付设置子域。 */
export async function saveAdminPaymentSettings(payload: AdminPrivatePaymentSettings) {
    return apiPost<AdminPrivatePaymentSettings>("/api/admin/settings/payment", payload);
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
