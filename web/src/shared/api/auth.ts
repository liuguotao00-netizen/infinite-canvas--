import { apiDelete, apiGet, apiPatch, apiPost } from "@/shared/api/client";

export type SmsScene = "login" | "register" | "reset" | "bind" | "rebind_old" | "delete_account";

type UserRole = "guest" | "user" | "admin";

export type AuthUser = {
    id: string;
    username: string;
    displayName?: string;
    phoneMasked: string;
    avatarUrl: string;
    role: UserRole;
    credits: number;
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

/** 展示用名称：优先显示可自助修改的 displayName，未设置时回退到登录账号 username。 */
export function getAuthUserDisplayName(user: Pick<AuthUser, "displayName" | "username"> | null | undefined): string {
    return user?.displayName?.trim() || user?.username || "";
}

/** 浏览器 Cookie 会话响应只返回用户 DTO，不返回 token。 */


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

type ResetPasswordPayload = {
    phone: string;
    code: string;
    smsTicket?: string;
    newPassword: string;
    confirmPassword: string;
    deviceId?: string;
};

type SmsVerifyPayload = {
    phone: string;
    scene: SmsScene;
    code: string;
    deviceId?: string;
};

type SmsVerifyResult = {
    smsTicket: string;
    expiresInSeconds: number;
};

type SendSmsPayload = {
    phone: string;
    scene: SmsScene;
    captchaId: string;
    captchaCode: string;
    deviceId?: string;
};

type CaptchaResult = {
    id: string;
    image: string;
    expiresIn: number;
};

type SendSmsResult = {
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

export async function sendBoundSmsCode(payload: Pick<SendSmsPayload, "scene" | "captchaId" | "captchaCode" | "deviceId">) {
    return apiPost<SendSmsResult>("/api/auth/sms/send-bound", payload);
}

export async function login(payload: PasswordLoginPayload): Promise<AuthUser> {
    return apiPost<AuthUser>("/api/auth/login", payload);
}

export async function smsLogin(payload: SmsLoginPayload): Promise<AuthUser> {
    return apiPost<AuthUser>("/api/auth/sms/login", payload);
}

export async function register(payload: RegisterPayload): Promise<AuthUser> {
    return apiPost<AuthUser>("/api/auth/register", payload);
}

export async function resetPassword(payload: ResetPasswordPayload) {
    return apiPost<boolean>("/api/auth/password/reset", payload);
}

export async function logout() {
    return apiPost<boolean>("/api/auth/logout", {});
}

export async function fetchCurrentUser() {
    return apiGet<AuthUser>("/api/auth/me");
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

type SetupPasswordPayload = {
    password: string;
    confirmPassword: string;
    currentPassword?: string;
};

type BindPhonePayload = {
    newPhone: string;
    newCode: string;
    oldCode?: string;
};

export async function setupPassword(payload: SetupPasswordPayload) {
    return apiPost<boolean>("/api/auth/password/setup", payload);
}

export async function bindPhone(payload: BindPhonePayload) {
    return apiPost<boolean>("/api/auth/phone/bind", payload);
}

export type DeleteAccountPayload = {
    code?: string;
    password?: string;
};

export type UpdateProfilePayload = {
    displayName: string;
};

export async function deleteAccount(payload: DeleteAccountPayload) {
    return apiPost<boolean>("/api/auth/account/delete", payload);
}

export async function updateProfile(payload: UpdateProfilePayload): Promise<AuthUser> {
    return apiPatch<AuthUser>("/api/auth/profile", payload);
}

export async function fetchAuthSessions() {
    return apiGet<AuthSessionDevice[]>("/api/auth/sessions");
}

export async function revokeAuthSession(sessionId: string) {
    return apiDelete<boolean>(`/api/auth/sessions/${encodeURIComponent(sessionId)}`);
}

