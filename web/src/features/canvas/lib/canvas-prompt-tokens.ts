type PromptToken =
    | { type: "text"; value: string }
    | { type: "reference"; label: string };

export function parsePromptTokens(value: string, labels: string[]): PromptToken[] {
    if (!labels.length) return value ? [{ type: "text", value }] : [];
    const pattern = new RegExp(`@(${labels.map(escapeRegExp).join("|")})`, "g");
    const tokens: PromptToken[] = [];
    let lastIndex = 0;
    for (const match of value.matchAll(pattern)) {
        if (match.index === undefined) continue;
        if (match.index > lastIndex) {
            tokens.push({
                type: "text",
                value: value.slice(lastIndex, match.index),
            });
        }
        tokens.push({
            type: "reference",
            label: match[0],
        });
        lastIndex = match.index + match[0].length;
    }
    if (lastIndex < value.length) {
        tokens.push({
            type: "text",
            value: value.slice(lastIndex),
        });
    }
    return tokens;
}

function escapeRegExp(value: string) {
    return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

const TOOL_MENTION_PATTERN = /@\[tool:(\w+):(\d+):([^:\]]+):([^\]]+)\]/g;

/** 预设工具（含 nine_grid/海报/四宫格等）声明的输出比例；original 表示沿用参考图比例。 */
const TOOL_PRESET_RATIOS: Record<number, string> = {
    1000090: "16:9",
    1000091: "16:9",
    80: "original",
    83: "original",
    79: "original",
    84: "original",
    87: "original",
    86: "original",
    1000089: "16:9",
    85: "16:9",
    81: "3:2",
    82: "3:2",
};

function decodeToolMentionLabel(label: string) {
    try {
        return decodeURIComponent(label);
    } catch {
        return label;
    }
}

/** 从提示词解析 @[tool:type:ID:label:icon] 令牌，按 type:id 去重。 */
export function parseToolMentionTokens(text: string): { type: string; toolId: number; label: string; icon: string }[] {
    const results: { type: string; toolId: number; label: string; icon: string }[] = [];
    const seen = new Set<string>();
    for (const match of text.matchAll(TOOL_MENTION_PATTERN)) {
        const toolId = Number(match[2]);
        if (!Number.isSafeInteger(toolId) || toolId <= 0) continue;
        const identity = `${match[1]}:${toolId}`;
        if (seen.has(identity)) continue;
        seen.add(identity);
        results.push({ type: match[1], toolId, label: decodeToolMentionLabel(match[3]), icon: match[4] });
    }
    return results;
}

/** nine_grid 工具令牌覆盖参考图比例，与影策同一预设表；original 不覆盖。 */
export function nineGridToolRatio(prompt: string): string | undefined {
    if (!prompt.includes("@[tool:nine_grid:")) return undefined;
    const token = parseToolMentionTokens(prompt).find((item) => item.type === "nine_grid");
    if (!token) return undefined;
    const ratio = TOOL_PRESET_RATIOS[token.toolId];
    return ratio && ratio !== "original" ? ratio : undefined;
}
