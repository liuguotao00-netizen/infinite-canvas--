/** 认证表单统一样式常量与公共类型，避免各登录表单重复定义。 */
export const AUTH_SUBMIT_BUTTON_CLASS = "!h-11 !rounded-xl !font-medium !shadow-sm";

export type AuthCooldownState = {
    disabled: boolean;
    seconds: number;
};

export type AuthLegalInfo = { termsUrl?: string; privacyUrl?: string } | undefined;
