/**
 * 外部链接协议白名单消毒工具：
 * - 仅放行显式 `http:`、`https:`、`mailto:` 协议，彻底阻断 `javascript:`、`vbscript:`、`data:`、`file:` 等危险协议；
 * - 拒绝控制字符与畸形 URL，防止绕过解析。
 */

const ALLOWED_EXTERNAL_PROTOCOLS = new Set(["http:", "https:", "mailto:"]);
// eslint-disable-next-line no-control-regex
const CONTROL_CHAR_PATTERN = /[\u0000-\u001f\u007f]/;

export function sanitizeExternalHref(raw?: string | null): string | undefined {
    if (typeof raw !== "string") return undefined;
    const trimmed = raw.trim();
    if (!trimmed || CONTROL_CHAR_PATTERN.test(trimmed)) return undefined;
    // 禁止协议相对链接（//evil.com）或相对路径被当成外链透传；只允许显式白名单协议。
    if (trimmed.startsWith("//") || trimmed.startsWith("\\")) return undefined;
    try {
        const parsed = new URL(trimmed);
        if (!ALLOWED_EXTERNAL_PROTOCOLS.has(parsed.protocol)) return undefined;
        if ((parsed.protocol === "http:" || parsed.protocol === "https:") && !parsed.hostname) return undefined;
        if (parsed.protocol === "mailto:" && !parsed.pathname.trim()) return undefined;
        return parsed.href;
    } catch {
        return undefined;
    }
}

/** 安全在新标签页打开外部链接，强制携带 noopener,noreferrer；非法协议直接拦截返回 false。 */
export function openExternalUrl(raw?: string | null): boolean {
    const safeHref = sanitizeExternalHref(raw);
    if (!safeHref || typeof window === "undefined") return false;
    window.open(safeHref, "_blank", "noopener,noreferrer");
    return true;
}
