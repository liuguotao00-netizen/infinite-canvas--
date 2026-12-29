import { useState } from "react";
import { BookOpen, ChevronRight } from "lucide-react";

import { extractKnowledgeSearchEvidence } from "@/features/canvas/lib/canvas-agent-tool-detail";
import { knowledgeDomainDotColor } from "@/features/canvas/lib/canvas-knowledge-meta";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasAgentToolEvent } from "@/shared/types/canvas";
import { ShimmerLabel } from "@/features/canvas/workspace/assistant-ui/elements/surfaces";

/**
 * `knowledge_search` 专用极简单行折叠轻轨（方案 A，彻底无副文预览）：
 * - 收起态（默认）：仅一行 `BookOpen 图标 + 已参考 N 条规范 + 右箭头`，绝不展示任何副文或命中标签列表；
 * - 展开态：左侧 1px 极细引导线 + 单行条目列表（领域色点 + 标题 + 右侧短分类标签），点击单条就地展开 summary 摘要。
 */
export function CanvasKnowledgeCitationRail({ event }: { event: CanvasAgentToolEvent }) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const isDark = colorTheme === "dark";
    const [open, setOpen] = useState(false);
    const [expandedIds, setExpandedIds] = useState<Record<string, boolean>>({});

    const items = extractKnowledgeSearchEvidence(event);
    const borderColor = isDark ? "rgba(255, 255, 255, 0.095)" : "rgba(24, 24, 27, 0.085)";
    const hoverBg = isDark ? "rgba(255, 255, 255, 0.07)" : "rgba(24, 24, 27, 0.055)";

    if (event.status === "running") {
        return (
            <div
                data-slot="knowledge-citation-rail"
                className="inline-flex items-center gap-1.5 rounded-lg py-1 text-xs"
                style={{ color: theme.node.muted }}
            >
                <BookOpen className="size-3.5 shrink-0 opacity-75" aria-hidden="true" />
                <ShimmerLabel active className="font-medium">
                    正在检索知识库
                </ShimmerLabel>
            </div>
        );
    }

    if (event.status === "failed") {
        return (
            <div data-slot="knowledge-citation-rail" className="w-full min-w-0">
                <button
                    type="button"
                    aria-expanded={open}
                    className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg px-2 py-1 -ml-2 text-xs transition-colors"
                    style={{ color: theme.node.muted }}
                    onMouseEnter={(e) => { e.currentTarget.style.background = hoverBg; }}
                    onMouseLeave={(e) => { e.currentTarget.style.background = "transparent"; }}
                    onClick={() => setOpen((current) => !current)}
                >
                    <BookOpen className="size-3.5 shrink-0 text-red-500/80" aria-hidden="true" />
                    <span className="font-medium text-red-500/90">知识库检索失败</span>
                    <ChevronRight
                        className={`size-3.5 shrink-0 transition-transform ${open ? "rotate-90" : ""}`}
                        style={{ color: theme.node.faint }}
                        aria-hidden="true"
                    />
                </button>
                {open ? (
                    <div
                        className="ml-1.5 mt-1 border-l pl-3 text-[11.5px] leading-5"
                        style={{ borderColor, color: theme.node.muted }}
                    >
                        {event.summary || event.reason || "检索过程发生异常"}
                    </div>
                ) : null}
            </div>
        );
    }

    const hasItems = items.length > 0;
    const summaryLabel = hasItems ? `已参考 ${items.length} 条规范` : "未命中相关规范";

    const toggleItem = (id: string) => {
        setExpandedIds((current) => ({ ...current, [id]: !current[id] }));
    };

    return (
        <div data-slot="knowledge-citation-rail" className="w-full min-w-0">
            <button
                type="button"
                disabled={!hasItems}
                aria-expanded={hasItems ? open : undefined}
                className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg px-2 py-1 -ml-2 text-xs transition-colors disabled:cursor-default"
                style={{ color: theme.node.muted }}
                onMouseEnter={(e) => {
                    if (hasItems) e.currentTarget.style.background = hoverBg;
                }}
                onMouseLeave={(e) => {
                    e.currentTarget.style.background = "transparent";
                }}
                onClick={() => {
                    if (hasItems) setOpen((current) => !current);
                }}
            >
                <BookOpen className="size-3.5 shrink-0" aria-hidden="true" />
                <strong className="font-medium" style={{ color: theme.node.text }}>
                    {summaryLabel}
                </strong>
                {hasItems ? (
                    <ChevronRight
                        className={`size-3.5 shrink-0 transition-transform duration-150 ${open ? "rotate-90" : ""}`}
                        style={{ color: theme.node.faint }}
                        aria-hidden="true"
                    />
                ) : null}
            </button>

            {open && hasItems ? (
                <div
                    role="list"
                    aria-label="已参考的知识规范"
                    className="ml-1.5 mt-1.5 flex flex-col gap-0.5 border-l pl-3"
                    style={{ borderColor }}
                >
                    {items.map((item) => {
                        const itemOpen = Boolean(expandedIds[item.id]);
                        const hasSummary = Boolean(item.summary);
                        return (
                            <div key={item.id} role="listitem">
                                <button
                                    type="button"
                                    aria-expanded={hasSummary ? itemOpen : undefined}
                                    className="w-full cursor-pointer rounded-lg px-2 py-1.5 text-left transition-colors"
                                    style={{ background: "transparent" }}
                                    onMouseEnter={(e) => { e.currentTarget.style.background = hoverBg; }}
                                    onMouseLeave={(e) => { e.currentTarget.style.background = "transparent"; }}
                                    onClick={() => {
                                        if (hasSummary) toggleItem(item.id);
                                    }}
                                >
                                    <div className="flex items-center justify-between gap-2">
                                        <span
                                            className="inline-flex min-w-0 items-center gap-2 text-xs font-medium"
                                            style={{ color: theme.node.text }}
                                        >
                                            <span
                                                aria-hidden="true"
                                                className="size-1.5 shrink-0 rounded-full"
                                                style={{
                                                    background: knowledgeDomainDotColor(
                                                        item.knowledgeDomain || item.domainLabel,
                                                        item.scope,
                                                        isDark,
                                                    ),
                                                }}
                                            />
                                            <span className="truncate">{item.title}</span>
                                        </span>
                                        <span
                                            className="shrink-0 text-[10.5px]"
                                            style={{ color: theme.node.faint }}
                                        >
                                            {item.domainLabel}
                                        </span>
                                    </div>
                                    {itemOpen && hasSummary ? (
                                        <div
                                            className="mt-1 pl-[14px] text-[11.5px] leading-[1.55]"
                                            style={{ color: theme.node.muted }}
                                        >
                                            {item.summary}
                                        </div>
                                    ) : null}
                                </button>
                            </div>
                        );
                    })}
                </div>
            ) : null}
        </div>
    );
}
