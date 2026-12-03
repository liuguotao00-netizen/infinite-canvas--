import type { AdminSmsAuthSetting, AdminSmsSettingsSavePayload } from "@/services/api/admin";

/** 短信登录页独占表单：与全局 AdminSettings Form 解耦，避免弹窗凭据未注册字段。 */
export type AdminSmsSettingsFormValues = {
    enabled: boolean;
    sms: AdminSmsAuthSetting;
};

export type { AdminSmsSettingsSavePayload };