import { matchActiveMention, matchActiveSkillSlash } from "@/features/canvas/lib/canvas-prompt-tokens";

export function referenceIdsFromEditor(editor: HTMLElement) {
    return Array.from(new Set(Array.from(editor.querySelectorAll<HTMLElement>("[data-ref-node-id]")).map((chip) => chip.dataset.refNodeId).filter((id): id is string => Boolean(id))));
}

export function serializePromptEditor(editor: HTMLElement) {
    return serializePromptNodes(editor.childNodes).replace(/\uFEFF/g, "");
}

export function isEmptyEditorPlaceholder(editor: HTMLElement) {
    if (editor.childNodes.length !== 1) return false;
    const child = editor.firstChild;
    if (!(child instanceof HTMLElement)) return false;
    if (child.tagName === "BR") return true;
    return (child.tagName === "DIV" || child.tagName === "P")
        && child.childNodes.length <= 1
        && (!child.firstChild || child.firstChild instanceof HTMLBRElement);
}

export function serializePromptNodes(nodes: NodeListOf<ChildNode>, state = { text: "", emptyLine: true, pendingBr: false }, group = { hasContent: false, afterBlock: false }) {
    // BR 延后到下一段行内内容再输出，块边界负责换行并丢弃行末占位 BR；末尾撑行哨兵 BR 始终忽略；
    // 句中主动点名的 Skill / Knowledge 芯片分别序列化为 `@[skill:<id>]` / `@[knowledge:<id>]`。
    nodes.forEach((node) => {
        const element = node instanceof HTMLElement ? node : null;
        if (element?.dataset.trailingBr === "true") return;
        const skillMentionId = element?.dataset.skillMentionId;
        const knowledgeMentionId = element?.dataset.knowledgeMentionId;
        const text = node.nodeType === Node.TEXT_NODE
            ? node.textContent || ""
            : skillMentionId
                ? `@[skill:${skillMentionId}]`
                : knowledgeMentionId
                    ? `@[knowledge:${knowledgeMentionId}]`
                    : element?.dataset.refLabel;
        const block = element?.tagName === "DIV" || element?.tagName === "P";
        const br = element?.tagName === "BR";
        if (!text && !block && !br) {
            if (element) serializePromptNodes(element.childNodes, state, group);
            return;
        }
        if (block || group.afterBlock) {
            if (group.hasContent && (state.emptyLine || !state.text.endsWith("\n"))) state.text += "\n";
            state.pendingBr = false;
            state.emptyLine = true;
            group.afterBlock = false;
        }
        if (block) {
            serializePromptNodes(element!.childNodes, state);
            state.pendingBr = false;
            group.afterBlock = true;
        } else {
            if (state.pendingBr) {
                state.text += "\n";
                state.emptyLine = true;
            }
            state.pendingBr = br;
            if (text) {
                state.text += text;
                state.emptyLine = false;
            }
        }
        group.hasContent = true;
    });
    return state.text;
}

/** 清理不再位于行尾的撑行哨兵 `<br data-trailing-br="true">`，保持 DOM 整洁。 */
export function cleanupStaleTrailingBreaks(editor: HTMLElement) {
    const sentinels = Array.from(editor.querySelectorAll<HTMLBRElement>("br[data-trailing-br='true']"));
    for (const sentinel of sentinels) {
        if (sentinel !== editor.lastChild) sentinel.remove();
    }
}

/** 在当前光标处无损插入一个 `\n` 换行节点；若处于编辑器末尾，附带撑行哨兵 BR 确保新行可见且序列化零多余空行。 */
export function insertPromptLineBreak(editor: HTMLElement) {
    const selection = window.getSelection();
    let range = selection?.rangeCount ? selection.getRangeAt(0) : null;
    if (!range || !editor.contains(range.startContainer)) {
        placeCaretAtEnd(editor);
        range = selection?.rangeCount ? selection.getRangeAt(0) : null;
    }
    if (!range) return;

    range.deleteContents();
    const newlineNode = document.createTextNode("\n");
    range.insertNode(newlineNode);
    range.setStartAfter(newlineNode);
    range.collapse(true);

    // 若换行节点后已无任何有效内容，补一颗 data-trailing-br="true" 撑开可视空行高度。
    const hasFollowingContent = hasVisibleContentAfter(newlineNode, editor);
    if (!hasFollowingContent) {
        cleanupStaleTrailingBreaks(editor);
        if (!(newlineNode.nextSibling instanceof HTMLBRElement && newlineNode.nextSibling.dataset.trailingBr === "true")) {
            const sentinel = document.createElement("br");
            sentinel.dataset.trailingBr = "true";
            newlineNode.after(sentinel);
        }
    }

    selection?.removeAllRanges();
    selection?.addRange(range);
}

function hasVisibleContentAfter(node: Node, boundary: HTMLElement): boolean {
    let current: Node | null = node;
    while (current && current !== boundary) {
        let sibling = current.nextSibling;
        while (sibling) {
            if (sibling instanceof HTMLBRElement && sibling.dataset.trailingBr === "true") {
                sibling = sibling.nextSibling;
                continue;
            }
            if (sibling.nodeType === Node.TEXT_NODE) {
                if ((sibling.textContent || "").replace(/\uFEFF/g, "").length > 0) return true;
            } else {
                return true;
            }
            sibling = sibling.nextSibling;
        }
        current = current.parentNode;
    }
    return false;
}

