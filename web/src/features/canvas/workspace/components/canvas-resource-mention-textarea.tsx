import { forwardRef, useEffect, useMemo, useRef, useState } from "react";
import type { TextareaHTMLAttributes } from "react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { formatReferenceMentionLabel, matchActiveMention } from "@/features/canvas/lib/canvas-prompt-tokens";
import { observeCanvasEditorWheelZoom } from "@/features/canvas/viewport/browser";
import type { CanvasResourceReference } from "../utils/canvas-resource-references";
import { MentionMenu } from "../shared/canvas-prompt-chip-parts";

type MentionState = {
    start: number;
    query: string;
    rect: DOMRect | null;
};

type Props = Omit<TextareaHTMLAttributes<HTMLTextAreaElement>, "onChange" | "value"> & {
    value: string;
    references: CanvasResourceReference[];
    onChange: (value: string) => void;
};

/** 文本节点原位纯文本编辑框：保留原生 textarea 选区/光标能力，并复用统一 `@` 触发规则与权威 MentionMenu。 */
export const CanvasResourceMentionTextarea = forwardRef<HTMLTextAreaElement, Props>(function CanvasResourceMentionTextarea(
    { value, references, onChange, onKeyDown, className, style, ...props },
    forwardedRef,
) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const textareaRef = useRef<HTMLTextAreaElement | null>(null);
    const rafRef = useRef<number | null>(null);
    const blurTimerRef = useRef<number | null>(null);
    const [mention, setMention] = useState<MentionState | null>(null);
    const [activeIndex, setActiveIndex] = useState(0);

    useEffect(() => {
        const container = textareaRef.current;
        if (container) return observeCanvasEditorWheelZoom(container);
    }, []);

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

    const activeReferences = useMemo(() => references.filter((item) => item.active), [references]);
    const candidates = useMemo(() => {
        if (!mention) return [];
        const query = mention.query.trim().toLowerCase();
        if (!query) return activeReferences;
        return activeReferences.filter((item) =>
            `${item.label} ${item.mentionToken || ""} ${item.title} ${item.kind} ${item.text || ""}`.toLowerCase().includes(query),
        );
    }, [activeReferences, mention]);

    const scheduleFrame = (task: () => void) => {
        if (rafRef.current !== null) window.cancelAnimationFrame(rafRef.current);
        rafRef.current = window.requestAnimationFrame(() => {
            rafRef.current = null;
            task();
        });
    };

    const closeMention = () => {
        setMention(null);
        setActiveIndex(0);
    };

    const syncMention = (nextValue: string, cursor: number) => {
        const active = matchActiveMention(nextValue.slice(0, cursor));
        if (!active || !activeReferences.length) {
            closeMention();
            return;
        }
        setMention({
            start: cursor - active.tokenLength,
            query: active.query,
            rect: textareaRef.current?.getBoundingClientRect() ?? null,
        });
        setActiveIndex(0);
    };

    const insertReference = (reference: CanvasResourceReference) => {
        if (!mention) return;
        if (blurTimerRef.current !== null) {
            window.clearTimeout(blurTimerRef.current);
            blurTimerRef.current = null;
        }
        const textarea = textareaRef.current;
        const end = textarea?.selectionStart ?? value.length;
        const insertText = `${formatReferenceMentionLabel(reference.label, reference.mentionToken)} `;
        const next = `${value.slice(0, mention.start)}${insertText}${value.slice(end)}`;
        const nextCursor = mention.start + insertText.length;
        closeMention();
        onChange(next);
        scheduleFrame(() => {
            textareaRef.current?.focus();
            textareaRef.current?.setSelectionRange(nextCursor, nextCursor);
        });
    };

    return (
        <div className="relative h-full w-full">
            <textarea
                {...props}
                ref={(node) => {
                    textareaRef.current = node;
                    if (typeof forwardedRef === "function") forwardedRef(node);
                    else if (forwardedRef) forwardedRef.current = node;
                }}
                value={value}
                className={className}
                style={style}
                onChange={(event) => {
                    const next = event.target.value;
                    onChange(next);
                    syncMention(next, event.target.selectionStart);
                }}
                onKeyDown={(event) => {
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
                    onKeyDown?.(event);
                }}
                onBlur={(event) => {
                    if (blurTimerRef.current !== null) window.clearTimeout(blurTimerRef.current);
                    blurTimerRef.current = window.setTimeout(() => {
                        blurTimerRef.current = null;
                        closeMention();
                    }, 120);
                    props.onBlur?.(event);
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
        </div>
    );
});
