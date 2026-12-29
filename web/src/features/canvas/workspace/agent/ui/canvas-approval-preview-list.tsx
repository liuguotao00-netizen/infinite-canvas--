import { ArrowUpRight } from "lucide-react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasApprovalCardModel } from "../core/canvas-approval-policy";

function resolveOperationTagStyle(label: string, isDark: boolean) {
    if (label.includes("新增") || label.includes("创建") || label.includes("生成")) {
        return isDark
            ? { background: "rgba(52, 211, 153, 0.11)", color: "#6ee7b7" }
            : { background: "rgba(16, 185, 129, 0.1)", color: "#047857" };
    }
    if (label.includes("删除")) {
        return isDark
            ? { background: "rgba(248, 113, 113, 0.12)", color: "#fca5a5" }
            : { background: "rgba(239, 68, 68, 0.1)", color: "#b91c1c" };
    }
    return isDark
        ? { background: "rgba(148, 163, 184, 0.12)", color: "#cbd5e1" }
        : { background: "rgba(100, 116, 139, 0.1)", color: "#475569" };
}

function renderReadableTitle(text: string, mutedColor: string) {
    if (!text.includes(" → ")) return text;
    const parts = text.split(" → ");
    return parts.map((part, index) => (
        <span key={`${part}-${index}`}>
            {index > 0 ? <span className="mx-1" style={{ color: mutedColor }}>→</span> : null}
            {part}
        </span>
    ));
}

/** 审批详情预览列表（方案 A 极简风格）：去套娃边框、单行语义微标 + 可读节点名，移除冗余版本元信息。 */
export function CanvasApprovalPreviewList({
    isMedia,
    previews,
    displayTitle,
    quote,
    onFocusNode,
}: {
    isMedia: boolean;
    previews: CanvasApprovalCardModel["previews"];
    displayTitle: (value: string) => string;
    quote: CanvasApprovalCardModel["quote"];
    onFocusNode?: (nodeId: string) => void;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const isDark = colorTheme === "dark";

    return (
        <div
            className="max-h-44 space-y-2 overflow-y-auto rounded-lg border-t px-1.5 py-2 text-xs"
            style={{ borderColor: theme.node.stroke, background: `color-mix(in srgb, ${theme.node.text} 2.5%, transparent)` }}
        >
            {isMedia && quote?.batch?.summary ? (
                <div className="px-1">
                    <div className="text-[11px]" style={{ color: theme.node.muted }}>批量摘要</div>
                    <div className="mt-0.5 whitespace-pre-wrap break-words text-[12px] leading-4">{quote.batch.summary}</div>
                </div>
            ) : null}
            {previews.length ? (
                <div className="space-y-0.5">
                    {previews.map((item, index) => {
                        const focusable = Boolean(item.nodeId && onFocusNode);
                        const titleText = displayTitle(item.title);
                        return (
                            <div
                                key={`${item.label}-${item.nodeId || item.title}-${index}`}
                                className="group flex min-h-7 min-w-0 items-center gap-2 rounded-md px-1.5 py-0.5 text-[12px] transition-colors hover:bg-black/[0.04] dark:hover:bg-white/[0.05]"
                            >
                                <span
                                    className="shrink-0 rounded px-1.5 py-0.5 text-[10.5px] font-medium leading-none"
                                    style={resolveOperationTagStyle(item.label, isDark)}
                                >
                                    {item.label}
                                </span>
                                <span className="min-w-0 flex-1 truncate" title={titleText} style={{ color: theme.node.text }}>
                                    {renderReadableTitle(titleText, theme.node.muted)}
                                </span>
                                {focusable ? (
                                    <button
                                        type="button"
                                        aria-label="定位"
                                        title="定位节点"
                                        onClick={() => onFocusNode?.(item.nodeId!)}
                                        className="inline-flex size-5 shrink-0 cursor-pointer items-center justify-center rounded opacity-55 transition-opacity hover:opacity-100"
                                        style={{ color: theme.node.text }}
                                    >
                                        <ArrowUpRight className="size-3.5" aria-hidden="true" />
                                    </button>
                                ) : null}
                            </div>
                        );
                    })}
                </div>
            ) : null}
        </div>
    );
}
