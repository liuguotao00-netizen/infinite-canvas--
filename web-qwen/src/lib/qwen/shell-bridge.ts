/** QWAPP 壳（qwapp:// View）与业务 H5 的 postMessage 协议。 */

export const QWAPP_SHELL_CHANNEL = "mfn-qwapp";

export function isQwenShellEmbed(): boolean {
    if (typeof window === "undefined") return false;
    const params = new URLSearchParams(window.location.search);
    return params.get("qwen_shell") === "1" || params.get("qwen_shell") === "true";
}

export function getParentOrigin(): string | null {
    if (typeof window === "undefined" || window.parent === window) return null;
    const fromQuery = new URLSearchParams(window.location.search).get("portalOrigin")?.trim();
    if (fromQuery) {
        try {
            return new URL(fromQuery).origin;
        } catch {
            // ignore
        }
    }
    // qwapp:// 等非 HTTP(S) 父页：用 * 目标时仍靠 event.source 校验
    return "*";
}

export function postToQwenShell(payload: Record<string, unknown>, targetOrigin = getParentOrigin()) {
    if (typeof window === "undefined" || window.parent === window || !targetOrigin) return;
    window.parent.postMessage({ channel: QWAPP_SHELL_CHANNEL, ...payload }, targetOrigin);
}
