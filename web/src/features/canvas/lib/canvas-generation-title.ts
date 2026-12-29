import type { CanvasNodeData } from "@/shared/types/canvas";

const TITLE_MAX_LENGTH = 32;

export function buildGenerationNodeTitle(prompt: string, fallback: string) {
    const summary = prompt
        .replace(/@\[skill:[^\]]+\]/gu, "技能包")
        .replace(/@\[knowledge:[^\]]+\]/gu, "知识库")
        .replace(/@\[(?:node|asset|attachment):[^\]]*\]/gu, " ")
        .replace(/\s+/gu, " ")
        .trim();
    return summary.slice(0, TITLE_MAX_LENGTH) || fallback;
}

export function manualNodeTitle(node: CanvasNodeData | undefined) {
    if (!node?.title.trim()) return undefined;
    return node.metadata?.manualTitle === true ? node.title : undefined;
}
