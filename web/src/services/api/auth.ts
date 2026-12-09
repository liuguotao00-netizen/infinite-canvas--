import { apiDelete, apiGet, apiPost } from "@/services/api/request";

export const AUTH_TOKEN_KEY = "mfncanvas-auth-token-v1";
export const AUTH_REFRESH_KEY = "mfncanvas-refresh-token-v1";

export type SmsScene = "login" | "register" | "reset" | "bind";

export type UserRole = "guest" | "user" | "admin";

export type AuthUser = {
    id: string;
    username: string;
    phoneMasked: string;
    avatarUrl: string;
    role: UserRole;
    credits: number;
    allowCustomChannel: boolean;
    hasPassword: boolean;
    userGroup?: {
        code: string;
        name: string;
        badgeLabel?: string;
        badgeStyle?: string;
        ratioBasisPoints?: number;
        membershipEndsAt?: string;
    };
    createdAt: string;
    updatedAt: string;
};

export type AuthSession = {
    token: string;
    refreshToken: string;
    expiresIn: number;
    user: AuthUser;
};

export type PasswordLoginPayload = {
    username: string;
    password: string;
    deviceId?: string;
};

export type RegisterPayload = {
    username: string;
    password: string;
    phone: string;
    code: string;
    smsTicket?: string;
    agreed: boolean;
    confirmPassword: string;
    deviceId?: string;
};

export type SmsLoginPayload = {
    phone: string;
    code: string;
    deviceId?: string;
};

export type ResetPasswordPayload = {
    phone: string;
    code: string;
    smsTicket?: string;
    newPassword: string;
    confirmPassword: string;
    deviceId?: string;
};

export type SmsVerifyPayload = {
    phone: string;
    scene: SmsScene;
    code: string;
    deviceId?: string;
};

export type SmsVerifyResult = {
    smsTicket: string;
    expiresInSeconds: number;
};

export type SendSmsPayload = {
    phone: string;
    scene: SmsScene;
    captchaId: string;
    captchaCode: string;
    deviceId?: string;
};

export type CaptchaResult = {
    id: string;
    image: string;
    expiresIn: number;
};

export type SendSmsResult = {
    requestId: string;
    retryAfterSeconds: number;
};

export async function fetchCaptcha(scene: SmsScene) {
    return apiGet<CaptchaResult>("/api/auth/captcha", { scene });
}

export async function sendSmsCode(payload: SendSmsPayload) {
    return apiPost<SendSmsResult>("/api/auth/sms/send", payload);
}

/** 验码换票：注册/找回密码等多步业务在验证码通过后调用，后续提交携带 smsTicket。 */
export async function verifySmsTicket(payload: SmsVerifyPayload) {
    return apiPost<SmsVerifyResult>("/api/auth/sms/verify", payload);
}

export async function sendBoundSmsCode(
    token: string,
    payload: Pick<SendSmsPayload, "scene" | "captchaId" | "captchaCode" | "deviceId">,
) {
    return apiPost<SendSmsResult>("/api/auth/sms/send-bound", payload, token);
}

export async function login(payload: PasswordLoginPayload) {
    return apiPost<AuthSession>("/api/auth/login", payload);
}

export async function smsLogin(payload: SmsLoginPayload) {
    return apiPost<AuthSession>("/api/auth/sms/login", payload);
}

export async function register(payload: RegisterPayload) {
    return apiPost<AuthSession>("/api/auth/register", payload);
}

export async function resetPassword(payload: ResetPasswordPayload) {
    return apiPost<boolean>("/api/auth/password/reset", payload);
}

export async function refreshSession(refreshToken: string, deviceId?: string): Promise<AuthSession> {
    return apiPost<AuthSession>("/api/auth/refresh", { refreshToken, deviceId });
}

export async function logout(token: string) {
    return apiPost<boolean>("/api/auth/logout", {}, token);
}

export async function fetchCurrentUser(token?: string) {
    return apiGet<AuthUser>("/api/auth/me", undefined, token);
}

export type AuthSessionDevice = {
    id: string;
    deviceId: string;
    deviceName: string;
    ip: string;
    createdAt: string;
    lastSeenAt: string;
    expiresAt: string;
    current: boolean;
};

export type SetupPasswordPayload = {
    password: string;
    confirmPassword: string;
    currentPassword?: string;
};

export type BindPhonePayload = {
    newPhone: string;
    newCode: string;
    oldCode?: string;
};

export async function setupPassword(token: string, payload: SetupPasswordPayload) {
    return apiPost<boolean>("/api/auth/password/setup", payload, token);
}

export async function bindPhone(token: string, payload: BindPhonePayload) {
    return apiPost<boolean>("/api/auth/phone/bind", payload, token);
}

export async function deleteAccount(token: string, code: string) {
    return apiPost<boolean>("/api/auth/account/delete", { code }, token);
}

export async function fetchAuthSessions(token: string) {
    return apiGet<AuthSessionDevice[]>("/api/auth/sessions", undefined, token);
}

export async function revokeAuthSession(token: string, sessionId: string) {
    return apiDelete<boolean>(`/api/auth/sessions/${encodeURIComponent(sessionId)}`, token);
}

export async function revokeOtherAuthSessions(token: string) {
    return apiPost<boolean>("/api/auth/sessions/revoke-others", {}, token);
}