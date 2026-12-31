import { useEffect, useState } from "react";
import { ArrowUpRight, GripHorizontal } from "lucide-react";

import {
    CANVAS_NOTE_ACCENT_ORDER,
    CANVAS_NOTE_FONT_SIZE_OPTIONS,
    normalizeNoteAccentColor,
    normalizeNoteFontSize,
    resolveCanvasNotePalette,
} from "@/features/canvas/lib/canvas-note";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasGroupAccentColor, CanvasNodeData, CanvasNodeMetadata } from "@/shared/types/canvas";

type CanvasNoteNodeContentProps = {
    node: CanvasNodeData;
    isSelected: boolean;
    readOnly?: boolean;
    onContentChange: (content: string) => void;
    onUpdateMetadata?: (patch: Partial<CanvasNodeMetadata>) => void;
    onConvertNoteToText?: () => void;
    onEditingChange?: (editing: boolean) => void;
};

/**
 * 便笺轻节点（CanvasNodeType.Note）表现组件：
 * - 顶部保留极简拖拽眉栏（避免点击打字与拖动节点冲突），选中态展露 7 色纸感圆点、4 档字号与「转为文本节点」；
 * - 下半区点击即写，严守浅/深色双主题纸感令牌，绝不挂载底部 AI 模型生成面板。
 */
export function CanvasNoteNodeContent({
    node,
    isSelected,
    readOnly = false,
    onContentChange,
    onUpdateMetadata,
    onConvertNoteToText,
    onEditingChange,
}: CanvasNoteNodeContentProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const accentColor = normalizeNoteAccentColor(node.metadata?.accentColor);
    const fontSize = normalizeNoteFontSize(node.metadata?.fontSize);
    const palette = resolveCanvasNotePalette(accentColor, colorTheme);
    const locked = Boolean(readOnly || node.metadata?.locked);

    const [draft, setDraft] = useState(node.metadata?.content ?? "");
    const [focused, setFocused] = useState(false);

    useEffect(() => {
        if (!focused) {
            setDraft(node.metadata?.content ?? "");
        }
    }, [focused, node.metadata?.content]);

    const commitDraft = (nextValue: string) => {
        if (locked) return;
        if (nextValue !== (node.metadata?.content ?? "")) {
            onContentChange(nextValue);
        }
    };

    const handleColorChange = (nextColor: CanvasGroupAccentColor) => {
        if (locked || nextColor === accentColor) return;
        onUpdateMetadata?.({ accentColor: nextColor });
    };

    const handleFontSizeChange = (nextSize: number) => {
        if (locked || nextSize === fontSize) return;
        onUpdateMetadata?.({ fontSize: nextSize });
    };

    return (
        <div
            data-note-node={accentColor}
            className="relative flex size-full flex-col overflow-hidden rounded-[inherit] transition-colors"
            style={{
                background: palette.surface,
                color: palette.text,
            }}
        >
            {/* 顶部 3px 柔和语义色带 */}
            <div className="h-[3px] w-full shrink-0" style={{ background: palette.accentBar, opacity: 0.72 }} />

            {/* 顶部极简拖拽眉栏 + 选中态轻量控件 */}
            <div
                className="flex h-7 shrink-0 items-center justify-between gap-1.5 px-2.5 select-none"
                style={{ background: palette.headerBg }}
            >
                <div className="flex min-w-0 items-center gap-1.5" style={{ color: palette.muted }}>
                    <GripHorizontal className="size-3.5 shrink-0 opacity-65" />
                    <span className="truncate text-[11px] font-medium">{node.title || "便笺"}</span>
                </div>

                {isSelected && !locked ? (
                    <div
                        className="flex shrink-0 items-center gap-1.5"
                        onMouseDown={(e) => e.stopPropagation()}
                        onPointerDown={(e) => e.stopPropagation()}
                    >
                        <div className="flex items-center gap-1" role="group" aria-label="便笺配色">
                            {CANVAS_NOTE_ACCENT_ORDER.map((colorKey) => {
                                const swatch = resolveCanvasNotePalette(colorKey, colorTheme);
                                const active = colorKey === accentColor;
                                return (
                                    <button
                                        key={colorKey}
                                        type="button"
                                        title={`切换为${swatch.label}`}
                                        aria-label={`便笺颜色：${swatch.label}`}
                                        onClick={() => handleColorChange(colorKey)}
                                        className="size-3 cursor-pointer rounded-full transition-transform hover:scale-110"
                                        style={{
                                            background: swatch.dot,
                                            boxShadow: active ? `0 0 0 1.5px ${palette.surface}, 0 0 0 3px ${swatch.dot}` : "none",
                                        }}
                                    />
                                );
                            })}
                        </div>
                        <span className="h-3 w-px opacity-25" style={{ background: palette.muted }} />
                        <div className="flex items-center gap-0.5" role="group" aria-label="便笺字号">
                            {CANVAS_NOTE_FONT_SIZE_OPTIONS.map((opt) => {
                                const active = fontSize === opt.value;
                                return (
                                    <button
                                        key={opt.value}
                                        type="button"
                                        onClick={() => handleFontSizeChange(opt.value)}
                                        className="cursor-pointer rounded px-1 py-0.5 text-[10px] font-medium leading-none transition-opacity"
                                        style={{
                                            background: active ? palette.border : "transparent",
                                            color: palette.text,
                                            opacity: active ? 1 : 0.65,
                                        }}
                                    >
                                        {opt.label}
                                    </button>
                                );
                            })}
                        </div>
                        {onConvertNoteToText ? (
                            <>
                                <span className="h-3 w-px opacity-25" style={{ background: palette.muted }} />
                                <button
                                    type="button"
                                    title="转为文本节点（可连线接入生成）"
                                    onClick={onConvertNoteToText}
                                    className="inline-flex cursor-pointer items-center gap-0.5 rounded px-1 py-0.5 text-[10px] font-medium leading-none transition-opacity hover:opacity-100"
                                    style={{ color: palette.muted, opacity: 0.85 }}
                                >
                                    <span>转文本</span>
                                    <ArrowUpRight className="size-2.5" />
                                </button>
                            </>
                        ) : null}
                    </div>
                ) : null}
            </div>

            {/* 下半区原地可编辑正文 */}
            <textarea
                value={draft}
                readOnly={locked}
                placeholder={locked ? "暂无便笺内容" : "随手记录灵感、分镜备注或审稿意见…"}
                aria-label="便笺正文"
                onMouseDown={(e) => e.stopPropagation()}
                onPointerDown={(e) => e.stopPropagation()}
                onDoubleClick={(e) => e.stopPropagation()}
                onKeyDown={(e) => {
                    e.stopPropagation();
                    if (e.key === "Escape") {
                        e.currentTarget.blur();
                    }
                }}
                onFocus={() => {
                    setFocused(true);
                    onEditingChange?.(true);
                }}
                onBlur={() => {
                    setFocused(false);
                    onEditingChange?.(false);
                    commitDraft(draft);
                }}
                onChange={(e) => {
                    const next = e.target.value;
                    setDraft(next);
                    commitDraft(next);
                }}
                className="min-h-0 flex-1 resize-none border-0 bg-transparent px-3 py-2.5 outline-none placeholder:opacity-50"
                style={{
                    color: palette.text,
                    fontSize: `${fontSize}px`,
                    lineHeight: 1.55,
                }}
            />
        </div>
    );
}
