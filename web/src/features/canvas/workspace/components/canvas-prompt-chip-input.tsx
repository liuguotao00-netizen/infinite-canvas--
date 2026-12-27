import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { CSSProperties, KeyboardEvent } from "react";

import { Image } from "antd";
import { Wrench } from "lucide-react";
import { canvasThemes } from "@/shared/lib/canvas-theme";


import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasAgentSkillSelection } from "@/shared/types/canvas";
import { parsePromptTokens } from "@/features/canvas/lib/canvas-prompt-tokens";
import { type CanvasResourceReference } from "../utils/canvas-resource-references";
import { MentionMenu, createReferenceChip, createSkillChip, appendReferenceChip, removeReferenceChip, referenceIdsFromEditor, serializePromptEditor, isEmptyEditorPlaceholder, serializePromptNodes, removeActiveMention, deleteAdjacentChip, textBeforeCaret, getCaretRect, placeCaretAtEnd } from "./canvas-prompt-chip-parts";

type CanvasPromptChipInputProps = {
    value: string;
    references: CanvasResourceReference[];
    onChange: (value: string) => void;
    onReferenceIdsChange?: (nodeIds: string[]) => void;
    onSubmit?: (value?: string, referenceIds?: string[]) => void;
    onPasteImage?: (file: File) => void;
    pendingReferences?: CanvasResourceReference[];
    skills?: CanvasAgentSkillSelection[];
    onSkillRemove?: (id: string, source: CanvasAgentSkillSelection["source"]) => void;
    readOnly?: boolean;
    className?: string;
    style?: CSSProperties;
    placeholder?: string;
    placeholderClassName?: string;
};

type MentionState = {
    query: string;
    rect: DOMRect | null;
};

