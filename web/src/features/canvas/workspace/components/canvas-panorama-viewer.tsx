import { useEffect, useRef, useState } from "react";
import type { PointerEvent as ReactPointerEvent } from "react";
import { App } from "antd";
import { Camera, Compass, Loader2, Maximize2, Move } from "lucide-react";
import { SYSTEM, Viewer } from "@photo-sphere-viewer/core";
import "@photo-sphere-viewer/core/index.css";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { getProxyUrl } from "@/shared/media/image-storage";
import { useThemeStore } from "@/shared/stores/use-theme-store";

export type PanoramaFourViewItem = {
    label: string;
    yawDeg: number;
    blob: Blob;
};

type CanvasPanoramaViewerProps = {
    src: string;
    alt: string;
    proxyGeneratedPanorama?: boolean;
    expandOnDoubleClick?: boolean;
    immersive?: boolean;
    onMoveStart?: (event: ReactPointerEvent<HTMLButtonElement>) => void;
    onOpen?: () => void;
    /** 截取当前全景视角为 PNG Blob。 */
    onCaptureCurrentView?: (blob: Blob) => void | Promise<void>;
    /** 一键导出前/右/后/左四向视图 PNG Blob 列表。 */
    onExportFourViews?: (views: PanoramaFourViewItem[]) => void | Promise<void>;
};

type PanoramaSurfaceProps = {
    src: string;
    alt: string;
    proxyGeneratedPanorama: boolean;
    viewerEntry: PanoramaViewerEntry;
    viewerRef: React.MutableRefObject<Viewer | null>;
    onStatusChange?: (status: "loading" | "ready" | "error") => void;
};

const MAX_ACTIVE_PANORAMA_VIEWERS = 4;

const FOUR_VIEW_SPECS: Array<{ label: string; yawDeg: number; yawRad: number }> = [
    { label: "前视图", yawDeg: 0, yawRad: 0 },
    { label: "右视图", yawDeg: 90, yawRad: Math.PI / 2 },
    { label: "后视图", yawDeg: 180, yawRad: Math.PI },
    { label: "左视图", yawDeg: 270, yawRad: (Math.PI * 3) / 2 },
];

type PanoramaViewerEntry = {
    setActive: (active: boolean) => void;
};

const activePanoramaViewers: PanoramaViewerEntry[] = [];

function registerPanoramaViewer(entry: PanoramaViewerEntry) {
    if (activePanoramaViewers.includes(entry)) return true;
    if (activePanoramaViewers.length >= MAX_ACTIVE_PANORAMA_VIEWERS) {
        entry.setActive(false);
        return false;
    }

    activePanoramaViewers.push(entry);
    entry.setActive(true);
    return true;
}

function activatePanoramaViewer(entry: PanoramaViewerEntry) {
    const index = activePanoramaViewers.indexOf(entry);
    if (index >= 0) activePanoramaViewers.splice(index, 1);

    activePanoramaViewers.push(entry);
    entry.setActive(true);

    if (activePanoramaViewers.length > MAX_ACTIVE_PANORAMA_VIEWERS) {
        activePanoramaViewers.shift()?.setActive(false);
    }
}

function releasePanoramaViewer(entry: PanoramaViewerEntry) {
    const index = activePanoramaViewers.indexOf(entry);
    if (index >= 0) activePanoramaViewers.splice(index, 1);
}

type InternalThreeRendererCarrier = {
    renderer?: {
        render?: (scene: unknown, camera: unknown) => void;
    };
    scene?: unknown;
    camera?: unknown;
    __renderLoop?: (timestamp: number) => void;
};

function forceSyncRender(viewer: Viewer) {
    viewer.needsUpdate();
    const internal = viewer.renderer as unknown as InternalThreeRendererCarrier | undefined;
    if (internal?.renderer?.render && internal.scene && internal.camera) {
        internal.renderer.render(internal.scene, internal.camera);
        return;
    }
    if (typeof internal?.__renderLoop === "function") {
        internal.__renderLoop(performance.now());
    }
}

function waitNextFrame(): Promise<void> {
    return new Promise((resolve) => {
        requestAnimationFrame(() => resolve());
    });
}

const PANORAMA_CORS_EXPORT_ERROR_MESSAGE = "全景图来源缺少跨域配置（S3/对象存储未开启 CORS），无法直接导出视角截图";

