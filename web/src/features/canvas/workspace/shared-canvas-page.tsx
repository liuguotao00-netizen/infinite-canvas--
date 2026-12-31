import { useCallback, useEffect, useMemo, useRef, useState, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent } from "react";
import { App, Button } from "antd";
import { Copy, Eye, LogIn, Share2 } from "lucide-react";
import { Link, useNavigate, useParams } from "react-router";

import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/auth-gate";
import { useUserStore } from "@/shared/stores/use-user-store";
import { cloneSharedCanvas, formatCanvasHistoryError } from "@/shared/api/canvas-history";

import { CanvasGestureRenderWindow } from "./components/canvas-gesture-render-window";
import { CanvasLeaferGraphicsLayer } from "./components/canvas-leafer-graphics-layer";
import { CanvasNode } from "./components/canvas-node";
import { CanvasNodeErrorBoundary } from "./components/canvas-node-error-boundary";
import { CanvasTextEditorModal } from "./components/canvas-text-editor-modal";
import { CanvasStackFocusOverlay } from "./components/canvas-stack-focus-overlay";
import { extractNodePrimaryVisual } from "@/features/canvas/editor/node-registry";
import { getStackCoverMembers, isStackGroupNode } from "@/features/canvas/lib/canvas-stack";
import { FullscreenPreview } from "./components/canvas-fullscreen-preview";
import { CharacterCardEditorModal, ProductCardEditorModal } from "@/features/assets";
import {
    normalizeCharacterCardData,
    normalizeProductCardData,
} from "@/features/canvas/lib/canvas-anchor-cards";
import { ConnectionPath } from "./components/canvas-connections";
import { CanvasZoomControls } from "./components/canvas-zoom-controls";
import { CanvasMediaRuntimeProvider } from "./components/canvas-media-runtime";
import { normalizeCanvasConnectionStyle } from "@/features/canvas/lib/canvas-connection-geometry";
import { useCanvasRenderWindow } from "./hooks/use-canvas-render-window";
import { extractGroupFolderCoverNodes, getCanvasHiddenNodeIds } from "./utils/canvas-group";
import { isHiddenBatchConnectionEndpoint } from "./utils/canvas-node-helpers";
import { createAudioPlaybackService } from "../media/application/audio-playback";
import { createAudioWaveformService } from "../media/application/audio-waveform";
import { createBrowserAudioPlaybackChannel } from "../media/adapters/playback-channel";
import { createBrowserAudioWaveformPort } from "../media/adapters/waveform";
import { InfiniteCanvas } from "./components/mfncanvas";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { getPublicCanvasShare } from "../services/api/canvas-share";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type CanvasProject, type ViewportTransform } from "@/shared/types/canvas";

const EMPTY_NODES: CanvasNodeData[] = [];
const EMPTY_CONNECTIONS: CanvasProject["connections"] = [];
const EMPTY_STRING_SET: ReadonlySet<string> = new Set();
const noop = () => undefined;
const preventDefaultContextMenu = (event: ReactMouseEvent) => event.preventDefault();

/** 合并当前渲染窗口节点与手势预览节点，保持分组背板先于普通节点渲染。 */
function mergeSharedVisibleNodes(
    visibleNodes: CanvasNodeData[],
    visibleNodeIds: ReadonlySet<string>,
    gestureNodes: CanvasNodeData[],
    hiddenIds: ReadonlySet<string>,
) {
    const merged = gestureNodes.length
        ? [...visibleNodes, ...gestureNodes.filter((node) => !visibleNodeIds.has(node.id))]
        : visibleNodes;
    const visible = hiddenIds.size ? merged.filter((node) => !hiddenIds.has(node.id)) : merged;
    const groups = visible.filter((node) => node.type === CanvasNodeType.Group);
    const regular = visible.filter((node) => node.type !== CanvasNodeType.Group);
    return [...groups, ...regular];
}