export function CanvasPromptChipInput({ value, references, onChange, onReferenceIdsChange, onSubmit, onPasteImage, pendingReferences, skills, onSkillRemove, readOnly, className, style, placeholder, placeholderClassName }: CanvasPromptChipInputProps) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const editorRef = useRef<HTMLDivElement>(null);
    const caretRangeRef = useRef<Range | null>(null);
    const skillIconRef = useRef<SVGSVGElement>(null);
    const composingRef = useRef(false);
    const rafRef = useRef<number | null>(null);
    const blurTimerRef = useRef<number | null>(null);
    const [isComposing, setIsComposing] = useState(false);

    useEffect(() => () => {
        if (rafRef.current !== null) {
            window.cancelAnimationFrame(rafRef.current);
            rafRef.current = null;
        }
        if (blurTimerRef.current !== null) {
            window.clearTimeout(blurTimerRef.current);
            blurTimerRef.current = null;
        }
    }, []);

    const scheduleFrame = (task: () => void) => {
        if (rafRef.current !== null) window.cancelAnimationFrame(rafRef.current);
        rafRef.current = window.requestAnimationFrame(() => {
            rafRef.current = null;
            task();
        });
    };
    const lastEmittedRef = useRef(value);
    const [mention, setMention] = useState<MentionState | null>(null);
    const [activeIndex, setActiveIndex] = useState(0);
    const [imagePreview, setImagePreview] = useState<string | null>(null);
    const activeReferences = useMemo(() => references.filter((reference) => reference.active), [references]);
    const referenceByLabel = useMemo(() => new Map(activeReferences.map((reference) => [reference.label, reference])), [activeReferences]);
    const activeLabels = useMemo(() => Array.from(new Set(activeReferences.map((reference) => reference.label))).sort((left, right) => right.length - left.length), [activeReferences]);
    const tokens = useMemo(() => parsePromptTokens(value, activeLabels), [activeLabels, value]);
    const candidates = useMemo(() => {
        if (!mention) return [];
        const query = mention.query.trim().toLowerCase();
        if (!query) return activeReferences;
        return activeReferences.filter((reference) => `${reference.label} ${reference.title} ${reference.kind} ${reference.text || ""}`.toLowerCase().includes(query));
    }, [activeReferences, mention]);

    useLayoutEffect(() => {
        const editor = editorRef.current;
        if (!editor) return;
        if (document.activeElement === editor && value === lastEmittedRef.current) return;
        editor.textContent = "";
        if (skillIconRef.current) skills?.forEach((skill) => editor.append(createSkillChip(skill, theme, skillIconRef.current!), document.createTextNode("\uFEFF")));
        tokens.forEach((token) => {
            if (token.type === "text") {
                editor.append(document.createTextNode(token.value));
                return;
            }
            const reference = referenceByLabel.get(token.label.replace(/^@/, ""));
            if (reference) { const chip = createReferenceChip(reference, theme, setImagePreview); chip.dataset.refLabel = token.label; editor.append(chip); }
            else editor.append(document.createTextNode(token.label));
        });
        lastEmittedRef.current = value;
    }, [referenceByLabel, skills, theme, tokens, value]);

    useLayoutEffect(() => {
        const editor = editorRef.current;
        if (!editor) return;
        editor.querySelectorAll<HTMLElement>("[data-pending-reference='true']").forEach(removeReferenceChip);
        pendingReferences?.forEach((reference) => appendReferenceChip(editor, reference, theme, setImagePreview, true, caretRangeRef.current));
    }, [pendingReferences, theme]);

    const emitChange = (nextValue: string) => {
        lastEmittedRef.current = nextValue;
        onChange(nextValue);
        if (editorRef.current) onReferenceIdsChange?.(referenceIdsFromEditor(editorRef.current));
    };

    const commitPendingReferences = () => {
        const editor = editorRef.current;
        const pendingChips = editor?.querySelectorAll<HTMLElement>("[data-pending-reference='true']");
        pendingChips?.forEach((chip) => delete chip.dataset.pendingReference);
        const nextValue = editor ? serializePromptEditor(editor) : value;
        const referenceIds = editor ? referenceIdsFromEditor(editor) : [];
        if (pendingChips?.length) emitChange(nextValue);
        return { value: nextValue, referenceIds };
    };

    const closeMention = () => {
        setMention(null);
        setActiveIndex(0);
    };

    const syncMention = () => {
        const selection = window.getSelection();
        const range = selection?.rangeCount ? selection.getRangeAt(0) : null;
        if (range?.collapsed && editorRef.current?.contains(range.startContainer)) caretRangeRef.current = range.cloneRange();
        const text = textBeforeCaret();
        const match = /@([^\s@]*)$/.exec(text);
        if (!match || !activeReferences.length) {
            closeMention();
            return;
        }
        setMention({
            query: match[1] || "",
            rect: getCaretRect(),
        });
        setActiveIndex(0);
    };

    const syncFromEditor = () => {
        const editor = editorRef.current;
        if (!editor) return;
        if (isEmptyEditorPlaceholder(editor)) editor.replaceChildren();
        const skillKeys = new Set(Array.from(editor.querySelectorAll<HTMLElement>("[data-skill-id]")).map((chip) => `${chip.dataset.skillSource}:${chip.dataset.skillId}`));
        skills?.forEach((skill) => {
            if (!skillKeys.has(`${skill.source}:${skill.id}`)) onSkillRemove?.(skill.id, skill.source);
        });
        emitChange(serializePromptEditor(editor));
        syncMention();
    };

    const insertReference = (reference: CanvasResourceReference) => {
        const editor = editorRef.current;
        if (!editor) return;
        removeActiveMention();
        const leadingSpace = document.createTextNode(" ");
        const chip = createReferenceChip(reference, theme, setImagePreview);
        chip.dataset.refLabel = `@${reference.label}`;
        const trailingSpace = document.createTextNode(" ");
        const selection = window.getSelection();
        const range = selection?.rangeCount ? selection.getRangeAt(0) : null;
        if (range) {
            range.insertNode(trailingSpace);
            range.insertNode(chip);
            range.insertNode(leadingSpace);
            range.setStartAfter(trailingSpace);
            range.collapse(true);
            selection?.removeAllRanges();
            selection?.addRange(range);
        } else {
            editor.append(leadingSpace, chip, trailingSpace);
            placeCaretAtEnd(editor);
        }
        closeMention();
        emitChange(serializePromptEditor(editor));
    };

    const showPlaceholder = !isComposing && !value.trim() && !pendingReferences?.length && !skills?.length;

    return (
        <div className="relative w-full">
            <Wrench ref={skillIconRef} className="hidden size-3.5 shrink-0" aria-hidden />
            {showPlaceholder && placeholder ? (
                <div className={`pointer-events-none absolute left-3 top-2 text-sm leading-5 ${placeholderClassName || ""}`} style={{ color: theme.node.placeholder }}>
                    {placeholder}
                </div>
            ) : null}

            <div
                ref={editorRef}
                contentEditable={!readOnly}
                suppressContentEditableWarning
                role="textbox"
                aria-multiline="true"
                aria-readonly={readOnly}
                aria-label={placeholder}
                className={`${className || ""} overflow-y-auto whitespace-pre-wrap break-words outline-none [&_[data-pending-reference=true]]:opacity-50`}
                style={{ ...style, cursor: "text" }}
                onFocus={commitPendingReferences}
                onPointerDown={commitPendingReferences}
                onInput={(event) => {
                    if (composingRef.current) return;
                    const selection = window.getSelection();
                    const node = selection?.anchorNode;
                    // 浏览器在末行光标前保留的独立换行节点只是占位。
                    if (selection?.isCollapsed && selection.anchorOffset === 0 && node instanceof Text && node.data === "\n" && node === event.currentTarget.lastChild) node.data = "\uFEFF";
                    syncFromEditor();
                }}
                onCopy={(event) => {
                    const selection = window.getSelection();
                    if (!selection?.rangeCount) return;
                    event.preventDefault();
                    event.clipboardData.setData("text/plain", serializePromptNodes(selection.getRangeAt(0).cloneContents().childNodes).replace(/\uFEFF/g, ""));
                }}
                onPaste={(event) => {
                    const image = Array.from(event.clipboardData.files).find((file) => file.type.startsWith("image/"));
                    if (image && onPasteImage) {
                        event.preventDefault();
                        onPasteImage(image);
                        return;
                    }
                    const text = event.clipboardData.getData("text/plain");
                    if (!text) return;

                    event.preventDefault();

                    const selection = window.getSelection();
                    const range = selection?.rangeCount ? selection.getRangeAt(0) : null;
                    if (!range) return;

                    range.deleteContents();

                    const textNode = document.createTextNode(text);
                    range.insertNode(textNode);
                    range.setStartAfter(textNode);
                    range.collapse(true);
                    selection?.removeAllRanges();
                    selection?.addRange(range);

                    syncFromEditor();
                }}
                onCompositionStart={() => {
                    composingRef.current = true;
                    setIsComposing(true);
                }}
                onCompositionEnd={() => {
                    composingRef.current = false;
                    setIsComposing(false);
                    syncFromEditor();
                }}
                onKeyDown={(event: KeyboardEvent<HTMLDivElement>) => {
                    event.stopPropagation();
                    const committed = commitPendingReferences();

                    const nativeEvent = event.nativeEvent;
                    const isComposing = composingRef.current || nativeEvent.isComposing || nativeEvent.keyCode === 229;
                    if (isComposing) return;

                    if (mention && candidates.length) {
                        if (event.key === "ArrowDown") {
                            event.preventDefault();
                            setActiveIndex((index) => (index + 1) % candidates.length);
                            return;
                        }

                        if (event.key === "ArrowUp") {
                            event.preventDefault();
                            setActiveIndex((index) => (index - 1 + candidates.length) % candidates.length);
                            return;
                        }

                        if (event.key === "Enter") {
                            event.preventDefault();
                            insertReference(candidates[Math.min(activeIndex, candidates.length - 1)]);
                            return;
                        }

                        if (event.key === "Escape") {
                            event.preventDefault();
                            closeMention();
                            return;
                        }
                    }

                    const deletedChip = (event.key === "Backspace" || event.key === "Delete") ? deleteAdjacentChip(event.key) : null;
                    if (deletedChip) {
                        event.preventDefault();
                        scheduleFrame(syncFromEditor);
                        return;
                    }

                    if (event.key === "Enter" && !event.shiftKey && !event.ctrlKey && !event.metaKey && onSubmit) {
                        event.preventDefault();
                        onSubmit(committed.value, committed.referenceIds);
                        return;
                    }

                    scheduleFrame(syncMention);
                }}
                onPointerUp={() => {
                    scheduleFrame(syncMention);
                }}
                onBlur={() => {
                    if (blurTimerRef.current !== null) window.clearTimeout(blurTimerRef.current);
                    blurTimerRef.current = window.setTimeout(() => {
                        blurTimerRef.current = null;
                        closeMention();
                    }, 120);
                }}
            />

            {mention && candidates.length ? (
                <MentionMenu
                    rect={mention.rect}
                    references={candidates}
                    activeIndex={Math.min(activeIndex, candidates.length - 1)}
                    theme={theme}
                    onSelect={insertReference}
                />
            ) : null}

            {imagePreview ? (
                <Image.PreviewGroup
                    items={[{ src: imagePreview, alt: "引用图片预览" }]}
                    preview={{
                        open: true,
                        onOpenChange: (open) => {
                            if (!open) setImagePreview(null);
                        },
                    }}
                />
            ) : null}
        </div>
    );
}
