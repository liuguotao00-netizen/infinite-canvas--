/** 识别本机 ComfyUI 输出地址并生成稳定的媒体存储键。 */
export function comfyOutputStorageKey(url: string) {
    try {
        const parsed = new URL(url);
        const match = parsed.pathname.match(/^\/outputs\/([a-f\d]{16,64})$/i);
        if (parsed.protocol !== "http:" || parsed.hostname !== "127.0.0.1" || parsed.port !== "8189" || !match) return "";
        return `comfy:${match[1]}`;
    } catch {
        return "";
    }
}