/** 画布公开只读分享页组合根：零双轨复用主画布虚拟化渲染窗口、Leafer 连线层与单槽视频解码器。 */
export default function SharedCanvasPage() {
    const { message } = App.useApp();
    const navigate = useNavigate();
    const { token = "" } = useParams();
    const user = useUserStore((state) => state.user);
    const loggedIn = Boolean(user && user.role !== "guest");
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const containerRef = useRef<HTMLDivElement>(null);
    const [project, setProject] = useState<CanvasProject | null>(null);
    const [loading, setLoading] = useState(true);
    const [cloning, setCloning] = useState(false);
    const [loadError, setLoadError] = useState("");
    const [viewport, setViewport] = useState<ViewportTransform>({ x: 0, y: 0, k: 1 });
    const [size, setSize] = useState({ width: 1200, height: 720 });
    const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null);
    const [activeVideoNodeId, setActiveVideoNodeId] = useState<string | null>(null);
    const [textEditorNodeId, setTextEditorNodeId] = useState<string | null>(null);
    const [anchorCardModalNodeId, setAnchorCardModalNodeId] = useState<string | null>(null);
    const [previewNodeId, setPreviewNodeId] = useState<string | null>(null);
    const [activeStackFocusId, setActiveStackFocusId] = useState<string | null>(null);
    const mediaRuntime = useMemo(() => ({
        playback: createAudioPlaybackService(createBrowserAudioPlaybackChannel()),
        waveform: createAudioWaveformService(createBrowserAudioWaveformPort()),
        persistNodeMetadata: () => false,
    }), []);
    useEffect(() => () => mediaRuntime.playback.dispose(), [mediaRuntime]);

    useEffect(() => {
        let active = true;
        setLoading(true);
        setLoadError("");
        setSelectedNodeId(null);
        setActiveVideoNodeId(null);
        setPreviewNodeId(null);
        setActiveStackFocusId(null);
        getPublicCanvasShare(token)
            .then(({ project: nextProject }) => {
                if (!active) return;
                setProject(nextProject);
                setViewport(nextProject.viewport?.k ? nextProject.viewport : { x: 0, y: 0, k: 1 });
            })
            .catch((error) => {
                if (active) setLoadError(error instanceof Error ? error.message : "分享链接无效或已失效");
            })
            .finally(() => {
                if (active) setLoading(false);
            });
        return () => {
            active = false;
        };
    }, [token]);

    useEffect(() => {
        if (loading || !project) return;
        const container = containerRef.current;
        if (!container) return;
        const updateSize = () => {
            const rect = container.getBoundingClientRect();
            if (rect.width <= 0 || rect.height <= 0) return;
            setSize((current) =>
                current.width === rect.width && current.height === rect.height
                    ? current
                    : { width: rect.width, height: rect.height },
            );
        };
        updateSize();
        if (typeof ResizeObserver === "undefined") return;
        const observer = new ResizeObserver(updateSize);
        observer.observe(container);
        return () => observer.disconnect();
    }, [loading, project]);

    const nodes = project?.nodes ?? EMPTY_NODES;
    const connections = project?.connections ?? EMPTY_CONNECTIONS;
    const connectionStyle = normalizeCanvasConnectionStyle(project?.connectionStyle);
    const hiddenRenderNodeIds = useMemo(() => getCanvasHiddenNodeIds(nodes), [nodes]);
    const selectedNodeIds = useMemo<ReadonlySet<string>>(
        () => (selectedNodeId ? new Set([selectedNodeId]) : EMPTY_STRING_SET),
        [selectedNodeId],
    );
    const { visibleNodes, visibleNodeIds, nodeRenderLODById, queryGesturePreview, nodeById } = useCanvasRenderWindow({
        nodes,
        connections,
        viewport,
        size,
        hiddenIds: hiddenRenderNodeIds,
        selectedNodeIds,
        dialogNodeId: null,
        containerRef,
    });
    const groupChildCountById = useMemo(() => {
        const counts = new Map<string, number>();
        for (const node of nodes) {
            if (node.type !== CanvasNodeType.Group && node.metadata?.groupId) {
                counts.set(node.metadata.groupId, (counts.get(node.metadata.groupId) || 0) + 1);
            }
        }
        return counts;
    }, [nodes]);
    const groupCoverNodesById = useMemo(() => {
        const grouped = new Map<string, CanvasNodeData[]>();
        for (const node of nodes) {
            if (node.type !== CanvasNodeType.Group && node.metadata?.groupId) {
                const list = grouped.get(node.metadata.groupId);
                if (list) list.push(node);
                else grouped.set(node.metadata.groupId, [node]);
            }
        }
        const covers = new Map<string, CanvasNodeData[]>();
        for (const [groupId, children] of grouped) {
            const owner = nodeById.get(groupId);
            if (isStackGroupNode(owner)) {
                covers.set(groupId, getStackCoverMembers(nodes, groupId, 3));
            } else {
                covers.set(groupId, extractGroupFolderCoverNodes(children));
            }
        }
        return covers;
    }, [nodeById, nodes]);
    const connectedNodesByNodeId = useMemo(() => {
        const map = new Map<string, CanvasNodeData[]>();
        for (const edge of connections) {
            const source = nodeById.get(edge.fromNodeId);
            if (!source) continue;
            const list = map.get(edge.toNodeId);
            if (list) list.push(source);
            else map.set(edge.toNodeId, [source]);
        }
        return map;
    }, [connections, nodeById]);
    const allDisplayNodes = useMemo(
        () => (hiddenRenderNodeIds.size ? nodes.filter((node) => !hiddenRenderNodeIds.has(node.id)) : nodes),
        [hiddenRenderNodeIds, nodes],
    );
    const handleNodeMouseDown = useCallback((event: ReactPointerEvent, nodeId: string) => {
        event.stopPropagation();
        setSelectedNodeId(nodeId);
    }, []);
    const handleOpenTextEditor = useCallback((node: CanvasNodeData) => {
        setSelectedNodeId(node.id);
        setTextEditorNodeId(node.id);
    }, []);
    const handleEditAnchorCard = useCallback((node: CanvasNodeData) => {
        setSelectedNodeId(node.id);
        setAnchorCardModalNodeId(node.id);
    }, []);
    const handleViewImage = useCallback((node: CanvasNodeData) => {
        setSelectedNodeId(node.id);
        if (node.type === CanvasNodeType.Audio) return;
        const primaryVisual = extractNodePrimaryVisual(node);
        const hasVisual = Boolean(
            primaryVisual?.content ||
                primaryVisual?.previewUrl ||
                primaryVisual?.storageKey ||
                node.metadata?.content ||
                node.metadata?.storageKey ||
                node.metadata?.previewContent,
        );
        if (!hasVisual) {
            return;
        }
        setActiveVideoNodeId(null);
        setPreviewNodeId(node.id);
    }, []);
    const handleOpenStackFocus = useCallback((stackId: string) => {
        setSelectedNodeId(stackId);
        setActiveStackFocusId(stackId);
    }, []);
    const handlePreviewStackMember = useCallback(
        (member: CanvasNodeData) => {
            if (member.type === CanvasNodeType.Text) {
                setActiveStackFocusId(null);
                handleOpenTextEditor(member);
                return;
            }
            if (member.type === CanvasNodeType.Character || member.type === CanvasNodeType.Product) {
                const primaryVisual = extractNodePrimaryVisual(member);
                if (primaryVisual?.content || primaryVisual?.previewUrl || primaryVisual?.storageKey) {
                    handleViewImage(member);
                } else {
                    setActiveStackFocusId(null);
                    handleEditAnchorCard(member);
                }
                return;
            }
            handleViewImage(member);
        },
        [handleEditAnchorCard, handleOpenTextEditor, handleViewImage],
    );
    const handleDownloadPreview = useCallback((node: CanvasNodeData) => {
        const url = node.metadata?.content || node.metadata?.previewContent || "";
        if (!url) return;
        const link = document.createElement("a");
        link.href = url;
        link.download = node.title || "media";
        link.rel = "noopener noreferrer";
        link.target = "_blank";
        link.click();
    }, []);
    const handleActivateVideo = useCallback((nodeId: string) => {
        setActiveVideoNodeId(nodeId);
    }, []);
    const handleDeactivateVideo = useCallback((nodeId: string) => {
        setActiveVideoNodeId((current) => (current === nodeId ? null : current));
    }, []);
    const handleCanvasDeselect = useCallback(() => {
        setSelectedNodeId(null);
        setActiveVideoNodeId(null);
        setPreviewNodeId(null);
        setActiveStackFocusId(null);
    }, []);
    useEffect(() => {
        if (!activeVideoNodeId) return;
        if (!nodeById.has(activeVideoNodeId) || hiddenRenderNodeIds.has(activeVideoNodeId)) {
            setActiveVideoNodeId(null);
        }
    }, [activeVideoNodeId, hiddenRenderNodeIds, nodeById]);

    useEffect(() => {
        if (!previewNodeId) return;
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key === "Escape") setPreviewNodeId(null);
        };
        window.addEventListener("keydown", handleKeyDown);
        return () => window.removeEventListener("keydown", handleKeyDown);
    }, [previewNodeId]);

    const filterConnections = useCallback(
        (items: CanvasConnection[]) =>
            items.filter((connection) => {
                if (hiddenRenderNodeIds.has(connection.fromNodeId) || hiddenRenderNodeIds.has(connection.toNodeId)) return false;
                const from = nodeById.get(connection.fromNodeId);
                const to = nodeById.get(connection.toNodeId);
                return Boolean(from && to && !isHiddenBatchConnectionEndpoint(from, nodes) && !isHiddenBatchConnectionEndpoint(to, nodes));
            }),
        [hiddenRenderNodeIds, nodeById, nodes],
    );
    const visibleConnections = useMemo(() => filterConnections(connections), [connections, filterConnections]);
    const textEditorNode = textEditorNodeId ? nodeById.get(textEditorNodeId) || null : null;
    const anchorCardModalNode = anchorCardModalNodeId ? nodeById.get(anchorCardModalNodeId) || null : null;
    const previewNode = previewNodeId ? nodeById.get(previewNodeId) || null : null;
    // 只读分享页同样完整计算选中节点的关联节点与连线高亮。
    const relatedHighlight = useMemo(() => {
        const nodeIds = new Set<string>();
        const connectionIds = new Set<string>();
        if (!selectedNodeId) return { nodeIds, connectionIds };
        for (const connection of visibleConnections) {
            if (connection.fromNodeId !== selectedNodeId && connection.toNodeId !== selectedNodeId) continue;
            connectionIds.add(connection.id);
            const otherId = connection.fromNodeId === selectedNodeId ? connection.toNodeId : connection.fromNodeId;
            if (nodeById.has(otherId)) nodeIds.add(otherId);
        }
        return { nodeIds, connectionIds };
    }, [nodeById, selectedNodeId, visibleConnections]);

    const fitContent = () => {
        const container = containerRef.current;
        if (!container || !allDisplayNodes.length) {
            setViewport({ x: 0, y: 0, k: 1 });
            return;
        }
        const rect = container.getBoundingClientRect();
        const left = Math.min(...allDisplayNodes.map((node) => node.position.x));
        const top = Math.min(...allDisplayNodes.map((node) => node.position.y));
        const right = Math.max(...allDisplayNodes.map((node) => node.position.x + node.width));
        const bottom = Math.max(...allDisplayNodes.map((node) => node.position.y + node.height));
        const scale = Math.min(1, Math.max(0.05, Math.min((rect.width - 100) / Math.max(right - left, 1), (rect.height - 120) / Math.max(bottom - top, 1))));
        setViewport({ x: rect.width / 2 - ((left + right) / 2) * scale, y: rect.height / 2 - ((top + bottom) / 2) * scale, k: scale });
    };

    const handleCloneToMyCanvas = async () => {
        if (cloning) return;
        if (!loggedIn) {
            message.warning(LOGIN_REQUIRED_MESSAGE);
            navigate(`/login?redirect=${encodeURIComponent(window.location.pathname)}`);
            return;
        }
        setCloning(true);
        try {
            const created = await cloneSharedCanvas(token);
            message.success(`已克隆画布「${created.title}」`);
            navigate(`/canvas/${created.id}`);
        } catch (error) {
            const errMsg = formatCanvasHistoryError(error, "克隆画布失败，请稍后重试");
            if (errMsg) message.error(errMsg);
        } finally {
            setCloning(false);
        }
    };

    if (loading) {
        return (
            <div className="grid h-dvh place-items-center" style={{ background: theme.canvas.background, color: theme.node.text }}>
                正在打开共享画布
            </div>
        );
    }
    if (loadError || !project) {
        return (
            <div className="grid h-dvh place-items-center px-5" style={{ background: theme.canvas.background, color: theme.node.text }}>
                <div className="space-y-3 text-center">
                    <div className="text-lg font-semibold">分享链接不可用</div>
                    <div className="text-sm" style={{ color: theme.node.muted }}>
                        {loadError || "分享链接无效或已失效"}
                    </div>
                    <Link to="/">
                        <Button>返回首页</Button>
                    </Link>
                </div>
            </div>
        );
    }

    return (
        <CanvasMediaRuntimeProvider value={mediaRuntime}>
        <main className="relative h-dvh overflow-hidden" style={{ background: theme.canvas.background, color: theme.node.text }}>
            <header className="pointer-events-none absolute inset-x-0 top-0 z-20 flex h-16 items-center justify-between px-5">
                <div className="pointer-events-auto flex min-w-0 items-center gap-3">
                    <Share2 className="size-4" style={{ color: theme.node.muted }} />
                    <span className="max-w-[45vw] truncate text-base font-semibold">{project.title || "共享画布"}</span>
                    <span className="inline-flex items-center gap-1 text-xs" style={{ color: theme.node.muted }}>
                        <Eye className="size-3.5" />
                        只读分享
                    </span>
                </div>
                <div className="pointer-events-auto flex items-center gap-2">
                    <Button type="primary" loading={cloning} icon={<Copy className="size-4" />} onClick={() => void handleCloneToMyCanvas()}>
                        克隆到我的画布
                    </Button>
                    {!loggedIn ? (
                        <Link to={`/login?redirect=${encodeURIComponent(window.location.pathname)}`}>
                            <Button type="text" icon={<LogIn className="size-4" />}>
                                登录
                            </Button>
                        </Link>
                    ) : null}
                </div>
            </header>
            <InfiniteCanvas
                containerRef={containerRef}
                viewport={viewport}
                tool="pan"
                allowNodeInteractionInPan
                backgroundMode={project.backgroundMode || "lines"}
                onViewportChange={setViewport}
                onCanvasDeselect={handleCanvasDeselect}
            >
                <CanvasGestureRenderWindow
                    containerRef={containerRef}
                    viewport={viewport}
                    size={size}
                    query={queryGesturePreview}
                    connections={visibleConnections}
                    filterConnections={filterConnections}
                >
                    {(gestureNodes, gestureConnections) => {
                        const renderedNodes = mergeSharedVisibleNodes(visibleNodes, visibleNodeIds, gestureNodes, hiddenRenderNodeIds);
                        const gestureIds = gestureNodes.length ? new Set(gestureNodes.map((node) => node.id)) : null;
                        // 静态普通连线统一由 Leafer 底层绘制，SVG 仅挂载当前选中节点命中的关联流光边（常态 0 SVG 连线 DOM）。
                        const activeRelatedConnections = relatedHighlight.connectionIds.size
                            ? gestureConnections.filter((connection) => relatedHighlight.connectionIds.has(connection.id))
                            : EMPTY_CONNECTIONS;
                        return (
                            <>
                                <CanvasLeaferGraphicsLayer
                                    containerRef={containerRef}
                                    viewport={viewport}
                                    theme={theme}
                                    connections={gestureConnections}
                                    connectionStyle={connectionStyle}
                                    nodeById={nodeById}
                                    selectionBox={null}
                                    selectedNodeIds={EMPTY_STRING_SET}
                                />
                                <svg className="pointer-events-none absolute left-0 top-0 z-[6] h-[10000px] w-[10000px] overflow-visible">
                                    {activeRelatedConnections.map((connection) => {
                                        const from = nodeById.get(connection.fromNodeId);
                                        const to = nodeById.get(connection.toNodeId);
                                        if (!from || !to) return null;
                                        return (
                                            <ConnectionPath
                                                key={connection.id}
                                                connection={connection}
                                                from={from}
                                                to={to}
                                                active
                                                connectionStyle={connectionStyle}
                                                visualMode="hover-only"
                                                readOnly
                                                onSelect={noop}
                                            />
                                        );
                                    })}
                                </svg>
                                {renderedNodes.map((node: CanvasNodeData) => (
                                    <CanvasNodeErrorBoundary key={node.id} node={node} projectId={project.id} readOnly>
                                        <CanvasNode
                                            data={node}
                                            scale={viewport.k}
                                            renderLOD={gestureIds?.has(node.id) ? "preview" : nodeRenderLODById.get(node.id) || "full"}
                                            mediaActive={activeVideoNodeId === node.id}
                                            onMediaPlayRequest={handleActivateVideo}
                                            onMediaDeactivate={handleDeactivateVideo}
                                            isSelected={selectedNodeId === node.id}
                                            isRelated={relatedHighlight.nodeIds.has(node.id)}
                                            isFocusRelated={false}
                                            isConnectionTarget={false}
                                            isConnecting={false}
                                            groupChildCount={groupChildCountById.get(node.id) || 0}
                                            groupCoverNodes={groupCoverNodesById.get(node.id) ?? EMPTY_NODES}
                                            showPanel={false}
                                            showImageInfo={Boolean(project.showImageInfo)}
                                            readOnly
                                            connectedNodes={connectedNodesByNodeId.get(node.id) ?? EMPTY_NODES}
                                            onMouseDown={handleNodeMouseDown}
                                            onHoverStart={noop}
                                            onHoverEnd={noop}
                                            onConnectStart={noop}
                                            onResize={noop}
                                            onContentChange={noop}
                                            onTitleChange={noop}
                                            onViewImage={handleViewImage}
                                            onOpenTextEditor={handleOpenTextEditor}
                                            onEditAnchorCard={handleEditAnchorCard}
                                            onOpenStackFocus={handleOpenStackFocus}
                                            onContextMenu={preventDefaultContextMenu}
                                        />
                                    </CanvasNodeErrorBoundary>
                                ))}
                            </>
                        );
                    }}
                </CanvasGestureRenderWindow>
            </InfiniteCanvas>
            {textEditorNode ? <CanvasTextEditorModal node={textEditorNode} open readOnly onClose={() => setTextEditorNodeId(null)} onChange={() => undefined} /> : null}
            {anchorCardModalNode?.type === CanvasNodeType.Character ? (
                <CharacterCardEditorModal
                    open
                    readOnly
                    value={normalizeCharacterCardData({
                        ...anchorCardModalNode.metadata?.characterCard,
                        name: anchorCardModalNode.metadata?.characterCard?.name || anchorCardModalNode.title,
                    })}
                    title={`角色卡详情 · ${anchorCardModalNode.title || "角色卡"}`}
                    onClose={() => setAnchorCardModalNodeId(null)}
                    onSubmit={() => undefined}
                />
            ) : null}
            {anchorCardModalNode?.type === CanvasNodeType.Product ? (
                <ProductCardEditorModal
                    open
                    readOnly
                    value={normalizeProductCardData({
                        ...anchorCardModalNode.metadata?.productCard,
                        name: anchorCardModalNode.metadata?.productCard?.name || anchorCardModalNode.title,
                    })}
                    title={`商品卡详情 · ${anchorCardModalNode.title || "商品卡"}`}
                    onClose={() => setAnchorCardModalNodeId(null)}
                    onSubmit={() => undefined}
                />
            ) : null}
            {previewNode && previewNode.type !== CanvasNodeType.Audio ? (() => {
                const primaryVisual = extractNodePrimaryVisual(previewNode);
                const src =
                    primaryVisual?.content ||
                    primaryVisual?.previewUrl ||
                    previewNode.metadata?.content ||
                    previewNode.metadata?.previewContent ||
                    "";
                const storageKey = primaryVisual?.storageKey ?? previewNode.metadata?.storageKey;
                if (!src && !storageKey) return null;
                return (
                    <FullscreenPreview
                        src={src}
                        storageKey={storageKey}
                        alt={primaryVisual?.label || previewNode.title || "预览"}
                        isVideo={previewNode.type === CanvasNodeType.Video}
                        isPanorama={previewNode.type === CanvasNodeType.Panorama}
                        proxyGeneratedPanorama={previewNode.type === CanvasNodeType.Panorama && Boolean(previewNode.metadata?.taskId) && !previewNode.metadata?.storageKey}
                        onDownload={() => handleDownloadPreview(previewNode)}
                        onClose={() => setPreviewNodeId(null)}
                    />
                );
            })() : null}
            <CanvasStackFocusOverlay
                stackId={activeStackFocusId}
                nodes={nodes}
                containerRef={containerRef}
                viewport={viewport}
                readOnly
                onClose={() => setActiveStackFocusId(null)}
                onUnstack={noop}
                onTakeMember={noop}
                onPromoteCover={noop}
                onPreviewMember={handlePreviewStackMember}
            />
            <CanvasZoomControls className="!bottom-4 !left-4 z-20" scale={viewport.k} onScaleChange={(scale) => setViewport((current) => ({ ...current, k: scale }))} onFitContent={fitContent} />
        </main>
        </CanvasMediaRuntimeProvider>
    );
}