/** 从当前光标向前删除指定数量的可编辑字符（遇到原子芯片立即停止）。 */
export function deleteCharsBeforeCaret(length: number, editor?: HTMLElement | null) {
    if (length <= 0) return;
    const selection = window.getSelection();
    if (!selection?.rangeCount) return;
    const range = selection.getRangeAt(0);
    let remaining = length;
    if (range.startContainer.nodeType === Node.TEXT_NODE) {
        const textNode = range.startContainer as Text;
        const cut = Math.min(range.startOffset, remaining);
        if (cut > 0) {
            range.setStart(textNode, range.startOffset - cut);
            range.deleteContents();
            remaining -= cut;
        }
    }

    // 处理光标位于元素边界或目标文本跨越多个相邻文本节点的边缘情况（遇到原子芯片立即停止）。
    let guard = 0;
    while (remaining > 0 && guard++ < 32) {
        const prevText = findPreviousEditableTextNode(range, editor || closestPromptEditor(range.startContainer));
        if (!prevText) break;
        const value = prevText.data;
        const cut = Math.min(value.length, remaining);
        prevText.deleteData(value.length - cut, cut);
        remaining -= cut;
        if (!prevText.data.length) prevText.remove();
    }
}

export function removeActiveMention(editor?: HTMLElement | null) {
    const active = matchActiveMention(textBeforeCaret());
    if (!active) return;
    deleteCharsBeforeCaret(active.tokenLength, editor);
}

export function removeActiveSkillSlash(editor?: HTMLElement | null) {
    const active = matchActiveSkillSlash(textBeforeCaret());
    if (!active) return;
    deleteCharsBeforeCaret(active.tokenLength, editor);
}

function findPreviousEditableTextNode(range: Range, boundary: Element | null): Text | null {
    const container = range.startContainer;
    let current: Node | null =
        container.nodeType === Node.TEXT_NODE
            ? container.previousSibling
            : container.childNodes[range.startOffset - 1] || null;

    while (current) {
        if (current instanceof HTMLElement && (current.dataset.refLabel || current.dataset.skillMentionId || current.dataset.knowledgeMentionId)) return null;
        if (current.nodeType === Node.TEXT_NODE) {
            const textNode = current as Text;
            if (textNode.data.length > 0) return textNode;
            current = current.previousSibling;
            continue;
        }
        if (current instanceof HTMLElement && (current.tagName === "BR" || current.tagName === "DIV" || current.tagName === "P")) {
            return null;
        }
        current = current.lastChild || current.previousSibling;
    }
    if (boundary && container !== boundary && container.parentNode && container.parentNode !== boundary) {
        const parentRange = document.createRange();
        parentRange.setStartBefore(container);
        return findPreviousEditableTextNode(parentRange, boundary);
    }
    return null;
}

/**
 * 提取光标之前的可编辑文本用于 `@` 提及判定：
 * 原子芯片（`[data-ref-label]` / `[data-skill-id]`）按词边界空格处理，不展开芯片内部 `@区域1` 文字，
 * 避免光标紧贴芯片后方时误触发菜单，并允许在芯片后直接键入 `@` 触发新提及。
 */
export function textBeforeCaret() {
    const selection = window.getSelection();
    if (!selection?.rangeCount) return "";
    const range = selection.getRangeAt(0).cloneRange();
    const editor = closestPromptEditor(range.startContainer);
    if (!editor) return "";
    range.setStart(editor, 0);
    return extractEditableMentionText(range.cloneContents().childNodes).replace(/\uFEFF/g, "");
}

function extractEditableMentionText(nodes: NodeListOf<ChildNode>): string {
    let result = "";
    nodes.forEach((node) => {
        if (node.nodeType === Node.TEXT_NODE) {
            result += node.textContent || "";
            return;
        }
        if (!(node instanceof HTMLElement)) return;
        if (node.dataset.trailingBr === "true") return;
        if (node.dataset.refLabel || node.dataset.skillMentionId || node.dataset.knowledgeMentionId) {
            result += " ";
            return;
        }
        if (node.tagName === "BR") {
            result += "\n";
            return;
        }
        if (node.tagName === "DIV" || node.tagName === "P") {
            if (result && !result.endsWith("\n")) result += "\n";
            result += extractEditableMentionText(node.childNodes);
            return;
        }
        result += extractEditableMentionText(node.childNodes);
    });
    return result;
}

export function getCaretRect(): DOMRect | null {
    const selection = window.getSelection();
    if (!selection?.rangeCount) return null;
    const range = selection.getRangeAt(0).cloneRange();
    range.collapse(true);
    const rect = typeof range.getBoundingClientRect === "function" ? range.getBoundingClientRect() : null;
    if (rect && (rect.width || rect.height || rect.left || rect.top)) return rect;
    const editor = closestPromptEditor(range.startContainer);
    return editor?.getBoundingClientRect() || null;
}

function closestPromptEditor(node: Node) {
    const element = node instanceof Element ? node : node.parentElement;
    return element?.closest("[contenteditable='true']") || null;
}

export function placeCaretAtEnd(element: HTMLElement) {
    const range = document.createRange();
    range.selectNodeContents(element);
    range.collapse(false);
    // 若末尾为撑行哨兵 BR，将光标落在 BR 之前确保新输入位于新行内。
    if (element.lastChild instanceof HTMLBRElement && element.lastChild.dataset.trailingBr === "true") {
        range.setStartBefore(element.lastChild);
        range.collapse(true);
    }
    const selection = window.getSelection();
    selection?.removeAllRanges();
    selection?.addRange(range);
}
