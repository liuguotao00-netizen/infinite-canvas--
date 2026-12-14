"use client";

import { useUserStore } from "@/stores/use-user-store";

/** 当前登录账号范围。插件在账号切换后应放弃进行中的请求。 */
export function getActiveUserScope() {
    return useUserStore.getState().user?.id || "guest";
}
