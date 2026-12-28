import { useEffect, useRef } from "react";
import type { MouseEvent, PointerEvent } from "react";
import { createPortal } from "react-dom";

import { FileText, Image as ImageIcon, Music2, Video } from "lucide-react";
import { canvasThemes, CANVAS_GLASS_BACKDROP_CLASS } from "@/shared/lib/canvas-theme";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { resolveResourceDisplayUrl } from "@/shared/api/resource-access";
import type { CanvasAgentSkillSelection } from "@/shared/types/canvas";
import { canvasSkillMentionToken, type CanvasResourceReference } from "../utils/canvas-resource-references";
import { CanvasVideoPosterThumb } from "./canvas-video-poster-thumb";

/** 提示词芯片输入框的 DOM 序列化、提及菜单与参考资源预览辅助。 */
export function MentionMenu({
    rect,
    references,
    activeIndex,
    theme,
    onSelect,
}: {
    rect: DOMRect | null;
    references: CanvasResourceReference[];
    activeIndex: number;
    theme: (typeof canvasThemes)[keyof typeof canvasThemes];
    onSelect: (reference: CanvasResourceReference) => void;
}) {
    const selectedRef = useRef(false);
    const activeItemRef = useRef<HTMLButtonElement | null>(null);

    useEffect(() => {
        activeItemRef.current?.scrollIntoView({ block: "nearest" });
    }, [activeIndex, references]);

    const selectReference = (reference: CanvasResourceReference) => {
        if (selectedRef.current) return;
        selectedRef.current = true;
        onSelect(reference);
    };
    const stopCanvasInteraction = (event: PointerEvent | MouseEvent) => {
        event.stopPropagation();
    };
    const menuWidth = 256;
    const maxMenuHeight = 224;
    const menuHeight = Math.min(maxMenuHeight, references.length * 48 + 8);
    const gap = 6;
    const anchor = rect || new DOMRect(16, 16, 0, 0);
    const left = clamp(anchor.left, 8, window.innerWidth - menuWidth - 8);
    const showAbove = anchor.bottom + gap + menuHeight > window.innerHeight && anchor.top - gap - menuHeight >= 8;
    const top = clamp(showAbove ? anchor.top - gap - menuHeight : anchor.bottom + gap, 8, window.innerHeight - menuHeight - 8);

    return createPortal(
        <div
            data-canvas-resource-mention-menu="true"
            className={`fixed z-[1100] max-h-56 w-64 overflow-y-auto rounded-xl border p-1 shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
            style={{
                left,
                top,
                background: theme.toolbar.glass,
                borderColor: theme.toolbar.glassBorder,
                color: theme.node.text,
            }}
            onPointerDown={stopCanvasInteraction}
            onMouseDown={stopCanvasInteraction}
            onClick={(event) => {
                event.stopPropagation();
            }}
        >
            {references.map((reference, index) => (
                <button
                    key={reference.id}
                    ref={index === activeIndex ? activeItemRef : undefined}
                    type="button"
                    className="flex w-full min-w-0 items-center gap-2 rounded-lg px-2 py-1.5 text-left text-xs transition"
                    style={{
                        background: index === activeIndex ? theme.toolbar.activeBg : "transparent",
                        color: index === activeIndex ? theme.toolbar.activeText : theme.node.text,
                    }}
                    onPointerDown={(event) => {
                        event.preventDefault();
                        event.stopPropagation();
                        selectReference(reference);
                    }}
                    onClick={(event) => {
                        event.preventDefault();
                        event.stopPropagation();
                        selectReference(reference);
                    }}
                >
                    <ReferencePreview reference={reference} />

                    <span className="min-w-0 flex-1">
                        <span className="block font-medium">{reference.label}</span>
                        <span className="block truncate opacity-65">{reference.text || reference.title}</span>
                    </span>
                </button>
            ))}
        </div>,
        document.body,
    );
}

function ReferencePreview({ reference }: { reference: CanvasResourceReference }) {
    const previewUrl = useResourceAccessUrl(reference.storageKey, reference.previewUrl, {
        variant: "original",
        enabled: reference.kind === "image",
    });
    if (reference.kind === "image" && previewUrl) {
        return <img src={previewUrl} alt="" className="size-9 shrink-0 rounded-md object-cover" />;
    }
    if (reference.kind === "video") {
        return (
            <CanvasVideoPosterThumb
                storageKey={reference.storageKey}
                fallbackUrl={reference.previewUrl}
                alt=""
                className="size-9 shrink-0 rounded-md bg-black object-cover"
                fallbackIcon={
                    <span className="grid size-9 shrink-0 place-items-center rounded-md bg-black/10">
                        <Video className="size-4" />
                    </span>
                }
            />
        );
    }
    const Icon = reference.kind === "audio" ? Music2 : reference.kind === "image" ? ImageIcon : FileText;
    return (
        <span className="grid size-9 shrink-0 place-items-center rounded-md bg-black/10">
            <Icon className="size-4" />
        </span>
    );
}

export function createReferenceChip(
    reference: CanvasResourceReference,
    theme: (typeof canvasThemes)[keyof typeof canvasThemes],
    onImagePreview: (url: string) => void,
) {
    const wrapper = document.createElement("span");
    wrapper.contentEditable = "false";
    wrapper.dataset.refLabel = `@${reference.label}`;
    wrapper.dataset.refNodeId = reference.nodeId;
    if (reference.kind === "image" && reference.previewUrl) {
        const image = document.createElement("img");
        let previewUrl = reference.previewUrl;
        image.src = previewUrl;
        image.alt = reference.title;
        image.className = "size-6 rounded object-cover";
        wrapper.className = "mx-px inline-flex size-6 items-center justify-center overflow-hidden rounded align-middle";
        wrapper.appendChild(image);
        if (reference.storageKey) {
            void resolveResourceDisplayUrl(reference.storageKey, previewUrl)
                .then((resolved) => {
                    if (!resolved || resolved === previewUrl) return;
                    previewUrl = resolved;
                    if (image.isConnected) image.src = resolved;
                })
                .catch(() => undefined);
        }
        wrapper.addEventListener("click", (event) => {
            event.preventDefault();
            event.stopPropagation();
            onImagePreview(previewUrl);
        });
        return wrapper;
    }

    wrapper.className = "mx-px inline-flex h-6 max-w-40 items-center justify-center overflow-hidden rounded-md border px-1 text-xs leading-none align-middle";
    wrapper.style.background = theme.toolbar.panel;
    wrapper.style.borderColor = theme.node.stroke;
    wrapper.style.color = theme.node.text;
    wrapper.title = reference.text || reference.title;
    const text = document.createElement("span");
    text.className = "block truncate";
    text.textContent = reference.kind === "text" ? reference.text || reference.title : reference.label;
    wrapper.appendChild(text);
    return wrapper;
}

export function createSkillChip(skill: CanvasAgentSkillSelection, theme: (typeof canvasThemes)[keyof typeof canvasThemes], wrenchIcon: SVGSVGElement) {
    const wrapper = document.createElement("span");
    wrapper.contentEditable = "false";
    wrapper.dataset.skillId = skill.id;
    wrapper.dataset.skillSource = skill.source;
    wrapper.className = "mx-px inline-flex h-6 max-w-48 items-center gap-1 overflow-hidden rounded-md border px-1.5 text-xs font-medium leading-none align-middle";
    wrapper.style.background = theme.toolbar.panel;
    wrapper.style.borderColor = theme.node.stroke;
    wrapper.style.color = theme.node.text;
    wrapper.title = skill.name;
    const icon = wrenchIcon.cloneNode(true) as SVGSVGElement;
    icon.classList.remove("hidden");
    const text = document.createElement("span");
    text.className = "block truncate";
    text.textContent = skill.name;
    wrapper.append(icon, text);
    return wrapper;
}

export function appendReferenceChip(
    editor: HTMLElement,
    reference: CanvasResourceReference,
    theme: (typeof canvasThemes)[keyof typeof canvasThemes],
    onImagePreview: (url: string) => void,
    pending = false,
    caret?: Range | null,
) {
    const chip = createReferenceChip(reference, theme, onImagePreview);
    if (pending) chip.dataset.pendingReference = "true";
    if (caret && editor.contains(caret.startContainer)) {
        const trailingSpace = document.createTextNode(" ");
        caret.insertNode(trailingSpace);
        trailingSpace.before(" ", chip);
        caret.setStartAfter(trailingSpace);
        caret.collapse(true);
        return;
    }
    let line = editor;
    while (true) {
        let last = line.lastChild;
        while (last?.nodeType === Node.TEXT_NODE && !last.textContent) last = last.previousSibling;
        if (last instanceof HTMLElement && (last.tagName === "DIV" || last.tagName === "P")) {
            line = last;
            continue;
        }
        if (last instanceof HTMLBRElement) last.remove();
        break;
    }
    line.append(document.createTextNode(" "), chip, document.createTextNode(" "));
    editor.scrollTop = editor.scrollHeight;
}

export function removeReferenceChip(chip: HTMLElement) {
    const parent = chip.parentElement;
    const previousSibling = chip.previousSibling;
    const nextSibling = chip.nextSibling;
    if (previousSibling?.nodeType === Node.TEXT_NODE) previousSibling.textContent = (previousSibling.textContent || "").replace(/[ \u00A0]$/, "");
    if (nextSibling?.nodeType === Node.TEXT_NODE) nextSibling.textContent = (nextSibling.textContent || "").replace(/^[ \u00A0]/, "");
    chip.remove();
    parent?.normalize();
}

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
    // BR 延后到下一段行内内容再输出，块边界负责换行并丢弃行末占位 BR。
    nodes.forEach((node) => {
        const element = node instanceof HTMLElement ? node : null;
        const skillId = element?.dataset.skillId;
        const text = node.nodeType === Node.TEXT_NODE ? node.textContent || "" : skillId ? canvasSkillMentionToken(skillId) : element?.dataset.refLabel;
        const block = element?.tagName === "DIV" || element?.tagName === "P";
        const br = element?.tagName === "BR";
        if (!text && !block && !br && !skillId) {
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

export function removeActiveMention() {
    const selection = window.getSelection();
    if (!selection?.rangeCount) return;
    const range = selection.getRangeAt(0);
    const text = textBeforeCaret();
    const match = /@([^\s@]*)$/.exec(text);
    if (!match) return;
    range.setStart(range.startContainer, Math.max(0, range.startOffset - (match[1] || "").length - 1));
    range.deleteContents();
}

export function deleteAdjacentChip(key: string) {
    const selection = window.getSelection();
    if (!selection?.rangeCount || !selection.isCollapsed) return false;
    const range = selection.getRangeAt(0);
    const target = adjacentReferenceNode(range, key);
    if (!target) return false;
    target.parentNode?.normalize();
    const previousSibling = target.previousSibling;
    const nextSibling = target.nextSibling;
    if (previousSibling?.nodeType === Node.TEXT_NODE) previousSibling.textContent = (previousSibling.textContent || "").replace(/[ \u00A0]$/, "");
    if (nextSibling?.nodeType === Node.TEXT_NODE) nextSibling.textContent = (nextSibling.textContent || "").replace(/^[ \u00A0]/, "");
    const nextCaretNode = document.createTextNode("");
    target.replaceWith(nextCaretNode);
    range.setStart(nextCaretNode, 0);
    range.collapse(true);
    selection.removeAllRanges();
    selection.addRange(range);
    return true;
}

function adjacentReferenceNode(range: Range, key: string) {
    const container = range.startContainer;
    const offset = range.startOffset;
    const previous = key === "Backspace";
    if (container.nodeType === Node.TEXT_NODE) {
        const text = container.textContent || "";
        if ((previous && offset > 0) || (!previous && offset < text.length)) return null;
        return findReferenceSibling(container, previous);
    }
    const children = Array.from(container.childNodes);
    return findReferenceSibling(children[previous ? offset - 1 : offset] || container, previous, true);
}

function findReferenceSibling(node: Node, previous: boolean, includeSelf = false): HTMLElement | null {
    let current: Node | null = includeSelf ? node : previous ? node.previousSibling : node.nextSibling;
    while (current && current.nodeType === Node.TEXT_NODE && !(current.textContent || "").trim()) {
        current = previous ? current.previousSibling : current.nextSibling;
    }
    return current instanceof HTMLElement && (current.dataset.refLabel || current.dataset.skillId) ? current : null;
}

export function textBeforeCaret() {
    const selection = window.getSelection();
    if (!selection?.rangeCount) return "";
    const range = selection.getRangeAt(0).cloneRange();
    const editor = closestPromptEditor(range.startContainer);
    if (!editor) return "";
    range.setStart(editor, 0);
    return range.toString();
}

export function getCaretRect(): DOMRect | null {
    const selection = window.getSelection();
    if (!selection?.rangeCount) return null;
    const range = selection.getRangeAt(0).cloneRange();
    range.collapse(true);
    const rect = range.getBoundingClientRect();
    if (rect.width || rect.height || rect.left || rect.top) return rect;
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
    const selection = window.getSelection();
    selection?.removeAllRanges();
    selection?.addRange(range);
}

function clamp(value: number, min: number, max: number) {
    if (max < min) return min;
    return Math.min(Math.max(value, min), max);
}
