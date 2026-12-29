/**
 * 视频运镜快捷词片 L1 纯域（零 React / 零 DOM）：
 * 统一声明影视高频运镜词片并提供幂等注入/取消逻辑，供视频输入栏快捷调用。
 */

type VideoCameraMovePreset = {
    id: string;
    label: string;
    snippet: string;
};

export const VIDEO_CAMERA_MOVE_PRESETS: readonly VideoCameraMovePreset[] = [
    { id: "push-in", label: "缓慢推进", snippet: "镜头缓慢推进" },
    { id: "pull-out", label: "平稳拉远", snippet: "镜头平稳拉远" },
    { id: "pan-left", label: "向左摇镜", snippet: "镜头平稳向左摇移" },
    { id: "pan-right", label: "向右摇镜", snippet: "镜头平稳向右摇移" },
    { id: "orbit", label: "环绕运镜", snippet: "镜头围绕主体平滑环绕" },
    { id: "follow", label: "跟拍移动", snippet: "镜头低角度稳定跟拍主体移动" },
    { id: "slow-motion", label: "升格慢动作", snippet: "电影感升格慢动作拍摄" },
    { id: "dolly-zoom", label: "希区柯克变焦", snippet: "希区柯克式推拉变焦镜头" },
] as const;

export function hasCameraMoveInPrompt(prompt: string, snippet: string): boolean {
    return Boolean(snippet && prompt.includes(snippet));
}

/** 幂等切换提示词中的运镜词片：不存在则自然追加，已存在则干净移除不留多余标点。 */
export function toggleCameraMoveInPrompt(prompt: string, snippet: string): string {
    const trimmedSnippet = snippet.trim();
    if (!trimmedSnippet) return prompt;
    if (prompt.includes(trimmedSnippet)) {
        return prompt
            .replace(new RegExp(`[，,、\\s]*${trimmedSnippet.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}[，,、\\s]*`, "g"), "，")
            .replace(/^[，,、\s]+|[，,、\s]+$/g, "")
            .replace(/[，,]{2,}/g, "，");
    }
    const base = prompt.trim();
    if (!base) return trimmedSnippet;
    const endsWithPunct = /[，,。！？；：.!?;:\n]$/.test(base);
    return endsWithPunct ? `${base}${trimmedSnippet}` : `${base}，${trimmedSnippet}`;
}
