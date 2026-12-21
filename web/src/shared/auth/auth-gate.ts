import { getAuthUserSnapshot } from "@/shared/auth/session-snapshot";

export { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/messages";
import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/messages";

export function isLoggedIn() {
    const user = getAuthUserSnapshot();
    return Boolean(user && user.role !== "guest");
}



/** 登录后统一由服务端解析系统渠道并走账号代理。 */
export function usesAccountProxy(_config?: unknown) {
    return isLoggedIn();
}

function requireLoggedIn() {
    if (!isLoggedIn()) throw new Error(LOGIN_REQUIRED_MESSAGE);
}

/** 生成类请求：必须登录（系统渠道由服务端统一解析）。 */
export function requireGenerationAuth() {
    requireLoggedIn();
}
