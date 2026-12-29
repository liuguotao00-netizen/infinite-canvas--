import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import {
    ThreadPrimitive,
    createThreadRowsSelector,
    groupPartByType,
    useAuiState,
    type ThreadRow,
} from "@assistant-ui/react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { ArrowDown } from "lucide-react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { useCanvasAssistantApiContext } from "./assistant-ui-context";
import {
    CanvasThreadNodeIndexProvider,
    useStableCanvasNodeSummaries,
} from "./assistant-ui-thread-markdown";
import {
    SuggestionStrip,
    ThreadReceipts,
    WelcomeView,
    renderThreadRow,
} from "./assistant-ui-thread-rows";

const THREAD_PART_GROUP_BY = groupPartByType({
    reasoning: ["group-activity"],
    "tool-call": ["group-activity"],
});
const selectThreadRows = createThreadRowsSelector({ groupBy: THREAD_PART_GROUP_BY });

const SCROLL_BUTTON_CLASS =
    "inline-flex size-8 items-center justify-center rounded-full border shadow-lg backdrop-blur transition-opacity focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-foreground/30 disabled:hidden";

function VirtualThreadViewport({
    rows,
    isRunning,
}: {
    rows: readonly ThreadRow[];
    isRunning: boolean;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const scrollerRef = useRef<HTMLDivElement | null>(null);
    const contentRef = useRef<HTMLDivElement | null>(null);
    const pinnedRef = useRef(true);
    const initialPinningRef = useRef(true);
    const showScrollButtonRef = useRef(false);
    const scrollRafRef = useRef<number | null>(null);
    const [showScrollToBottom, setShowScrollToBottom] = useState(false);

    const setScrollButtonVisible = useCallback((visible: boolean) => {
        if (showScrollButtonRef.current === visible) return;
        showScrollButtonRef.current = visible;
        setShowScrollToBottom(visible);
    }, []);

    /** 合并同帧内多次状态更新与 ResizeObserver 触发的贴底滚动，消除流式输出时的同步强制回流抖动。 */
    const schedulePinToBottom = useCallback(() => {
        if (scrollRafRef.current !== null) return;
        const apply = () => {
            scrollRafRef.current = null;
            if (!pinnedRef.current && !initialPinningRef.current) return;
            const element = scrollerRef.current;
            if (!element) return;
            element.scrollTop = element.scrollHeight;
        };
        if (typeof window !== "undefined" && typeof window.requestAnimationFrame === "function") {
            scrollRafRef.current = window.requestAnimationFrame(apply);
        } else {
            apply();
        }
    }, []);

    useEffect(() => () => {
        if (scrollRafRef.current !== null && typeof window !== "undefined" && typeof window.cancelAnimationFrame === "function") {
            window.cancelAnimationFrame(scrollRafRef.current);
            scrollRafRef.current = null;
        }
    }, []);

    const virtualizer = useVirtualizer({
        count: rows.length,
        getItemKey: (index) => rows[index]!.key,
        estimateSize: () => 96,
        getScrollElement: () => scrollerRef.current,
        overscan: 6,
    });
    const items = virtualizer.getVirtualItems();
    const totalSize = virtualizer.getTotalSize();
    const paddingTop = items[0]?.start ?? 0;
    const paddingBottom = Math.max(0, totalSize - (items.at(-1)?.end ?? 0));

    const streamSignal = useAuiState((state) => {
        const last = state.thread.messages.at(-1);
        const textLength =
            last?.content.reduce(
                (length, part) => length + (part.type === "text" || part.type === "reasoning" ? part.text?.length || 0 : 0),
                0,
            ) || 0;
        return `${state.thread.messages.length}:${last?.id || ""}:${last?.status?.type || ""}:${textLength}:${isRunning ? "1" : "0"}`;
    });

    const onScroll = useCallback(() => {
        const element = scrollerRef.current;
        if (!element) return;
        const atBottom = element.scrollHeight - element.scrollTop - element.clientHeight <= 8;
        if (initialPinningRef.current) {
            // 初始渲染时虚拟行实测高度与滚动设置可能交错；内容可滚动且确实贴底后再交还滚动权。
            if (atBottom && element.scrollHeight > element.clientHeight + 20) {
                initialPinningRef.current = false;
                pinnedRef.current = true;
                setScrollButtonVisible(false);
            } else if (!atBottom) {
                pinnedRef.current = true;
                setScrollButtonVisible(false);
                schedulePinToBottom();
            }
            return;
        }
        pinnedRef.current = atBottom;
        setScrollButtonVisible(!atBottom);
    }, [schedulePinToBottom, setScrollButtonVisible]);

    useLayoutEffect(() => {
        if (!rows.length) {
            initialPinningRef.current = true;
            pinnedRef.current = true;
            setScrollButtonVisible(false);
            return;
        }
        if (!pinnedRef.current && !initialPinningRef.current) return;
        pinnedRef.current = true;
        setScrollButtonVisible(false);
        schedulePinToBottom();
    }, [rows.length, streamSignal, totalSize, schedulePinToBottom, setScrollButtonVisible]);

    useEffect(() => {
        const element = scrollerRef.current;
        const content = contentRef.current;
        if (!element || !content || typeof ResizeObserver === "undefined") return;
        const observer = new ResizeObserver(() => {
            if (!pinnedRef.current && !initialPinningRef.current) return;
            schedulePinToBottom();
        });
        observer.observe(content);
        return () => observer.disconnect();
    }, [rows.length, schedulePinToBottom]);

    const scrollToBottom = useCallback(() => {
        const element = scrollerRef.current;
        if (!element) return;
        initialPinningRef.current = false;
        pinnedRef.current = true;
        setScrollButtonVisible(false);
        const reduced = typeof window !== "undefined" && window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
        element.scrollTo({ top: element.scrollHeight, behavior: reduced ? "auto" : "smooth" });
    }, [setScrollButtonVisible]);

    const scrollButtonStyle = { borderColor: theme.node.stroke, background: theme.toolbar.panel, color: theme.node.text };

    return (
        <div className="relative flex min-h-0 flex-1 flex-col">
            <div ref={scrollerRef} onScroll={onScroll} className="[scrollbar-gutter:stable] min-h-0 flex-1 overflow-y-auto px-4 py-4">
                {rows.length === 0 ? (
                    <WelcomeView />
                ) : (
                    <div ref={contentRef} style={{ paddingTop, paddingBottom }}>
                        {items.map((item) => {
                            const row = rows[item.index]!;
                            return (
                                <div
                                    key={item.key}
                                    data-index={item.index}
                                    data-thread-row-key={row.key}
                                    data-message-id={row.messageId}
                                    ref={virtualizer.measureElement}
                                    className="pb-2"
                                >
                                    <ThreadPrimitive.Row row={row}>{renderThreadRow}</ThreadPrimitive.Row>
                                </div>
                            );
                        })}
                        {!isRunning ? <SuggestionStrip /> : null}
                    </div>
                )}
                <ThreadReceipts />
            </div>
            {showScrollToBottom && rows.length > 0 ? (
                <button
                    type="button"
                    onClick={scrollToBottom}
                    aria-label="回到底部"
                    title="回到底部"
                    className={`${SCROLL_BUTTON_CLASS} absolute bottom-3 right-4 z-10`}
                    style={scrollButtonStyle}
                >
                    <ArrowDown className="size-4" aria-hidden="true" />
                </button>
            ) : null}
        </div>
    );
}

/** 统一虚拟化消息视口：全部长度会话统一由 TanStack Virtual 管理，无 80 行阈值强卸重装。 */
export function CanvasThreadBody({ conversationId, isRunning }: { conversationId: string; isRunning: boolean }) {
    const { projectId } = useCanvasAssistantApiContext();
    const rows = useAuiState(selectThreadRows);
    const nodeById = useStableCanvasNodeSummaries(projectId);

    return (
        <CanvasThreadNodeIndexProvider nodeById={nodeById}>
            <VirtualThreadViewport key={conversationId} rows={rows} isRunning={isRunning} />
        </CanvasThreadNodeIndexProvider>
    );
}
