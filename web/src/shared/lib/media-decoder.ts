/**
 * 标准媒体元素解码器硬释放原语：pause + removeAttribute("src") + load()。
 * 显式触发 load() 可促使 Chromium 立即回收底层的硬件视频/音频解码器槽位，
 * 并对 jsdom 等未完整实现 HTMLMediaElement 方法的测试环境做安全容错。
 */
export function releaseMediaElementDecoder(media: HTMLMediaElement | null): void {
    if (!media) return;
    try {
        if (typeof media.pause === "function") media.pause();
    } catch {
        // jsdom 等环境可能抛出 Not implemented，忽略以保证清理链路完整。
    }
    try {
        if (typeof media.removeAttribute === "function") media.removeAttribute("src");
    } catch {
        // 忽略移除属性异常。
    }
    try {
        if (typeof media.load === "function") media.load();
    } catch {
        // 忽略测试环境异常。
    }
}
