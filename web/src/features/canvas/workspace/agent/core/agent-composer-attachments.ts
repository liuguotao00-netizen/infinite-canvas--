/**
 * 画布 Agent 输入框超长文本粘贴转附件芯片纯域逻辑（L1 纯 TS，零 React/DOM）：
 * - 当粘贴文本达到字符或行数阈值时，自动折叠为紧凑附件芯片，避免几千字脚本撑爆输入区；
 * - 发送时将正文与所有文本附件按顺序拼装，无需修改后端消息协议。
 */

export const AGENT_LONG_TEXT_PASTE_CHARS = 600;
const AGENT_LONG_TEXT_PASTE_LINES = 12;
export const AGENT_MAX_TEXT_ATTACHMENTS = 5;

export type AgentTextAttachment = {
    id: string;
    title: string;
    content: string;
    charCount: number;
    lineCount: number;
};

/** 归一化换行符并统计行数。 */
function normalizePastedText(raw: string): string {
    return raw.replace(/\r\n?/g, "\n").trim();
}

/** 判断一段粘贴文本是否应自动转为紧凑附件芯片。 */
export function shouldConvertPasteToAttachment(raw: string): boolean {
    const text = normalizePastedText(raw);
    if (!text) return false;
    if (text.length >= AGENT_LONG_TEXT_PASTE_CHARS) return true;
    const lineCount = text.split("\n").length;
    return lineCount >= AGENT_LONG_TEXT_PASTE_LINES;
}

/** 根据超长文本生成带首行摘要和统计信息的附件项。 */
export function createAgentTextAttachment(raw: string, id: string, index: number): AgentTextAttachment {
    const content = normalizePastedText(raw);
    const lines = content.split("\n");
    const firstNonEmpty = lines.find((line) => line.trim().length > 0)?.trim() ?? "";
    const compactTitle = firstNonEmpty.replace(/\s+/g, " ");
    const title = compactTitle
        ? compactTitle.length > 22
            ? `${compactTitle.slice(0, 22)}…`
            : compactTitle
        : `粘贴文本 ${index + 1}`;
    return {
        id,
        title,
        content,
        charCount: content.length,
        lineCount: lines.length,
    };
}

/** 更新单条文本附件的正文并重算标题与统计。 */
export function updateAgentTextAttachment(attachment: AgentTextAttachment, nextRaw: string): AgentTextAttachment {
    const next = createAgentTextAttachment(nextRaw, attachment.id, 0);
    return {
        ...next,
        title: next.content ? next.title : attachment.title,
    };
}

/** 将输入框正文与文本附件列表拼装为发往 Agent 的最终提示词。 */
export function composePromptWithTextAttachments(
    prompt: string,
    attachments: readonly AgentTextAttachment[],
): string {
    const trimmedPrompt = prompt.trim();
    const validAttachments = attachments.filter((item) => item.content.trim().length > 0);
    if (!validAttachments.length) return trimmedPrompt;
    const blocks = validAttachments.map(
        (item, index) => `【附加文本 ${index + 1}：${item.title}】\n${item.content}`,
    );
    return trimmedPrompt ? `${trimmedPrompt}\n\n${blocks.join("\n\n")}` : blocks.join("\n\n");
}
