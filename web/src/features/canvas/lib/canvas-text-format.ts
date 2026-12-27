import type { CanvasNodeData } from "@/shared/types/canvas";

/** 文本节点统一用 type=text，Markdown 与纯文本只靠展示格式区分。 */
export function isMarkdownText(node: CanvasNodeData | null | undefined) {
    return node?.metadata?.textFormat === "markdown";
}

/** 解析文本节点正文；正文直接取 metadata.content。 */
export function resolveCanvasTextContent(node: CanvasNodeData | null | undefined) {
    return node?.metadata?.content || "";
}
