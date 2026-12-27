/** 只接收可直接展示、原样发送的文本；异常可选字段不能阻断正文或恢复。 */
export function normalizeAgentSuggestions(raw: unknown): string[] | undefined {
    if (!Array.isArray(raw)) return;
    const result = new Set<string>();
    for (const value of raw) {
        if (typeof value !== "string") continue;
        const text = value.trim();
        if (text.length > 96 || /[\p{C}\p{Zl}\p{Zp}]/u.test(text)) continue;
        const length = Array.from(text).length;
        if (length < 4 || length > 48) continue;
        result.add(text);
        if (result.size === 3) break;
    }
    return result.size ? [...result] : undefined;
}
