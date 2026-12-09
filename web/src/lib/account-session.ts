"use client";

/**
 * 账号会话与「我的素材」闭环：仅由 useUserStore 的 setSession / clearLocalSession 触发。
 * 避免在页面 layout 里散落 hydrate / clear。
 */
import { useAssetStore } from "@/stores/use-asset-store";

let boundUserId = "";

export function establishAccountSession(token: string, userId: string) {
    if (!token || !userId) return;

    if (boundUserId === userId) {
        useAssetStore.getState().rebindAccountAssetToken(token);
        return;
    }

    if (boundUserId) useAssetStore.getState().stopAccountAssetSync();

    boundUserId = userId;
    void useAssetStore.getState().hydrateAccountAssets(token);
}

export function clearAccountSession() {
    boundUserId = "";
    useAssetStore.getState().stopAccountAssetSync();
}