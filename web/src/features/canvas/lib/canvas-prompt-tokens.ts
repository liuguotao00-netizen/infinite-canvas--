type PromptToken =
    | { type: "text"; value: string }
    | { type: "reference"; label: string }
    | { type: "skill"; skillId: string; raw: string }
    | { type: "knowledge"; sourceId: string; raw: string };

type PromptMentionReference = {
    id: string;
    nodeId?: string;
    kind?: "image" | "video" | "audio" | "text";
    label: string;
    title?: string;
    mentionToken?: string;
    active?: boolean;
};

/** 节点 ID 形式的提示词引用令牌（如 `@[node:img-1]`）。 */
export const CONFIG_REFERENCE_PATTERN = /@\[node:([^\]]+)\]/g;

/** 句中点名技能的协议令牌（与后端 prompting.ExtractPromptSkillMentions 严格同源）。 */
const SKILL_MENTION_PATTERN = /@\[skill:([^\]\s]{1,80})\]/gu;

/** 句中点名知识库的协议令牌（与技能点名同构，序列化为 `@[knowledge:<sourceId>]`）。 */
const KNOWLEDGE_MENTION_PATTERN = /@\[knowledge:([^\]\s]{1,80})\]/gu;

/** 触发 `@` 候选菜单的正则：允许行首、空白、中英文标点或汉字后紧跟 `@`，避免误触邮箱地址（如 `a@b`）。 */
const ACTIVE_MENTION_PATTERN = /(^|[\s，。！？、；：（）()[\]【】\u4e00-\u9fa5])@([^\s@]*)$/;

/** 触发 `/` 或 `、` 技能点名菜单的正则：仅行首或空白后紧跟 `/` 或 `、` 触发，避免 URL 与路径误触。 */
const ACTIVE_SKILL_SLASH_PATTERN = /(?:^|\s)[/、]([^\s/、]*)$/;

/** 触发 `#` 知识库点名菜单的正则：仅行首或空白后紧跟 `#` 触发，避免色值与锚点 URL 误触。 */
const ACTIVE_KNOWLEDGE_HASH_PATTERN = /(?:^|\s)#([^\s#]*)$/;

/** 匹配光标前正在输入的 `@` 提及令牌，作为画布所有提示词输入框的唯一触发规则。 */
export function matchActiveMention(text: string): { query: string; tokenLength: number } | null {
    const match = ACTIVE_MENTION_PATTERN.exec(text);
    if (!match) return null;
    const query = match[2] || "";
    return { query, tokenLength: query.length + 1 };
}

/** 匹配光标前正在输入的 `/` 或 `、` 技能点名令牌。 */
export function matchActiveSkillSlash(text: string): { query: string; tokenLength: number } | null {
    const match = ACTIVE_SKILL_SLASH_PATTERN.exec(text);
    if (!match) return null;
    const query = match[1] || "";
    return { query, tokenLength: query.length + 1 };
}

/** 匹配光标前正在输入的 `#` 知识库点名令牌。 */
export function matchActiveKnowledgeHash(text: string): { query: string; tokenLength: number } | null {
    const match = ACTIVE_KNOWLEDGE_HASH_PATTERN.exec(text);
    if (!match) return null;
    const query = match[1] || "";
    return { query, tokenLength: query.length + 1 };
}

/** 格式化知识库点名协议令牌（`@[knowledge:<sourceId>]`）。 */
export function formatKnowledgeMentionToken(sourceId: string): string {
    const id = sourceId.trim();
    return id ? `@[knowledge:${id}]` : "";
}

/** 按出现顺序去重提取提示词正文中主动点名的知识库 ID（`@[knowledge:<sourceId>]`）。 */
export function extractPromptKnowledgeMentions(text: string): string[] {
    if (!text || !text.includes("@[knowledge:")) return [];
    const ids: string[] = [];
    const seen = new Set<string>();
    for (const match of text.matchAll(KNOWLEDGE_MENTION_PATTERN)) {
        const id = (match[1] || "").trim();
        if (!id || seen.has(id)) continue;
        seen.add(id);
        ids.push(id);
    }
    return ids;
}

/** 按出现顺序去重提取提示词正文中主动点名的技能 ID（`@[skill:<id>]`）。 */
export function extractSkillMentionIds(text: string): string[] {
    if (!text || !text.includes("@[skill:")) return [];
    const ids: string[] = [];
    const seen = new Set<string>();
    for (const match of text.matchAll(SKILL_MENTION_PATTERN)) {
        const id = (match[1] || "").trim();
        if (!id || seen.has(id)) continue;
        seen.add(id);
        ids.push(id);
    }
    return ids;
}

/** 标准化提示词引用键：去除首尾空白与前导 `@`，统一兼容 `图片1` 与 `@区域1` 两种写法。 */
export function stripLeadingAt(value: string): string {
    return value.trim().replace(/^@+/, "");
}

