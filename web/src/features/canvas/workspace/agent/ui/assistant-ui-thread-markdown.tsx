import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, useSyncExternalStore, type ComponentProps, type ReactNode } from "react";
import { useAuiState } from "@assistant-ui/react";
import { Streamdown } from "streamdown";
import { StreamdownTextPrimitive, type StreamdownTextComponents } from "@assistant-ui/react-streamdown";
import { ChevronRight, FileText, Film, Image as ImageIcon, Layers, Music2 } from "lucide-react";

import { selectCanvasProject, useCanvasStore } from "@/features/canvas";
import {
    CollapsibleRoot as Collapsible,
    CollapsibleContent,
    CollapsibleTrigger,
} from "@/features/canvas/workspace/assistant-ui/elements/collapsible-root";
import { StreamingText, countStreamingTokens } from "@/features/canvas/workspace/assistant-ui/elements/streaming-text";
import { collapsePanel, ShimmerLabel } from "@/features/canvas/workspace/assistant-ui/elements/surfaces";
import { isCanvasImageNodeType } from "@/features/canvas/workspace/utils/canvas-panorama";
import { CanvasVideoPosterThumb } from "@/features/canvas/workspace/shared/canvas-video-poster-thumb";
import { dismissReferenceChipHoverPreview, scheduleReferenceChipHoverPreview } from "@/features/canvas/workspace/primitives/canvas-mention-hover-preview";
import { setCanvasAgentHoverHighlight } from "@/features/canvas/workspace/shared/canvas-agent-hover-highlight";
import { ExternalLink } from "@/shared/components/ui/external-link";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { canvasNodeChipTone, canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { useCanvasAssistantApiContext } from "./assistant-ui-context";

export type CanvasNodeChipSummary = {
    id: string;
    type: string;
    title?: string;
    previewUrl?: string;
    storageKey?: string;
    mimeType?: string;
    status?: string;
    spec?: string;
};

const EMPTY_NODE_SUMMARY_MAP: ReadonlyMap<string, CanvasNodeChipSummary> = new Map();
const CanvasThreadNodeIndexContext = createContext<ReadonlyMap<string, CanvasNodeChipSummary>>(EMPTY_NODE_SUMMARY_MAP);

export function useCanvasThreadNodeIndex() {
    return useContext(CanvasThreadNodeIndexContext);
}

function projectNodeSummary(node: CanvasNodeData): CanvasNodeChipSummary {
    const metadata = node.metadata;
    const isMedia = isCanvasImageNodeType(node.type) || node.type === CanvasNodeType.Video;
    const previewUrl = isMedia && typeof metadata?.content === "string" ? metadata.content.trim() || undefined : undefined;
    const specParts: string[] = [];
    if (typeof metadata?.size === "string" && metadata.size.trim()) specParts.push(metadata.size.trim());
    else if (typeof metadata?.vquality === "string" && metadata.vquality.trim()) specParts.push(metadata.vquality.trim());
    if (typeof metadata?.seconds === "number" && metadata.seconds > 0) specParts.push(`${metadata.seconds}s`);
    return {
        id: node.id,
        type: node.type,
        title: node.title,
        previewUrl,
        storageKey: isMedia ? metadata?.storageKey : undefined,
        mimeType: isMedia ? metadata?.mimeType : undefined,
        status: typeof metadata?.status === "string" ? metadata.status : undefined,
        spec: specParts.length ? specParts.join(" · ") : undefined,
    };
}

function sameNodeSummaryMap(
    prev: ReadonlyMap<string, CanvasNodeChipSummary>,
    nodes: readonly CanvasNodeData[] | undefined,
) {
    const list = nodes || [];
    if (prev.size !== list.length) return false;
    for (const node of list) {
        const cached = prev.get(node.id);
        if (!cached) return false;
        const next = projectNodeSummary(node);
        if (
            cached.type !== next.type
            || cached.title !== next.title
            || cached.previewUrl !== next.previewUrl
            || cached.storageKey !== next.storageKey
            || cached.mimeType !== next.mimeType
            || cached.status !== next.status
            || cached.spec !== next.spec
        ) {
            return false;
        }
    }
    return true;
}

/**
 * 顶层稳定轻量投影：只追踪当前画布节点的标识、标题、媒体缩略图与状态。
 * 拖动节点坐标、缩放尺寸时返回完全相同的 Map 引用，零重渲染整个线程。
 */
export function useStableCanvasNodeSummaries(projectId: string): ReadonlyMap<string, CanvasNodeChipSummary> {
    const cacheRef = useRef<{ projectId: string; map: ReadonlyMap<string, CanvasNodeChipSummary> }>({
        projectId: "",
        map: EMPTY_NODE_SUMMARY_MAP,
    });

    const subscribe = useCallback((listener: () => void) => useCanvasStore.subscribe(listener), []);

    const getSnapshot = useCallback(() => {
        if (!projectId) return EMPTY_NODE_SUMMARY_MAP;
        const nodes = selectCanvasProject(useCanvasStore.getState(), projectId)?.nodes;
        if (cacheRef.current.projectId === projectId && sameNodeSummaryMap(cacheRef.current.map, nodes)) {
            return cacheRef.current.map;
        }
        if (!nodes?.length) {
            cacheRef.current = { projectId, map: EMPTY_NODE_SUMMARY_MAP };
            return EMPTY_NODE_SUMMARY_MAP;
        }
        const next = new Map<string, CanvasNodeChipSummary>();
        for (const node of nodes) {
            next.set(node.id, projectNodeSummary(node));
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

/** 统一节点小缩略图（图片加载原图/签名地址、视频渲染封面、其他类型渲染简洁线条图标）。 */
export function CanvasNodeSummaryThumb({
    node,
    sizeClass = "h-4 w-4 rounded-[3px]",
    iconClass = "size-2.5",
}: {
    node: CanvasNodeChipSummary;
    sizeClass?: string;
    iconClass?: string;
}) {
    const isImage = isCanvasImageNodeType(node.type as CanvasNodeType);
    const isVideo = node.type === CanvasNodeType.Video;
    const resolvedImageUrl = useResourceAccessUrl(node.storageKey, node.previewUrl, {
        variant: "original",
        enabled: isImage && Boolean(node.storageKey || node.previewUrl),
    });

    if (isImage && resolvedImageUrl) {
        return <img src={resolvedImageUrl} alt="" draggable={false} className={`${sizeClass} shrink-0 object-cover`} />;
    }
    if (isVideo && (node.storageKey || node.previewUrl)) {
        return (
            <CanvasVideoPosterThumb
                storageKey={node.storageKey}
                fallbackUrl={node.previewUrl}
                alt=""
                className={`${sizeClass} shrink-0 bg-black object-cover`}
                fallbackIcon={
                    <span className={`${sizeClass} grid shrink-0 place-items-center bg-foreground/[0.08] text-muted-foreground`}>
                        <Film className={iconClass} aria-hidden="true" />
                    </span>
                }
            />
        );
    }
    const Icon = isImage
        ? ImageIcon
        : isVideo
            ? Film
            : node.type === CanvasNodeType.Audio
                ? Music2
                : node.type === CanvasNodeType.Group
                    ? Layers
                    : FileText;
    return (
        <span className={`${sizeClass} grid shrink-0 place-items-center bg-current/10`}>
            <Icon className={iconClass} aria-hidden="true" />
        </span>
    );
}

/**
 * 读取容器内已加载成功的图片/视频封面缩略图地址：
 * 优先直接复用缩略图 DOM 的真实可用图片 src（兼容视频抽帧封面），严防将 .mp4 或未解析 resource: 链接传给 <img> 造成裂图。
 */
export function resolveSafeHoverPreviewUrl(container: HTMLElement | null, isImage: boolean, resolvedImageUrl?: string): string {
    const thumbImg = container?.querySelector<HTMLImageElement>("img");
    const domSrc = (thumbImg?.currentSrc || thumbImg?.src || "").trim();
    if (thumbImg && domSrc && thumbImg.complete && thumbImg.naturalWidth > 0) {
        return domSrc;
    }
    if (!isImage) return "";
    const candidate = (resolvedImageUrl || "").trim();
    if (!candidate || candidate.startsWith("resource:")) return "";
    const clean = candidate.split(/[?#]/, 1)[0].toLowerCase();
    if (/\.(mp4|webm|mov|m4v|ogg|ogv)$/.test(clean)) return "";
    return candidate;
}

function CanvasNodeInlineChip({
    node,
    onFocus,
}: {
    node: CanvasNodeChipSummary;
    onFocus: (nodeId: string) => void;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const chipTone = canvasNodeChipTone(node.type, colorTheme);
    const [hovered, setHovered] = useState(false);
    const buttonRef = useRef<HTMLButtonElement | null>(null);
    const isImage = isCanvasImageNodeType(node.type as CanvasNodeType);
    const resolvedImageUrl = useResourceAccessUrl(node.storageKey, node.previewUrl, {
        variant: "original",
        enabled: isImage && Boolean(node.storageKey || node.previewUrl),
    });
    const label = node.title?.trim() || `${node.type} 节点`;

    useEffect(() => {
        const anchor = buttonRef.current;
        return () => {
            if (anchor) dismissReferenceChipHoverPreview(anchor);
            else dismissReferenceChipHoverPreview();
            setCanvasAgentHoverHighlight(null);
        };
    }, []);

    return (
        <button
            ref={buttonRef}
            type="button"
            onClick={() => {
                if (buttonRef.current) dismissReferenceChipHoverPreview(buttonRef.current, { suppressAnchor: true, resetWarm: true });
                else dismissReferenceChipHoverPreview();
                setCanvasAgentHoverHighlight(null);
                onFocus(node.id);
            }}
            onMouseEnter={() => {
                setHovered(true);
                setCanvasAgentHoverHighlight(node.id);
                const safePreview = resolveSafeHoverPreviewUrl(buttonRef.current, isImage, resolvedImageUrl);
                if (buttonRef.current && safePreview) {
                    scheduleReferenceChipHoverPreview({
                        anchor: buttonRef.current,
                        getPreviewUrl: () => resolveSafeHoverPreviewUrl(buttonRef.current, isImage, resolvedImageUrl),
                        kind: isImage ? "image" : node.type === CanvasNodeType.Video ? "video" : undefined,
                        label,
                        subtitle: node.spec,
                        theme,
                    });
                }
            }}
            onMouseLeave={() => {
                setHovered(false);
                setCanvasAgentHoverHighlight(null);
                if (buttonRef.current) dismissReferenceChipHoverPreview(buttonRef.current);
            }}
            className="mx-0.5 inline-flex max-w-52 cursor-pointer items-center gap-1 rounded-md border px-1.5 py-0.5 align-middle text-[11.5px] font-medium leading-none transition-colors"
            style={{
                color: chipTone.color,
                background: hovered ? chipTone.hoverBackground : chipTone.background,
                borderColor: hovered ? chipTone.hoverBorderColor : chipTone.borderColor,
            }}
            title={`定位到画布节点：${label}`}
        >
            <span className="truncate">{label}</span>
            <CanvasNodeSummaryThumb node={node} />
        </button>
    );
}

function buildMarkdownComponents(
    nodeById: ReadonlyMap<string, CanvasNodeChipSummary>,
    projectId: string,
    onFocusNode: (nodeId: string) => void,
): StreamdownTextComponents {
    const handleFocusChip = (nodeId: string) => {
        // 点击时按需读取最新画布状态，确认节点仍存在后再定位聚焦。
        const exists = selectCanvasProject(useCanvasStore.getState(), projectId)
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
                return <CanvasNodeInlineChip node={canvasNode} onFocus={handleFocusChip} />;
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

function reasoningPreviewLine(text: string): string {
    const firstLine = text
        .split(/\r?\n/)
        .map((line) => line.replace(/^[\s>*#\-•]+/, "").trim())
        .find(Boolean) || "";
    return firstLine.length > 64 ? `${firstLine.slice(0, 63)}…` : firstLine;
}

const REASONING_MARKDOWN_COMPONENTS: ComponentProps<typeof Streamdown>["components"] = {
    a: ({ node: _node, href, children, ...props }) => (
        <ExternalLink {...props} href={typeof href === "string" ? href : undefined} className="font-medium underline underline-offset-4">
            {children}
        </ExternalLink>
    ),
};

/**
 * 业内标准可折叠思考步骤：
 * - 流式思考中默认展开展示，思考结束后自动折叠为带首句摘要的清爽单行；
 * - 用户点击随时展开/收起完整思考过程（无固定高度腰斩、无嵌套滚动条）。
 */
export function ReasoningEntryContent({ text, streaming }: { text: string; streaming: boolean }) {
    const segments = useMemo(() => [{ text }], [text]);
    const count = useMemo(() => countStreamingTokens(segments), [segments]);
    const preview = useMemo(() => reasoningPreviewLine(text), [text]);
    const userToggledRef = useRef(false);
    const [open, setOpen] = useState(streaming);

    useEffect(() => {
        if (userToggledRef.current) return;
        setOpen(streaming);
    }, [streaming]);

    return (
        <Collapsible
            data-slot="reasoning-entry"
            open={open}
            onOpenChange={(next) => {
                userToggledRef.current = true;
                setOpen(next);
            }}
            className="w-full min-w-0"
        >
            <CollapsibleTrigger className="group/reason text-muted-foreground hover:text-foreground/90 flex w-full min-w-0 cursor-pointer items-center gap-1.5 rounded-md py-0.5 text-left text-[13px] outline-none transition-colors">
                <ChevronRight
                    aria-hidden="true"
                    className="size-3.5 shrink-0 opacity-60 transition-transform duration-200 group-aria-expanded/reason:rotate-90 motion-reduce:transition-none"
                />
                <ShimmerLabel active={streaming} className="shrink-0">
                    {streaming ? "正在思考" : "思考过程"}
                </ShimmerLabel>
                {!open && preview ? (
                    <span className="min-w-0 flex-1 truncate text-xs opacity-55">
                        {preview}
                    </span>
                ) : null}
            </CollapsibleTrigger>
            <CollapsibleContent className={`${collapsePanel} outline-none`}>
                <div className="border-foreground/10 text-muted-foreground mt-1 ms-1.5 border-s ps-3 py-0.5 whitespace-pre-wrap text-xs leading-[19px]">
                    {streaming ? (
                        <StreamingText
                            segments={segments}
                            count={count}
                            streaming
                            className="min-h-0 max-w-none break-words text-xs leading-[19px]"
                        />
                    ) : (
                        <Streamdown mode="static" parseIncompleteMarkdown components={REASONING_MARKDOWN_COMPONENTS}>
                            {text}
                        </Streamdown>
                    )}
                </div>
            </CollapsibleContent>
        </Collapsible>
    );
}
