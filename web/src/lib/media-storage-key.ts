/** Comfy 输出 URL 转存储键（契约保留，供应商工作流已移除）。 */
export function comfyOutputStorageKey(url: string) {
    try {
        const parsed = new URL(url, "http://local");
        return `comfy:${parsed.pathname}`;
    } catch {
        return "";
    }
}