/** 格式化为带单一 `@` 前缀的引用标签文本（如 `@区域1`、`@图片1`）。 */
export function formatReferenceMentionLabel(label: string, mentionToken?: string): string {
    const key = stripLeadingAt(mentionToken || label);
    return key ? `@${key}` : label.trim();
}

/** 将提示词中可解析的 `@[node:id]` 令牌规范化为统一槽位标签（如 `@图片1`），未匹配项原样保留。 */
export function normalizeNodeIdMentions(
    value: string,
    references: ReadonlyArray<Pick<PromptMentionReference, "id" | "nodeId" | "label" | "mentionToken">>,
): string {
    if (!value || !value.includes("@[node:")) return value;
    const labelByNodeId = new Map<string, string>();
    for (const reference of references) {
        const display = formatReferenceMentionLabel(reference.label, reference.mentionToken);
        if (!display) continue;
        if (reference.nodeId) labelByNodeId.set(reference.nodeId, display);
        if (reference.id && !labelByNodeId.has(reference.id)) labelByNodeId.set(reference.id, display);
    }
    return value.replace(CONFIG_REFERENCE_PATTERN, (token, nodeId: string) => labelByNodeId.get(nodeId) ?? token);
}

/**
 * 从提示词中解析实际引用的媒体节点 ID（去重，排除纯文本引用）：
 * 同时匹配统一槽位标签（`@图片1`/`@视频1`/`@音频1`/`@区域1`）与节点 ID 令牌（`@[node:id]`），
 * 作为面板前置拦截与校验的唯一权威解析器。
 */
export function extractReferencedMediaNodeIds(
    prompt: string,
    references: ReadonlyArray<PromptMentionReference>,
): string[] {
    if (!prompt) return [];
    const activeReferences = references.filter((reference) => reference.active !== false);
    const byKey = new Map<string, PromptMentionReference>();
    const byId = new Map<string, PromptMentionReference>();
    for (const reference of activeReferences) {
        const key = stripLeadingAt(reference.mentionToken || reference.label);
        if (key && !byKey.has(key)) byKey.set(key, reference);
        if (reference.nodeId && !byId.has(reference.nodeId)) byId.set(reference.nodeId, reference);
        if (reference.id && !byId.has(reference.id)) byId.set(reference.id, reference);
    }

    const found = new Set<string>();
    const tokens = parsePromptTokens(prompt, Array.from(byKey.keys()));
    for (const token of tokens) {
        if (token.type !== "reference") continue;
        const reference = byKey.get(stripLeadingAt(token.label));
        if (!reference || reference.kind === "text") continue;
        const resolvedId = reference.nodeId || reference.id;
        if (resolvedId) found.add(resolvedId);
    }

    for (const match of prompt.matchAll(CONFIG_REFERENCE_PATTERN)) {
        const rawId = match[1];
        if (!rawId) continue;
        const reference = byId.get(rawId);
        if (reference?.kind === "text") continue;
        found.add(reference?.nodeId || reference?.id || rawId);
    }

    return Array.from(found);
}

export function parsePromptTokens(value: string, labels: string[]): PromptToken[] {
    if (!value) return [];
    const normalizedLabels = Array.from(new Set(labels.map(stripLeadingAt).filter(Boolean))).sort((left, right) => right.length - left.length);
    const hasSkillToken = value.includes("@[skill:");
    const hasKnowledgeToken = value.includes("@[knowledge:");
    if (!normalizedLabels.length && !hasSkillToken && !hasKnowledgeToken) return [{ type: "text", value }];
    // 以数字结尾的标签追加负向前瞻 `(?!\d)`，避免 `@区域10` 在仅有 `区域1` 时被错误截断。
    const parts: string[] = [
        "(@\\[skill:([^\\]\\s]{1,80})\\])",
        "(@\\[knowledge:([^\\]\\s]{1,80})\\])",
    ];
    if (normalizedLabels.length) {
        const branchPattern = normalizedLabels
            .map((label) => (/\d$/.test(label) ? `${escapeRegExp(label)}(?!\\d)` : escapeRegExp(label)))
            .join("|");
        parts.push(`@(${branchPattern})`);
    }
    const pattern = new RegExp(parts.join("|"), "gu");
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
        if (match[2]) {
            tokens.push({
                type: "skill",
                skillId: match[2],
                raw: match[0],
            });
        } else if (match[4]) {
            tokens.push({
                type: "knowledge",
                sourceId: match[4],
                raw: match[0],
            });
        } else {
            tokens.push({
                type: "reference",
                label: match[0],
            });
        }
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

/** nine_grid 工具令牌覆盖参考图比例。 */
export function nineGridToolRatio(prompt: string): string | undefined {
    if (!prompt.includes("@[tool:nine_grid:")) return undefined;
    const token = parseToolMentionTokens(prompt).find((item) => item.type === "nine_grid");
    if (!token) return undefined;
    const ratio = TOOL_PRESET_RATIOS[token.toolId];
    return ratio && ratio !== "original" ? ratio : undefined;
}

const AUTO_MENTION_PUNCTUATION = /[\s,.!?;:，。！？；：、)\]}】）]/u;

