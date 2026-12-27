import { useCallback, useEffect, useMemo, useRef, useState, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent } from "react";
import { Button } from "antd";
import { Eye, LogIn, Share2 } from "lucide-react";
import { Link, useParams } from "react-router";

import { CanvasNode } from "./components/canvas-node";
import { CanvasTextEditorModal } from "./components/canvas-text-editor-modal";
import { ConnectionPath } from "./components/canvas-connections";
import { CanvasZoomControls } from "./components/canvas-zoom-controls";
import { CanvasMediaRuntimeProvider } from "./components/canvas-media-runtime";
import { createAudioPlaybackService } from "../media/application/audio-playback";
import { createAudioWaveformService } from "../media/application/audio-waveform";
import { createBrowserAudioPlaybackChannel } from "../media/adapters/playback-channel";
import { createBrowserAudioWaveformPort } from "../media/adapters/waveform";
import { InfiniteCanvas } from "./components/mfncanvas";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { getPublicCanvasShare } from "../services/api/canvas-share";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasNodeData, CanvasProject, ViewportTransform } from "@/shared/types/canvas";

const EMPTY_NODES: CanvasNodeData[] = [];
const EMPTY_CONNECTIONS: CanvasProject["connections"] = [];
const noop = () => undefined;
const preventDefaultContextMenu = (event: ReactMouseEvent) => event.preventDefault();

/** 画布公开只读分享页组合根：装配浏览器音频适配器与只读画布视图。 */
export default function SharedCanvasPage() {
    const { token = "" } = useParams();
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const containerRef = useRef<HTMLDivElement>(null);
    const [project, setProject] = useState<CanvasProject | null>(null);
    const [loading, setLoading] = useState(true);
    const [loadError, setLoadError] = useState("");
    const [viewport, setViewport] = useState<ViewportTransform>({ x: 0, y: 0, k: 1 });
    const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null);
    const [textEditorNodeId, setTextEditorNodeId] = useState<string | null>(null);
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

    const nodes = project?.nodes ?? EMPTY_NODES;
    const connections = project?.connections ?? EMPTY_CONNECTIONS;
    const handleNodeMouseDown = useCallback((event: ReactPointerEvent, nodeId: string) => {
        event.stopPropagation();
        setSelectedNodeId(nodeId);
    }, []);
    const handleOpenTextEditor = useCallback((node: CanvasNodeData) => {
        setSelectedNodeId(node.id);
        setTextEditorNodeId(node.id);
    }, []);
    const nodeById = useMemo(() => new Map(nodes.map((node) => [node.id, node])), [nodes]);
    const textEditorNode = textEditorNodeId ? nodeById.get(textEditorNodeId) || null : null;
    // 只读分享页同样完整计算选中节点的关联节点与连线高亮。
    const relatedHighlight = useMemo(() => {
        const nodeIds = new Set<string>();
        const connectionIds = new Set<string>();
        if (!selectedNodeId) return { nodeIds, connectionIds };
        for (const connection of connections) {
            if (connection.fromNodeId !== selectedNodeId && connection.toNodeId !== selectedNodeId) continue;
            connectionIds.add(connection.id);
            const otherId = connection.fromNodeId === selectedNodeId ? connection.toNodeId : connection.fromNodeId;
            if (nodeById.has(otherId)) nodeIds.add(otherId);
        }
        return { nodeIds, connectionIds };
    }, [connections, nodeById, selectedNodeId]);

    const fitContent = () => {
        const container = containerRef.current;
        if (!container || !nodes.length) {
            setViewport({ x: 0, y: 0, k: 1 });
            return;
        }
        const rect = container.getBoundingClientRect();
        const left = Math.min(...nodes.map((node) => node.position.x));
        const top = Math.min(...nodes.map((node) => node.position.y));
        const right = Math.max(...nodes.map((node) => node.position.x + node.width));
        const bottom = Math.max(...nodes.map((node) => node.position.y + node.height));
        const scale = Math.min(1, Math.max(0.05, Math.min((rect.width - 100) / Math.max(right - left, 1), (rect.height - 120) / Math.max(bottom - top, 1))));
        setViewport({ x: rect.width / 2 - ((left + right) / 2) * scale, y: rect.height / 2 - ((top + bottom) / 2) * scale, k: scale });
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
                <Link to="/login" className="pointer-events-auto">
                    <Button type="text" icon={<LogIn className="size-4" />}>
                        登录
                    </Button>
                </Link>
            </header>
            <InfiniteCanvas
                containerRef={containerRef}
                viewport={viewport}
                tool="pan"
                allowNodeInteractionInPan
                backgroundMode={project.backgroundMode || "lines"}
                onViewportChange={setViewport}
                onCanvasDeselect={() => setSelectedNodeId(null)}
            >
                <svg className="pointer-events-none absolute overflow-visible">
                    {connections.map((connection) => {
                        const from = nodeById.get(connection.fromNodeId);
                        const to = nodeById.get(connection.toNodeId);
                        if (!from || !to) return null;
                        return <ConnectionPath key={connection.id} connection={connection} from={from} to={to} active={relatedHighlight.connectionIds.has(connection.id)} onSelect={noop} />;
                    })}
                </svg>
                {nodes.map((node: CanvasNodeData) => (
                    <CanvasNode
                        key={node.id}
                        data={node}
                        scale={viewport.k}
                        isSelected={selectedNodeId === node.id}
                        isRelated={relatedHighlight.nodeIds.has(node.id)}
                        isFocusRelated={false}
                        isConnectionTarget={false}
                        isConnecting={false}
                        showPanel={false}
                        showImageInfo={Boolean(project.showImageInfo)}
                        readOnly
                        onMouseDown={handleNodeMouseDown}
                        onHoverStart={noop}
                        onHoverEnd={noop}
                        onConnectStart={noop}
                        onResize={noop}
                        onContentChange={noop}
                        onTitleChange={noop}
                        onOpenTextEditor={handleOpenTextEditor}
                        onContextMenu={preventDefaultContextMenu}
                    />
                ))}
            </InfiniteCanvas>
            {textEditorNode ? <CanvasTextEditorModal node={textEditorNode} open readOnly onClose={() => setTextEditorNodeId(null)} onChange={() => undefined} /> : null}
            <CanvasZoomControls className="!bottom-4 !left-4 z-20" scale={viewport.k} onScaleChange={(scale) => setViewport((current) => ({ ...current, k: scale }))} onFitContent={fitContent} />
        </main>
        </CanvasMediaRuntimeProvider>
    );
}
