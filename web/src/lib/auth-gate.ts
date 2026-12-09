import type { AiConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

/** 未登录统一提示（toast / Error） */
export const LOGIN_REQUIRED_MESSAGE = "请先登录";

/** 无本地直连权限统一提示 */
export const LOCAL_CHANNEL_DENIED_MESSAGE = "当前账号未开放本地直连";

/** 云端模式下无需打开偏好页 */
export const CLOUD_CONFIG_MANAGED_MESSAGE = "云端渠道与默认由系统配置，可在工作台选择模型";

export function isLoggedIn() {
    const { token, user } = useUserStore.getState();
    return Boolean(token && user);
}

export function canUseLocalChannel() {
    const { token, user } = useUserStore.getState();
    return Boolean(token && user?.allowCustomChannel);
}

/** 登录后走账号代理（云端或已授权本地渠道） */
export function usesAccountProxy(_config?: unknown) {
    return Boolean(useUserStore.getState().token);
}

export function requireLoggedIn() {
    if (!isLoggedIn()) throw new Error(LOGIN_REQUIRED_MESSAGE);
}

/** 生成类请求：须登录；本地渠道还须用户本地直连权限（调用方应先 withResolvedChannelMode） */
export function requireGenerationAuth(config: Pick<AiConfig, "channelMode">) {
    requireLoggedIn();
    if (config.channelMode === "local" && !canUseLocalChannel()) {
        throw new Error(LOCAL_CHANNEL_DENIED_MESSAGE);
    }
}
