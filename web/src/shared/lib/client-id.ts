/** 浏览器会话级稳定 UUID（刷新后仍可复用，切号会换 scope）。 */
const STORAGE_KEY = "mfncanvas:client-session-id";

export function createClientUUID() {
    if (typeof window === "undefined") {
        return `srv_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 10)}`;
    }
    try {
        const existing = window.sessionStorage.getItem(STORAGE_KEY);
        if (existing) return existing;
        const next = typeof crypto !== "undefined" && typeof crypto.randomUUID === "function" ? crypto.randomUUID() : `cid_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 10)}`;
        window.sessionStorage.setItem(STORAGE_KEY, next);
        return next;
    } catch {
        return `cid_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 10)}`;
    }
}
