import type { AdminSmsAuthSetting } from "@/features/admin";

/** 短信登录页独占表单：与基础设置子域解耦，避免弹窗凭据未注册字段。 */
export type AdminSmsSettingsFormValues = {
    enabled: boolean;
    sms: AdminSmsAuthSetting;
};