function collectReferenceAliases(reference: PromptMentionReference): string[] {
    const aliases = new Set<string>();
    const base = stripLeadingAt(reference.mentionToken || reference.label);
    if (base) {
        aliases.add(base);
        // 兼容口语简写：「图片1」同时匹配「图1」、「视频1」匹配「片1」不误伤普通词，仅开放「图N」。
        const imgMatch = /^图片(\d+)$/.exec(base);
        if (imgMatch) aliases.add(`图${imgMatch[1]}`);
    }
    const label = stripLeadingAt(reference.label);
    if (label) aliases.add(label);
    const title = reference.title?.trim() || "";
    if (title.length >= 2 && !/^@/.test(title)) {
        aliases.add(title);
    }
    return Array.from(aliases);
}

function buildUniqueAliasMap<T extends PromptMentionReference>(references: ReadonlyArray<T>): Map<string, T> {
    const seen = new Map<string, T | null>();
    for (const reference of references) {
        if (reference.active === false) continue;
        for (const alias of collectReferenceAliases(reference)) {
            if (!seen.has(alias)) {
                seen.set(alias, reference);
            } else if (seen.get(alias)?.id !== reference.id) {
                // 多个节点共享同名时视为歧义，绝不盲目替换。
                seen.set(alias, null);
            }
        }
    }
    const unique = new Map<string, T>();
    for (const [alias, ref] of seen) {
        if (ref) unique.set(alias, ref);
    }
    return unique;
}

function needsAutoMentionSeparator(nextChar: string | undefined): boolean {
    if (!nextChar) return false;
    return !AUTO_MENTION_PUNCTUATION.test(nextChar);
}

/**
 * 一键引用全文（纯域函数）：
 * 扫描正文中未带 `@` 前缀且无歧义的素材名称/序号（如 `图1`、`图片1`、唯一节点标题），
 * 跳过已有 `@...` 芯片与邮箱字符，规范替换为 `@label`。
 */
export function autoMentionCanvasResourceReferences<T extends PromptMentionReference>(
    prompt: string,
    references: ReadonlyArray<T>,
): string {
    if (!prompt || !references.length) return prompt;
    const uniqueAliases = buildUniqueAliasMap(references);
    const aliases = Array.from(uniqueAliases.keys()).sort((left, right) => right.length - left.length);
    if (!aliases.length) return prompt;

    const branch = aliases.map((alias) => (/\d$/.test(alias) ? `${escapeRegExp(alias)}(?!\\d)` : escapeRegExp(alias))).join("|");
    const matcher = new RegExp(`(^|[^A-Za-z0-9_@])(${branch})(?![A-Za-z0-9_])`, "gu");

    return prompt
        .split(/(@\[[^\]]+\]|@[^\s@,.;:!?，。；：！？、)\]}】）]+)/gu)
        .map((segment) => {
            if (segment.startsWith("@")) return segment;
            return segment.replace(matcher, (full, prefix: string, name: string, offset: number, source: string) => {
                const target = uniqueAliases.get(name);
                if (!target) return full;
                const nextChar = source[offset + full.length];
                const token = formatReferenceMentionLabel(target.label, target.mentionToken);
                const separator = needsAutoMentionSeparator(nextChar) ? " " : "";
                return `${prefix}${token}${separator}`;
            });
        })
        .join("");
}

type CanvasResourceAutoLinkMatch<T extends PromptMentionReference = PromptMentionReference> = {
    reference: T;
    matchedText: string;
    tokenLength: number;
};

/**
 * 光标前 AutoLink 匹配（供按 `Tab` 键原地转 `@` 芯片使用）：
 * 仅当光标前不处于 `@...` 输入态、且紧邻无歧义素材序号或名称时命中。
 */
export function findCanvasResourceAutoLinkMatch<T extends PromptMentionReference>(
    textBeforeCaret: string,
    references: ReadonlyArray<T>,
): CanvasResourceAutoLinkMatch<T> | null {
    if (!textBeforeCaret || !references.length) return null;
    if (/@(?:\[[^\]]*|[^\s@,.;:!?，。；：！？、)\]}】）]*)$/u.test(textBeforeCaret)) return null;
    const uniqueAliases = buildUniqueAliasMap(references);
    const aliases = Array.from(uniqueAliases.keys()).sort((left, right) => right.length - left.length);
    for (const alias of aliases) {
        if (!textBeforeCaret.endsWith(alias)) continue;
        const beforeIndex = textBeforeCaret.length - alias.length - 1;
        const prevChar = beforeIndex >= 0 ? textBeforeCaret[beforeIndex] : "";
        if (prevChar && /[A-Za-z0-9_@]/.test(prevChar)) continue;
        const reference = uniqueAliases.get(alias);
        if (!reference) continue;
        return { reference, matchedText: alias, tokenLength: alias.length };
    }
    return null;
}