function isCanvasTaintedCorsError(error: unknown): boolean {
    if (!error) return false;
    if (error instanceof DOMException && error.name === "SecurityError") return true;
    const name = typeof error === "object" && "name" in error ? String((error as { name?: unknown }).name || "") : "";
    if (name === "SecurityError") return true;
    const message = error instanceof Error ? error.message : String(error);
    return /tainted|securityerror|cross-?origin|cors|insecure/i.test(message);
}

function formatPanoramaExportError(error: unknown, fallback: string): string {
    if (isCanvasTaintedCorsError(error)) return PANORAMA_CORS_EXPORT_ERROR_MESSAGE;
    if (error instanceof Error && error.message.trim()) return error.message;
    return fallback;
}

/**
 * 同帧强制刷新 Three.js 渲染缓冲后读取 `.psv-canvas` 导出 PNG Blob，
 * 配合 `preserveDrawingBuffer: true` 双重防止 WebGL 缓冲区清空截出黑图；
 * 若在等待帧期间组件卸载或 Viewer 已销毁返回 null，遇跨域污染给出明确 CORS 提示。
 */
async function captureViewerFrameBlob(viewer: Viewer, isAlive: () => boolean): Promise<Blob | null> {
    await waitNextFrame();
    if (!isAlive()) return null;
    forceSyncRender(viewer);

    const canvas = viewer.container?.querySelector<HTMLCanvasElement>(".psv-canvas");
    if (!canvas) {
        throw new Error("未找到全景渲染画布");
    }

    return new Promise<Blob>((resolve, reject) => {
        try {
            canvas.toBlob((blob) => {
                if (!blob) {
                    reject(new Error("全景视角截图编码失败"));
                    return;
                }
                resolve(blob);
            }, "image/png");
        } catch (error) {
            if (isCanvasTaintedCorsError(error)) {
                reject(new Error(PANORAMA_CORS_EXPORT_ERROR_MESSAGE));
                return;
            }
            reject(error instanceof Error ? error : new Error("全景视角截图编码失败"));
        }
    });
}

function PanoramaSurface({ src, alt, proxyGeneratedPanorama, viewerEntry, viewerRef, onStatusChange }: PanoramaSurfaceProps) {
    const containerRef = useRef<HTMLDivElement>(null);
    const [status, setStatus] = useState<"loading" | "ready" | "error">("loading");
    const panoramaSrc = proxyGeneratedPanorama ? getProxyUrl(src) : src;

    useEffect(() => {
        onStatusChange?.(status);
    }, [onStatusChange, status]);

    useEffect(() => {
        const container = containerRef.current;
        if (!container) return;

        if (!registerPanoramaViewer(viewerEntry)) return;
        setStatus("loading");
        let viewer: Viewer | null = null;

        function handleReady() {
            setStatus("ready");
        }

        function handleError() {
            setStatus("error");
            destroyAndReleaseViewer();
        }

        function destroyViewer() {
            const currentViewer = viewer;
            if (!currentViewer) return;
            viewer = null;
            if (viewerRef.current === currentViewer) {
                viewerRef.current = null;
            }
            currentViewer.removeEventListener("ready", handleReady);
            currentViewer.removeEventListener("panorama-error", handleError);
            const contextLoss = currentViewer.container.querySelector<HTMLCanvasElement>(".psv-canvas")?.getContext("webgl2")?.getExtension("WEBGL_lose_context");
            try {
                currentViewer.destroy();
            } finally {
                contextLoss?.loseContext();
            }
        }

        function destroyAndReleaseViewer() {
            try {
                destroyViewer();
            } finally {
                releasePanoramaViewer(viewerEntry);
            }
        }

        try {
            SYSTEM.load();
            viewer = new Viewer({
                container,
                panorama: panoramaSrc,
                navbar: false,
                mousewheel: true,
                mousemove: true,
                touchmoveTwoFingers: false,
                moveInertia: false,
                defaultZoomLvl: 50,
                minFov: 25,
                maxFov: 110,
                rendererParameters: {
                    preserveDrawingBuffer: true,
                },
            });
            viewerRef.current = viewer;
            viewer.addEventListener("ready", handleReady);
            viewer.addEventListener("panorama-error", handleError);
        } catch {
            destroyAndReleaseViewer();
            container.replaceChildren();
            setStatus("error");
            return;
        }

        return destroyViewer;
    }, [panoramaSrc, viewerEntry, viewerRef]);

    return (
        <div className="relative h-full w-full overflow-hidden">
            {status === "error" ? (
                <img src={src} alt={alt} draggable={false} className="pointer-events-none absolute inset-0 h-full w-full select-none object-contain" />
            ) : null}
            <div ref={containerRef} className="absolute inset-0 transition-opacity duration-200" style={{ opacity: status === "ready" ? 1 : 0 }} />
            {status === "loading" ? <div className="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/20 text-xs text-white/80">正在加载全景图...</div> : null}
            {status === "error" ? <div className="pointer-events-none absolute inset-x-0 bottom-3 text-center text-xs text-white/80">全景图加载失败</div> : null}
        </div>
    );
}

