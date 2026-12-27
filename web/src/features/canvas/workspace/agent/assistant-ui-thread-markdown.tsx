import { createContext, useCallback, useContext, useMemo, useRef, useSyncExternalStore, type ReactNode } from "react";
import { useAuiState } from "@assistant-ui/react";
import { Streamdown } from "streamdown";
import { StreamdownTextPrimitive, type StreamdownTextComponents } from "@assistant-ui/react-streamdown";

import { useCanvasStore } from "@/features/canvas";
import { StreamingText, countStreamingTokens } from "@/features/canvas/workspace/assistant-ui/elements/streaming-text";
import { ExternalLink } from "@/shared/components/ui/external-link";
import { useCanvasAssistantApiContext } from "./assistant-ui-context";

type CanvasNodeChipSummary = {
    id: string;
    type: string;
    title?: string;
};

const EMPTY_NODE_SUMMARY_MAP: ReadonlyMap<string, CanvasNodeChipSummary> = new Map();
const CanvasThreadNodeIndexContext = createContext<ReadonlyMap<string, CanvasNodeChipSummary>>(EMPTY_NODE_SUMMARY_MAP);

function sameNodeSummaryMap(
    prev: ReadonlyMap<string, CanvasNodeChipSummary>,
    nodes: readonly { id: string; type: string; title?: string }[] | undefined,
) {
    const list = nodes || [];
    if (prev.size !== list.length) return false;
    for (const node of list) {
        const cached = prev.get(node.id);
        if (!cached || cached.type !== node.type || cached.title !== node.title) return false;
    }
    return true;
}

/**
 * 顶层稳定轻量投影：只追踪当前画布节点的 `id -> { id, type, title }`。
 * 拖动节点坐标、缩放尺寸或更新生成进度时返回完全相同的 Map 引用，零重渲染整个线程。
 */
export function useStableCanvasNodeSummaries(projectId: string): ReadonlyMap<string, CanvasNodeChipSummary> {
    const cacheRef = useRef<{ projectId: string; map: ReadonlyMap<string, CanvasNodeChipSummary> }>({
        projectId: "",
        map: EMPTY_NODE_SUMMARY_MAP,
    });

    const subscribe = useCallback((listener: () => void) => useCanvasStore.subscribe(listener), []);

    const getSnapshot = useCallback(() => {
        if (!projectId) return EMPTY_NODE_SUMMARY_MAP;
        const nodes = useCanvasStore.getState().projects.find((project) => project.id === projectId)?.nodes;
        if (cacheRef.current.projectId === projectId && sameNodeSummaryMap(cacheRef.current.map, nodes)) {
            return cacheRef.current.map;
        }
        if (!nodes?.length) {
            cacheRef.current = { projectId, map: EMPTY_NODE_SUMMARY_MAP };
            return EMPTY_NODE_SUMMARY_MAP;
        }
        const next = new Map<string, CanvasNodeChipSummary>();
        for (const node of nodes) {
            next.set(node.id, { id: node.id, type: node.type, title: node.title });
        }
        cacheRef.current = { projectId, map: next };
        return next;
    }, [projectId]);

    return useSyncExternalStore(subscribe, getSnapshot, () => EMPTY_NODE_SUMMARY_MAP);
}

export function CanvasThreadNodeIndexProvider({
    nodeById,
    children,
}: {
    nodeById: ReadonlyMap<string, CanvasNodeChipSummary>;
    children: ReactNode;
}) {
    return <CanvasThreadNodeIndexContext.Provider value={nodeById}>{children}</CanvasThreadNodeIndexContext.Provider>;
}

function buildMarkdownComponents(
    nodeById: ReadonlyMap<string, CanvasNodeChipSummary>,
    projectId: string,
    onFocusNode: (nodeId: string) => void,
): StreamdownTextComponents {
    const handleFocusChip = (nodeId: string) => {
        // 点击时按需读取最新画布状态，确认节点仍存在后再定位聚焦。
        const exists = useCanvasStore
            .getState()
            .projects.find((project) => project.id === projectId)
            ?.nodes.some((node) => node.id === nodeId);
        if (exists) onFocusNode(nodeId);
    };

    return {
        a: (input: Record<string, unknown>) => {
            const { node: _node, href, children, ...props } = input as Record<string, unknown> & {
                node?: unknown;
                href?: string;
                children?: ReactNode;
            };
            return (
                <ExternalLink {...props} href={typeof href === "string" ? href : undefined} className="font-medium underline underline-offset-4">
                    {children}
                </ExternalLink>
            );
        },
        code: (input: Record<string, unknown>) => {
            const { node, className, children, ...props } = input as {
                node?: { position?: { start: { line: number }; end: { line: number } } };
                className?: string;
                children?: ReactNode;
            };
            const text = String(children ?? "").trim();
            const singleLine = node?.position?.start.line === node?.position?.end.line;
            const canvasNode = singleLine ? nodeById.get(text) : undefined;
            if (canvasNode) {
                return (
                    <button
                        type="button"
                        onClick={() => handleFocusChip(canvasNode.id)}
                        className="mx-0.5 inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 text-[11px] font-medium opacity-80 transition hover:opacity-100"
                        title={`定位到画布节点：${canvasNode.title || canvasNode.id}`}
                    >
                        {canvasNode.title || `${canvasNode.type} 节点`}
                    </button>
                );
            }
            return (
                <code className={className} {...props}>
                    {children}
                </code>
            );
        },
    } as unknown as StreamdownTextComponents;
}

function isPlainText(text: string) {
    return Boolean(text) && !/[`*#[\]|]|(^|\n)\s*(?:[-+>]\s|\d+\.\s|#{1,6}\s)/.test(text);
}

export function CanvasMarkdownText({ text }: { text: string }) {
    const { projectId, onFocusNode } = useCanvasAssistantApiContext();
    const nodeById = useContext(CanvasThreadNodeIndexContext);
    const components = useMemo(
        () => buildMarkdownComponents(nodeById, projectId, onFocusNode),
        [nodeById, onFocusNode, projectId],
    );
    const segments = useMemo(() => [{ text }], [text]);
    const count = useMemo(() => countStreamingTokens(segments), [segments]);
    const streaming = useAuiState((state) => state.message.status?.type === "running");
    if (isPlainText(text)) {
        return (
            <StreamingText
                segments={segments}
                count={count}
                streaming={streaming}
                className="min-h-0 max-w-none break-words text-sm leading-[22px]"
            />
        );
    }
    return (
        <StreamdownTextPrimitive
            parseIncompleteMarkdown
            caret="block"
            containerClassName="min-w-0 break-words text-sm leading-[22px]"
            components={components}
            controls={{ code: true, table: true }}
        />
    );
}

export function ReasoningEntryContent({ text, streaming }: { text: string; streaming: boolean }) {
    const segments = useMemo(() => [{ text }], [text]);
    const count = useMemo(() => countStreamingTokens(segments), [segments]);
    return (
        <div className="max-h-48 overflow-y-auto whitespace-pre-wrap pe-1 text-[12.5px] leading-5 opacity-75">
            {streaming ? (
                <StreamingText
                    segments={segments}
                    count={count}
                    streaming
                    className="min-h-0 max-w-none break-words text-[12.5px] leading-5"
                />
            ) : (
                <Streamdown mode="static" parseIncompleteMarkdown>
                    {text}
                </Streamdown>
            )}
        </div>
    );
}
