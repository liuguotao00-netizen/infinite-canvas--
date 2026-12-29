import { useEffect, useRef } from "react";
import type { MouseEvent, PointerEvent } from "react";
import { createPortal } from "react-dom";
import { BookOpen } from "lucide-react";

import { canvasThemes, CANVAS_GLASS_BACKDROP_CLASS } from "@/shared/lib/canvas-theme";
import { matchActiveKnowledgeHash } from "@/features/canvas/lib/canvas-prompt-tokens";
import { deleteCharsBeforeCaret, textBeforeCaret } from "./canvas-prompt-chip-parts";

type CanvasThemeTokens = (typeof canvasThemes)[keyof typeof canvasThemes];

export type KnowledgeHashCandidate = {
    id: string;
    name: string;
    description?: string;
    entryCount?: number;
};

function clamp(value: number, min: number, max: number) {
    if (max < min) return min;
    return Math.min(Math.max(value, min), max);
}

/** 句中 `#` 触发的私有知识库点名浮层（与 `/` 技能菜单同构，遵循浅/深色画布主题）。 */
export function KnowledgeHashMenu({
    rect,
    sources,
    activeIndex,
    theme,
    onSelect,
}: {
    rect: DOMRect | null;
    sources: KnowledgeHashCandidate[];
    activeIndex: number;
    theme: CanvasThemeTokens;
    onSelect: (source: KnowledgeHashCandidate) => void;
}) {
    const selectedRef = useRef(false);
    const activeItemRef = useRef<HTMLButtonElement | null>(null);
    const isDark = theme.canvas.background === canvasThemes.dark.canvas.background;

    useEffect(() => {
        activeItemRef.current?.scrollIntoView?.({ block: "nearest" });
    }, [activeIndex, sources]);

    const selectSource = (source: KnowledgeHashCandidate) => {
        if (selectedRef.current) return;
        selectedRef.current = true;
        onSelect(source);
    };
    const stopCanvasInteraction = (event: PointerEvent | MouseEvent) => {
        event.stopPropagation();
    };

    const menuWidth = 312;
    const maxListHeight = 228;
    const footerHeight = 29;
    const menuHeight = Math.min(maxListHeight, Math.max(1, sources.length) * 44 + 12) + footerHeight;
    const gap = 6;
    const anchor = rect || { left: 16, top: 16, right: 16, bottom: 16, width: 0, height: 0 };
    const left = clamp(anchor.left, 8, window.innerWidth - menuWidth - 8);
    const showAbove = anchor.bottom + gap + menuHeight > window.innerHeight && anchor.top - gap - menuHeight >= 8;
    const top = clamp(showAbove ? anchor.top - gap - menuHeight : anchor.bottom + gap, 8, window.innerHeight - menuHeight - 8);
    const borderColor = isDark ? "rgba(255, 255, 255, 0.10)" : "rgba(24, 24, 27, 0.10)";

    return createPortal(
        <div
            data-canvas-knowledge-hash-menu="true"
            className={`fixed z-[1300] w-[312px] overflow-hidden rounded-[14px] border shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
            style={{
                left,
                top,
                background: isDark ? "rgba(24, 24, 27, 0.94)" : "rgba(255, 255, 255, 0.95)",
                borderColor,
                color: theme.node.text,
                boxShadow: isDark
                    ? "0 24px 56px rgba(0, 0, 0, 0.58), 0 2px 10px rgba(0, 0, 0, 0.34)"
                    : "0 18px 46px rgba(15, 23, 42, 0.12), 0 2px 8px rgba(15, 23, 42, 0.05)",
            }}
            onPointerDown={stopCanvasInteraction}
            onMouseDown={stopCanvasInteraction}
            onClick={(event) => event.stopPropagation()}
        >
            <div className="flex max-h-[228px] flex-col gap-0.5 overflow-y-auto p-1.5">
                {sources.map((source, index) => {
                    const active = index === activeIndex;
                    return (
                        <button
                            key={source.id}
                            ref={active ? activeItemRef : undefined}
                            type="button"
                            className="flex w-full min-w-0 shrink-0 cursor-pointer items-center gap-2 rounded-[9px] px-2 py-1.5 text-left transition-colors hover:bg-black/[0.055] dark:hover:bg-white/[0.065]"
                            style={{
                                background: active
                                    ? isDark
                                        ? "rgba(255, 255, 255, 0.095)"
                                        : "rgba(24, 24, 27, 0.075)"
                                    : undefined,
                                color: theme.node.text,
                            }}
                            onPointerDown={(event) => {
                                event.preventDefault();
                                event.stopPropagation();
                                selectSource(source);
                            }}
                            onClick={(event) => {
                                event.preventDefault();
                                event.stopPropagation();
                                selectSource(source);
                            }}
                        >
                            <span
                                className="grid size-6 shrink-0 place-items-center rounded-[6px]"
                                style={{
                                    background: isDark ? "rgba(96, 165, 250, 0.16)" : "rgba(37, 99, 235, 0.085)",
                                    color: isDark ? "#93c5fd" : "#1d4ed8",
                                }}
                            >
                                <BookOpen className="size-3.5" />
                            </span>
                            <span className="min-w-0 flex-1">
                                <span className="flex items-center gap-1.5">
                                    <span className="truncate text-xs font-semibold">{source.name}</span>
                                    {typeof source.entryCount === "number" ? (
                                        <span className="shrink-0 text-[10px] tabular-nums" style={{ color: theme.node.faint }}>
                                            {source.entryCount} 条
                                        </span>
                                    ) : null}
                                </span>
                                {source.description ? (
                                    <span className="block truncate text-[11px]" style={{ color: theme.node.muted }}>
                                        {source.description}
                                    </span>
                                ) : null}
                            </span>
                        </button>
                    );
                })}
            </div>
            <div
                className="flex items-center justify-between border-t px-2.5 py-1.5 text-[10.5px]"
                style={{
                    borderColor,
                    background: isDark ? "rgba(255, 255, 255, 0.025)" : "rgba(24, 24, 27, 0.025)",
                    color: theme.node.faint,
                }}
            >
                <span>点名我的知识库</span>
                <span>↑↓ 选择 · ↵ 插入</span>
            </div>
        </div>,
        document.body,
    );
}

type KnowledgeChipOptions = {
    description?: string;
    onRemove?: (chip: HTMLElement) => void;
};

/** 创建内联知识库点名芯片：渲染 `# 名称`（未知源兜底「知识库」，绝不露出裸 ID），序列化回写 `@[knowledge:<sourceId>]`。 */
export function createKnowledgeChip(
    sourceId: string,
    sourceName: string,
    theme: CanvasThemeTokens,
    options?: KnowledgeChipOptions,
) {
    const isDark = theme.canvas.background === canvasThemes.dark.canvas.background;
    const displayName = sourceName.trim() || "知识库";
    const wrapper = document.createElement("span");
    wrapper.contentEditable = "false";
    wrapper.dataset.knowledgeMentionId = sourceId;
    wrapper.dataset.canvasKnowledgeChip = "true";
    wrapper.className = "group/knowledge-chip mx-0.5 inline-flex max-w-48 select-none items-center gap-1 rounded-md border px-1.5 py-0.5 text-xs font-medium leading-none align-middle transition-colors";
    wrapper.style.background = isDark ? "rgba(96, 165, 250, 0.14)" : "rgba(37, 99, 235, 0.085)";
    wrapper.style.borderColor = isDark ? "rgba(96, 165, 250, 0.28)" : "rgba(37, 99, 235, 0.22)";
    wrapper.style.color = isDark ? "#93c5fd" : "#1d4ed8";
    wrapper.title = options?.description ? `${displayName} · ${options.description}` : displayName;

    const text = document.createElement("span");
    text.dataset.knowledgeChipLabel = "true";
    text.className = "block truncate";
    text.textContent = `# ${displayName}`;
    wrapper.append(text);

    if (options?.onRemove) {
        const removeButton = document.createElement("button");
        removeButton.type = "button";
        removeButton.dataset.canvasRefRemove = "true";
        removeButton.setAttribute("aria-label", `移除知识库 ${displayName}`);
        removeButton.title = "移除点名";
        removeButton.textContent = "×";
        removeButton.className = "ml-0.5 inline-flex size-3.5 shrink-0 cursor-pointer items-center justify-center rounded text-[11px] leading-none opacity-45 transition-opacity hover:bg-black/10 hover:opacity-100 group-hover/knowledge-chip:opacity-85 dark:hover:bg-white/15";
        removeButton.addEventListener("pointerdown", (event) => {
            event.preventDefault();
            event.stopPropagation();
        });
        removeButton.addEventListener("click", (event) => {
            event.preventDefault();
            event.stopPropagation();
            options.onRemove?.(wrapper);
        });
        wrapper.appendChild(removeButton);
    }

    return wrapper;
}

/** 删除光标前正在输入的 `#...` 知识库点名触发令牌。 */
export function removeActiveKnowledgeHash(editor?: HTMLElement | null) {
    const active = matchActiveKnowledgeHash(textBeforeCaret());
    if (!active) return;
    deleteCharsBeforeCaret(active.tokenLength, editor);
}