export default function CanvasPanoramaViewer({
    src,
    alt,
    proxyGeneratedPanorama = false,
    expandOnDoubleClick = false,
    immersive = false,
    onMoveStart,
    onOpen,
    onCaptureCurrentView,
    onExportFourViews,
}: CanvasPanoramaViewerProps) {
    const { message } = App.useApp();
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const controlStyle = { background: theme.toolbar.panel, color: theme.toolbar.item };
    const [active, setActive] = useState<boolean | null>(null);
    const [surfaceKey, setSurfaceKey] = useState(0);
    const [surfaceStatus, setSurfaceStatus] = useState<"loading" | "ready" | "error">("loading");
    const [busyAction, setBusyAction] = useState<"capture" | "four-views" | null>(null);
    const viewerEntryRef = useRef<PanoramaViewerEntry>({ setActive });
    const viewerRef = useRef<Viewer | null>(null);
    const mountedRef = useRef(true);

    useEffect(() => {
        mountedRef.current = true;
        return () => {
            mountedRef.current = false;
        };
    }, []);

    useEffect(() => {
        const entry = viewerEntryRef.current;
        if (immersive) activatePanoramaViewer(entry);
        else registerPanoramaViewer(entry);
        return () => releasePanoramaViewer(entry);
    }, [immersive]);

    const activate = () => {
        const entry = viewerEntryRef.current;
        const shouldRetry = active === true && !activePanoramaViewers.includes(entry);
        activatePanoramaViewer(entry);
        if (shouldRetry) setSurfaceKey((current) => current + 1);
    };

    const handleCaptureCurrent = async () => {
        const viewer = viewerRef.current;
        if (!viewer || !onCaptureCurrentView || busyAction) return;
        const isAlive = () => mountedRef.current && viewerRef.current === viewer;
        setBusyAction("capture");
        try {
            const blob = await captureViewerFrameBlob(viewer, isAlive);
            if (!blob || !isAlive()) return;
            await onCaptureCurrentView(blob);
        } catch (error) {
            if (mountedRef.current) {
                message.error(formatPanoramaExportError(error, "截取全景当前视角失败"));
            }
        } finally {
            if (mountedRef.current) {
                setBusyAction(null);
            }
        }
    };

    const handleExportFourViews = async () => {
        const viewer = viewerRef.current;
        if (!viewer || !onExportFourViews || busyAction) return;
        const isAlive = () => mountedRef.current && viewerRef.current === viewer;
        setBusyAction("four-views");
        let originalPosition: ReturnType<Viewer["getPosition"]> | null = null;
        try {
            originalPosition = viewer.getPosition();
            const views: PanoramaFourViewItem[] = [];
            for (const spec of FOUR_VIEW_SPECS) {
                if (!isAlive()) return;
                viewer.rotate({ yaw: spec.yawRad, pitch: 0 });
                const blob = await captureViewerFrameBlob(viewer, isAlive);
                if (!blob || !isAlive()) return;
                views.push({ label: spec.label, yawDeg: spec.yawDeg, blob });
            }
            if (!isAlive()) return;
            await onExportFourViews(views);
        } catch (error) {
            if (mountedRef.current) {
                message.error(formatPanoramaExportError(error, "导出全景四向视图失败"));
            }
        } finally {
            if (originalPosition && viewerRef.current === viewer) {
                try {
                    viewer.rotate(originalPosition);
                    viewer.needsUpdate();
                } catch {
                    // Viewer 在异步导出期间已被销毁时静默忽略复位操作。
                }
            }
            if (mountedRef.current) {
                setBusyAction(null);
            }
        }
    };

    const canExport = active === true && surfaceStatus === "ready";
    const showExportControls = Boolean(onCaptureCurrentView || onExportFourViews) && canExport;

    const surface =
        active === null ? null : active ? (
            <PanoramaSurface
                key={surfaceKey}
                src={src}
                alt={alt}
                proxyGeneratedPanorama={proxyGeneratedPanorama}
                viewerEntry={viewerEntryRef.current}
                viewerRef={viewerRef}
                onStatusChange={setSurfaceStatus}
            />
        ) : (
            <img src={src} alt={alt} draggable={false} className="pointer-events-none h-full w-full select-none object-contain" />
        );

    const exportToolbar = showExportControls ? (
        <div
            className="absolute bottom-3 right-3 z-20 flex items-center gap-1.5"
            onClick={(event) => event.stopPropagation()}
            onMouseDown={(event) => event.stopPropagation()}
            onDoubleClick={(event) => event.stopPropagation()}
        >
            {onCaptureCurrentView ? (
                <button
                    type="button"
                    disabled={busyAction !== null}
                    title="截取当前视角"
                    aria-label="截取当前视角"
                    className="inline-flex h-8 items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium opacity-85 shadow-xs backdrop-blur transition-opacity hover:opacity-100 disabled:opacity-50"
                    style={controlStyle}
                    onClick={() => void handleCaptureCurrent()}
                >
                    {busyAction === "capture" ? <Loader2 className="size-3.5 animate-spin" /> : <Camera className="size-3.5" />}
                    {immersive ? <span>截取当前视角</span> : null}
                </button>
            ) : null}
            {onExportFourViews ? (
                <button
                    type="button"
                    disabled={busyAction !== null}
                    title="导出四向视图（前/右/后/左）"
                    aria-label="导出四向视图"
                    className="inline-flex h-8 items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium opacity-85 shadow-xs backdrop-blur transition-opacity hover:opacity-100 disabled:opacity-50"
                    style={controlStyle}
                    onClick={() => void handleExportFourViews()}
                >
                    {busyAction === "four-views" ? <Loader2 className="size-3.5 animate-spin" /> : <Compass className="size-3.5" />}
                    {immersive ? <span>导出四向视图</span> : null}
                </button>
            ) : null}
        </div>
    ) : null;

    if (immersive)
        return (
            <div
                className="relative h-full w-full overflow-hidden"
                data-canvas-no-zoom
                tabIndex={-1}
                autoFocus
                onClick={(event) => event.stopPropagation()}
                onMouseDown={(event) => event.stopPropagation()}
                onPointerEnter={activate}
                onPointerDown={(event) => {
                    activate();
                    event.stopPropagation();
                }}
                onWheel={(event) => event.stopPropagation()}
                onDoubleClick={(event) => event.stopPropagation()}
                onContextMenu={(event) => {
                    event.preventDefault();
                    event.stopPropagation();
                }}
            >
                {surface}
                {exportToolbar}
            </div>
        );

    return (
        <div
            className="relative h-full w-full overflow-hidden"
            data-canvas-no-zoom
            onClick={(event) => event.stopPropagation()}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerEnter={activate}
            onPointerDown={(event) => {
                activate();
                event.stopPropagation();
            }}
            onWheel={(event) => event.stopPropagation()}
            onDoubleClick={(event) => {
                if (!expandOnDoubleClick || !onOpen) return;
                event.stopPropagation();
                onOpen();
            }}
        >
            {surface}
            {onMoveStart ? (
                <button
                    type="button"
                    title="拖动节点"
                    aria-label="拖动节点"
                    className="absolute left-2 top-2 z-20 flex size-7 cursor-grab items-center justify-center rounded-md opacity-70 backdrop-blur transition-opacity hover:opacity-100 active:cursor-grabbing"
                    style={controlStyle}
                    onPointerDown={(event) => {
                        event.preventDefault();
                        onMoveStart(event);
                    }}
                    onDoubleClick={(event) => event.stopPropagation()}
                >
                    <Move className="size-3.5" />
                </button>
            ) : null}
            {onOpen ? (
                <button
                    type="button"
                    title="沉浸式查看"
                    aria-label="沉浸式查看"
                    className="absolute bottom-2 left-2 z-20 flex size-7 items-center justify-center rounded-md opacity-70 backdrop-blur transition-opacity hover:opacity-100"
                    style={controlStyle}
                    onClick={(event) => {
                        event.stopPropagation();
                        onOpen();
                    }}
                    onMouseDown={(event) => event.stopPropagation()}
                    onDoubleClick={(event) => event.stopPropagation()}
                >
                    <Maximize2 className="size-3.5" />
                </button>
            ) : null}
            {exportToolbar}
        </div>
    );
}
