/** 与开放平台控制台 MCP tool 定价项对齐的工具名（代码不写单价）。 */
export const QWEN_BILLABLE_TOOL_NAMES = [
    "canvas.generate_image",
    "canvas.edit_image",
    "canvas.generate_video",
    "canvas.generate_audio",
    "canvas.analyze_video",
] as const;

export const QWEN_ORCHESTRATION_TOOL_PREFIX = "canvas.";

export const QWEN_OPEN_APP_ID =
    process.env.NEXT_PUBLIC_QWEN_OPEN_APP_ID?.trim() || "app_xkmUINnkvrX1wrhAte4K9g";

/** Portal 页使用的业务入口（相对当前 origin）。 */
export const QWEN_PORTAL_BUSINESS_PATH =
    process.env.NEXT_PUBLIC_QWEN_PORTAL_BUSINESS_PATH?.trim() || "/canvas";

export function resolveQwenPortalOrigin(): string {
    if (typeof window !== "undefined") {
        const fromQuery = new URLSearchParams(window.location.search).get("portalOrigin")?.trim();
        if (fromQuery) {
            try {
                return new URL(fromQuery).origin;
            } catch {
                // ignore invalid query value
            }
        }
    }
    const fromEnv = process.env.NEXT_PUBLIC_QWEN_PORTAL_ORIGIN?.trim();
    if (fromEnv) return fromEnv.replace(/\/$/, "");
    if (typeof window !== "undefined") return window.location.origin;
    return "https://ai.meifannao.cn";
}

export function isQwenEmbedForced(): boolean {
    if (process.env.NEXT_PUBLIC_QWEN_EMBED_MODE === "true") return true;
    if (typeof window === "undefined") return false;
    const params = new URLSearchParams(window.location.search);
    return (
        params.get("qwen_embed") === "1" ||
        params.get("qwen_embed") === "true" ||
        params.get("qwen_shell") === "1" ||
        params.get("qwen_shell") === "true"
    );
}
