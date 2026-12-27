import type { AuthUser } from "@/shared/api/auth";

/** 合并 /auth/me 刷新结果，保留同一登录用户的对象标识连续性。 */
export function mergeAuthUser(current: AuthUser, next: AuthUser): AuthUser {
    return { ...current, ...next };
}

export function sameAuthUserIdentity(current: AuthUser | null | undefined, next: AuthUser | null | undefined) {
    return Boolean(current && next && current.id === next.id && current.role === next.role);
}

/** 用于跳过无意义的 zustand 写入（例如 credits 未变）。 */
export function authUserProfileEqual(current: AuthUser, next: AuthUser) {
    return (
        current.credits === next.credits &&
        current.username === next.username &&
        (current.displayName ?? "") === (next.displayName ?? "") &&
        current.phoneMasked === next.phoneMasked &&
        current.avatarUrl === next.avatarUrl &&
        current.hasPassword === next.hasPassword &&
        current.createdAt === next.createdAt &&
        current.updatedAt === next.updatedAt &&
        JSON.stringify(current.userGroup ?? null) === JSON.stringify(next.userGroup ?? null)
    );
}
