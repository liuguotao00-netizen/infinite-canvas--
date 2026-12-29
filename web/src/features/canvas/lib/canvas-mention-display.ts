/** 展示用：解码提示词中的 @[…] 令牌，不暴露稳定 ID。 */
export function displayPromptSummary(value: string) {
    return (
        value
            .replace(/@\[skill:[^\]]+\]/gu, "技能包")
            .replace(/@\[knowledge:[^\]]+\]/gu, "知识库")
            .replace(/@\[(?:node|asset|attachment|tool):[^\]]*\]/gu, " ")
            .replace(/\s+/gu, " ")
            .trim() || "新对话"
    );
}

export function formatCanvasBrowserTitle(projectTitle: string, brandName: string) {
    const name = projectTitle.trim() || "未命名画布";
    return `${name} · ${brandName}`;
}