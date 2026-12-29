import { useCallback, useEffect, useRef, useState } from "react";
import type { KeyboardEvent as ReactKeyboardEvent, PointerEvent as ReactPointerEvent } from "react";
import { App } from "antd";
import { Camera, Compass, Globe, Loader2, Maximize2, Move, RotateCcw, X } from "lucide-react";

import { isAbortError } from "@/shared/lib/abort-error";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { getProxyUrl, loadCorsSafeImageElement } from "@/shared/media/image-storage";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { PanoramaProjection } from "../utils/canvas-panorama";

export type PanoramaFourViewItem = {
    label: string;
    yawDeg: number;
    blob: Blob;
};

type PanoramaView = { lon: number; lat: number };

type PanoramaViewportController = {
    /** 同步重渲染当前视口帧并编码为 PNG Blob，规避跨帧清空黑图与 rAF 竞态。 */
    captureCurrentBlob: () => Promise<Blob>;
    /** 同步以方形画幅渲染指定朝向并导出 PNG Blob，随后还原视口尺寸与朝向。 */
    captureSquareAt: (lonDeg: number, latDeg: number, size: number) => Promise<Blob>;
    getView: () => PanoramaView;
    setView: (lonDeg: number, latDeg: number) => void;
    nudgeView: (dLonDeg: number, dLatDeg: number) => void;
};

type CanvasPanoramaViewerProps = {
    src: string;
    alt: string;
    proxyGeneratedPanorama?: boolean;
    projection?: PanoramaProjection;
    onProjectionChange?: (mode: PanoramaProjection) => void;
    expandOnDoubleClick?: boolean;
    immersive?: boolean;
    /** 可选来源标识（如「预览自上游图片」），由组件内统一排版避免与拖拽手柄重叠。 */
    sourceBadge?: string;
    onMoveStart?: (event: ReactPointerEvent<HTMLButtonElement>) => void;
    onOpen?: () => void;
    /** 截取当前全景视角为 PNG Blob。 */
    onCaptureCurrentView?: (blob: Blob) => void | Promise<void>;
    /** 一键导出前/右/后/左四向视图 PNG Blob 列表。 */
    onExportFourViews?: (views: PanoramaFourViewItem[]) => void | Promise<void>;
};

const MAX_ACTIVE_PANORAMA_VIEWERS = 4;
const PANORAMA_RADIUS = 500;
const PANORAMA_FOV_MIN = 25;
const PANORAMA_FOV_MAX = 110;
const PANORAMA_KEY_STEP = 6;
const PANORAMA_FOUR_VIEW_SIZE = 1024;
const PANORAMA_INERTIA_DAMPING = 0.92;
const PANORAMA_INERTIA_STOP_EPSILON = 0.015;
const PANORAMA_MAX_INERTIA_VELOCITY = 4.5;
const PANORAMA_INERTIA_IDLE_CUTOFF_MS = 120;
const PANORAMA_PINCH_FOV_SCALE = 0.12;
const PANORAMA_CORS_EXPORT_ERROR_MESSAGE = "全景图来源缺少跨域配置（S3/对象存储未开启 CORS），无法直接导出视角截图";
const PANORAMA_LOAD_FAILED_MESSAGE = "全景加载失败（图片可能不支持跨域读取或资源不可用）";

const FOUR_VIEW_SPECS: Array<{ label: string; yawDeg: number }> = [
    { label: "前视图", yawDeg: 0 },
    { label: "右视图", yawDeg: 90 },
    { label: "后视图", yawDeg: 180 },
    { label: "左视图", yawDeg: 270 },
];

type PanoramaViewerEntry = {
    deactivate: () => void;
};

/**
 * 画布内活跃的非全屏全景实例队列（上限 4 个），防 WebGL 上下文耗尽；
 * 当全屏环视打开时自动让画布内节点退回静态预览，保证上下文数量不翻倍。
 */
const activeInlineViewers: PanoramaViewerEntry[] = [];

function claimInlineViewerSlot(entry: PanoramaViewerEntry) {
    const existing = activeInlineViewers.indexOf(entry);
    if (existing >= 0) activeInlineViewers.splice(existing, 1);
    activeInlineViewers.push(entry);
    while (activeInlineViewers.length > MAX_ACTIVE_PANORAMA_VIEWERS) {
        activeInlineViewers.shift()?.deactivate();
    }
}

function releaseInlineViewerSlot(entry: PanoramaViewerEntry) {
    const existing = activeInlineViewers.indexOf(entry);
    if (existing >= 0) activeInlineViewers.splice(existing, 1);
}

function deactivateAllInlineViewers() {
    while (activeInlineViewers.length > 0) {
        activeInlineViewers.shift()?.deactivate();
    }
}

export type PanoramaGeometrySpec =
    | { kind: "sphere"; radius: number; widthSegments: number; heightSegments: number; maxLat: number; initialFov: number }
    | { kind: "cylinder"; radius: number; height: number; radialSegments: number; maxLat: number; initialFov: number };

/**
 * 根据投影模式与原图真实宽高计算 WebGL 几何体参数：
 * - `sphere`：标准 720° 球面内壁，俯仰范围 ±85°；
 * - `cylinder`：开放式 360° 柱面内壁，按真实宽高比自适应柱高与安全仰俯角，兼容 1:1 / 16:9 / 4:1 等任意图片。
 */
export function buildPanoramaGeometrySpec(projection: PanoramaProjection, imgWidth: number, imgHeight: number): PanoramaGeometrySpec {
    if (projection === "sphere") {
        return {
            kind: "sphere",
            radius: PANORAMA_RADIUS,
            widthSegments: 64,
            heightSegments: 40,
            maxLat: 85,
            initialFov: 75,
        };
    }
    const safeWidth = Math.max(1, imgWidth || 1);
    const safeHeight = Math.max(1, imgHeight || 1);
    const aspect = Math.max(0.5, Math.min(8, safeWidth / safeHeight));
    const idealHeight = (2 * Math.PI * PANORAMA_RADIUS) / aspect;
    const height = Math.min(1800, Math.max(320, Math.round(idealHeight)));
    const halfVerticalDeg = (Math.atan(height / 2 / PANORAMA_RADIUS) * 180) / Math.PI;
    const maxLat = Math.max(5, Math.min(45, Math.round(halfVerticalDeg - 10)));
    const initialFov = Math.min(75, Math.max(45, Math.round(halfVerticalDeg * 1.4)));
    return {
        kind: "cylinder",
        radius: PANORAMA_RADIUS,
        height,
        radialSegments: 64,
        maxLat,
        initialFov,
    };
}

function clamp(value: number, min: number, max: number) {
    return Math.max(min, Math.min(max, value));
}

function isLocalOrRelativePanoramaUrl(url: string): boolean {
    return url.startsWith("/") || url.startsWith("data:") || url.startsWith("blob:");
}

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

function canvasToPngBlob(canvas: HTMLCanvasElement): Promise<Blob> {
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

type PanoramaViewportProps = {
    url: string;
    projection: PanoramaProjection;
    allowWheelZoom: boolean;
    autoFocus: boolean;
    initialView: PanoramaView | null;
    controllerRef: React.MutableRefObject<PanoramaViewportController | null>;
    onReady: () => void;
    onError: (reason: string) => void;
};

/**
 * 原生 Three.js 全景渲染器：
 * - 动态按需加载 `three`（独立分包，不进主包）；
 * - 节点内不消费滚轮（留给画布缩放），仅全屏模式消费滚轮调视场角；
 * - 卸载时显式释放几何体、材质、纹理并调用 `forceContextLoss()`，杜绝 WebGL 上下文泄漏。
 */
function PanoramaViewport({
    url,
    projection,
    allowWheelZoom,
    autoFocus,
    initialView,
    controllerRef,
    onReady,
    onError,
}: PanoramaViewportProps) {
    const hostRef = useRef<HTMLDivElement>(null);
    const onReadyRef = useRef(onReady);
    const onErrorRef = useRef(onError);
    onReadyRef.current = onReady;
    onErrorRef.current = onError;
    const initialViewRef = useRef(initialView);
    initialViewRef.current = initialView;
    const [loading, setLoading] = useState(true);

    useEffect(() => {
        if (autoFocus) hostRef.current?.focus({ preventScroll: true });
    }, [autoFocus]);

    useEffect(() => {
        const host = hostRef.current;
        if (!host) return;

        let disposed = false;
        let renderFrameId = 0;
        let inertiaFrameId = 0;
        const abortController = new AbortController();
        const teardowns: Array<() => void> = [];
        setLoading(true);

        void (async () => {
            try {
                const [THREE, image] = await Promise.all([
                    import("three"),
                    loadCorsSafeImageElement(url, abortController.signal),
                ]);
                if (disposed) return;

                const spec = buildPanoramaGeometrySpec(projection, image.naturalWidth || image.width, image.naturalHeight || image.height);
                const maxLat = spec.maxLat;
                let lon = initialViewRef.current?.lon ?? 0;
                let lat = clamp(initialViewRef.current?.lat ?? 0, -maxLat, maxLat);
                let fov = spec.initialFov;

                // 截图与四向导出要求渲染缓冲跨帧可读，开启 preserveDrawingBuffer。
                const renderer = new THREE.WebGLRenderer({ antialias: true, preserveDrawingBuffer: true });
                renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2));
                const scene = new THREE.Scene();
                const camera = new THREE.PerspectiveCamera(fov, 1, 0.1, 2200);

                const texture = new THREE.Texture(image);
                texture.colorSpace = THREE.SRGBColorSpace;
                texture.needsUpdate = true;

                // 内壁翻转 X 轴使贴图左右正向，并旋转对齐使初始 lon=0 正对原图水平中心。
                const geometry =
                    spec.kind === "sphere"
                        ? new THREE.SphereGeometry(spec.radius, spec.widthSegments, spec.heightSegments)
                        : new THREE.CylinderGeometry(spec.radius, spec.radius, spec.height, spec.radialSegments, 1, true);
                geometry.scale(-1, 1, 1);
                geometry.rotateY(spec.kind === "sphere" ? Math.PI : -Math.PI / 2);

                const material = new THREE.MeshBasicMaterial({ map: texture });
                scene.add(new THREE.Mesh(geometry, material));

                const canvas = renderer.domElement;
                canvas.style.cssText = "width:100%;height:100%;display:block;cursor:grab;touch-action:none";
                host.appendChild(canvas);

                const applyView = () => {
                    const phi = THREE.MathUtils.degToRad(90 - lat);
                    const theta = THREE.MathUtils.degToRad(lon);
                    camera.lookAt(
                        PANORAMA_RADIUS * Math.sin(phi) * Math.cos(theta),
                        PANORAMA_RADIUS * Math.cos(phi),
                        PANORAMA_RADIUS * Math.sin(phi) * Math.sin(theta),
                    );
                };

                const renderOnce = () => {
                    applyView();
                    renderer.render(scene, camera);
                };

                // 按需单帧调度：静止时 0 requestAnimationFrame 空转，仅交互/尺寸变化/惯性减速期渲染。
                const scheduleRender = () => {
                    if (disposed || renderFrameId !== 0) return;
                    renderFrameId = requestAnimationFrame(() => {
                        renderFrameId = 0;
                        if (disposed) return;
                        renderOnce();
                    });
                };

                const activePointers = new Map<number, { x: number; y: number }>();
                let primaryPointerId: number | null = null;
                let lastX = 0;
                let lastY = 0;
                let pinchPrevDistance: number | null = null;
                let velLon = 0;
                let velLat = 0;
                let lastMoveTime = 0;
                let lastInertiaTime = 0;

                const stopInertia = () => {
                    if (inertiaFrameId !== 0) {
                        cancelAnimationFrame(inertiaFrameId);
                        inertiaFrameId = 0;
                    }
                    velLon = 0;
                    velLat = 0;
                };

                const startInertia = () => {
                    if (disposed || inertiaFrameId !== 0) return;
                    lastInertiaTime = performance.now();
                    const step = () => {
                        inertiaFrameId = 0;
                        if (disposed || activePointers.size > 0) return;
                        const now = performance.now();
                        const frameFactor = clamp((now - lastInertiaTime) / 16.67, 0.25, 3);
                        lastInertiaTime = now;
                        lon += velLon * frameFactor;
                        lat = clamp(lat + velLat * frameFactor, -maxLat, maxLat);
                        const decay = Math.pow(PANORAMA_INERTIA_DAMPING, frameFactor);
                        velLon *= decay;
                        velLat *= decay;
                        renderOnce();
                        if (Math.hypot(velLon, velLat) >= PANORAMA_INERTIA_STOP_EPSILON) {
                            inertiaFrameId = requestAnimationFrame(step);
                        } else {
                            velLon = 0;
                            velLat = 0;
                        }
                    };
                    inertiaFrameId = requestAnimationFrame(step);
                };

                const getPinchDistance = () => {
                    const iter = activePointers.values();
                    const first = iter.next().value;
                    const second = iter.next().value;
                    if (!first || !second) return 0;
                    return Math.hypot(second.x - first.x, second.y - first.y);
                };

                const onPointerDown = (event: PointerEvent) => {
                    if (event.pointerType === "mouse" && event.button !== 0) return;
                    stopInertia();
                    activePointers.set(event.pointerId, { x: event.clientX, y: event.clientY });
                    if (typeof canvas.setPointerCapture === "function") {
                        try {
                            canvas.setPointerCapture(event.pointerId);
                        } catch {
                            // 合成事件测试无有效 pointerId 时忽略。
                        }
                    }
                    if (activePointers.size === 1) {
                        primaryPointerId = event.pointerId;
                        lastX = event.clientX;
                        lastY = event.clientY;
                        lastMoveTime = performance.now();
                        pinchPrevDistance = null;
                        canvas.style.cursor = "grabbing";
                    } else if (activePointers.size >= 2) {
                        velLon = 0;
                        velLat = 0;
                        pinchPrevDistance = getPinchDistance();
                    }
                    host.focus({ preventScroll: true });
                    event.stopPropagation();
                };

                const onPointerMove = (event: PointerEvent) => {
                    if (!activePointers.has(event.pointerId)) return;
                    activePointers.set(event.pointerId, { x: event.clientX, y: event.clientY });

                    // 双指捏合缩放：动态计算两指间距差调整 FOV，绝不触发单指旋转跳变。
                    if (activePointers.size >= 2) {
                        const distance = getPinchDistance();
                        if (pinchPrevDistance !== null && distance > 0) {
                            const delta = pinchPrevDistance - distance;
                            if (delta !== 0) {
                                fov = clamp(fov + delta * PANORAMA_PINCH_FOV_SCALE, PANORAMA_FOV_MIN, PANORAMA_FOV_MAX);
                                camera.fov = fov;
                                camera.updateProjectionMatrix();
                                scheduleRender();
                            }
                        }
                        pinchPrevDistance = distance;
                        return;
                    }

                    if (event.pointerId !== primaryPointerId) return;
                    const dx = event.clientX - lastX;
                    const dy = event.clientY - lastY;
                    const dLon = -dx * 0.18;
                    const dLat = dy * 0.18;
                    lon += dLon;
                    lat = clamp(lat + dLat, -maxLat, maxLat);
                    lastX = event.clientX;
                    lastY = event.clientY;

                    const now = performance.now();
                    const dt = Math.max(8, now - lastMoveTime);
                    lastMoveTime = now;
                    const frameScale = 16.67 / dt;
                    velLon = clamp(velLon * 0.4 + dLon * frameScale * 0.6, -PANORAMA_MAX_INERTIA_VELOCITY, PANORAMA_MAX_INERTIA_VELOCITY);
                    velLat = clamp(velLat * 0.4 + dLat * frameScale * 0.6, -PANORAMA_MAX_INERTIA_VELOCITY, PANORAMA_MAX_INERTIA_VELOCITY);
                    scheduleRender();
                };

                const onPointerUp = (event: PointerEvent) => {
                    if (!activePointers.has(event.pointerId)) return;
                    activePointers.delete(event.pointerId);
                    if (typeof canvas.hasPointerCapture === "function" && canvas.hasPointerCapture(event.pointerId)) {
                        canvas.releasePointerCapture(event.pointerId);
                    }
                    if (activePointers.size === 1) {
                        // 双指松开一根时平滑退回单指拖拽基准，不触发惯性。
                        const [remainingId, remainingPos] = activePointers.entries().next().value!;
                        primaryPointerId = remainingId;
                        lastX = remainingPos.x;
                        lastY = remainingPos.y;
                        pinchPrevDistance = null;
                        velLon = 0;
                        velLat = 0;
                        return;
                    }
                    if (activePointers.size === 0) {
                        primaryPointerId = null;
                        pinchPrevDistance = null;
                        canvas.style.cursor = "grab";
                        const recentMove = performance.now() - lastMoveTime < PANORAMA_INERTIA_IDLE_CUTOFF_MS;
                        if (event.type !== "pointercancel" && recentMove && Math.hypot(velLon, velLat) >= PANORAMA_INERTIA_STOP_EPSILON) {
                            startInertia();
                        } else {
                            velLon = 0;
                            velLat = 0;
                        }
                    }
                };

                const onWheel = (event: WheelEvent) => {
                    if (!allowWheelZoom) return;
                    event.preventDefault();
                    event.stopPropagation();
                    fov = clamp(fov + event.deltaY * 0.05, PANORAMA_FOV_MIN, PANORAMA_FOV_MAX);
                    camera.fov = fov;
                    camera.updateProjectionMatrix();
                    scheduleRender();
                };

                canvas.addEventListener("pointerdown", onPointerDown);
                canvas.addEventListener("pointermove", onPointerMove);
                canvas.addEventListener("pointerup", onPointerUp);
                canvas.addEventListener("pointercancel", onPointerUp);
                if (allowWheelZoom) canvas.addEventListener("wheel", onWheel, { passive: false });

                const applyViewportSize = () => {
                    const width = Math.max(1, host.clientWidth || 1);
                    const height = Math.max(1, host.clientHeight || 1);
                    renderer.setSize(width, height, false);
                    camera.aspect = width / height;
                    camera.updateProjectionMatrix();
                };
                const resize = () => {
                    applyViewportSize();
                    scheduleRender();
                };
                const observer = typeof ResizeObserver !== "undefined" ? new ResizeObserver(resize) : null;
                observer?.observe(host);
                applyViewportSize();
                // 纹理与视口就绪后仅同步首帧绘制一次，之后保持静止零 rAF 空转。
                renderOnce();

                const controller: PanoramaViewportController = {
                    captureCurrentBlob: () => {
                        renderOnce();
                        return canvasToPngBlob(canvas);
                    },
                    captureSquareAt: async (lonDeg, latDeg, size) => {
                        const prevLon = lon;
                        const prevLat = lat;
                        const prevFov = fov;
                        try {
                            lon = lonDeg;
                            lat = clamp(latDeg, -maxLat, maxLat);
                            camera.fov = 90;
                            renderer.setSize(size, size, false);
                            camera.aspect = 1;
                            camera.updateProjectionMatrix();
                            renderOnce();
                            return await canvasToPngBlob(canvas);
                        } finally {
                            lon = prevLon;
                            lat = prevLat;
                            camera.fov = prevFov;
                            applyViewportSize();
                            renderOnce();
                        }
                    },
                    getView: () => ({ lon, lat }),
                    setView: (lonDeg, latDeg) => {
                        stopInertia();
                        lon = lonDeg;
                        lat = clamp(latDeg, -maxLat, maxLat);
                        renderOnce();
                    },
                    nudgeView: (dLonDeg, dLatDeg) => {
                        stopInertia();
                        lon += dLonDeg;
                        lat = clamp(lat + dLatDeg, -maxLat, maxLat);
                        renderOnce();
                    },
                };
                controllerRef.current = controller;

                teardowns.push(() => {
                    if (renderFrameId !== 0) cancelAnimationFrame(renderFrameId);
                    stopInertia();
                    observer?.disconnect();
                    canvas.removeEventListener("pointerdown", onPointerDown);
                    canvas.removeEventListener("pointermove", onPointerMove);
                    canvas.removeEventListener("pointerup", onPointerUp);
                    canvas.removeEventListener("pointercancel", onPointerUp);
                    if (allowWheelZoom) canvas.removeEventListener("wheel", onWheel);
                    canvas.remove();
                    geometry.dispose();
                    material.dispose();
                    texture.dispose();
                    if (controllerRef.current === controller) controllerRef.current = null;
                    // forceContextLoss 立即归还浏览器 WebGL 上下文配额。
                    renderer.forceContextLoss();
                    renderer.dispose();
                });

                setLoading(false);
                onReadyRef.current();
            } catch (error) {
                if (disposed || isAbortError(error)) return;
                setLoading(false);
                const reason = error instanceof Error && error.message.trim() ? error.message : PANORAMA_LOAD_FAILED_MESSAGE;
                onErrorRef.current(reason);
            }
        })();

        return () => {
            disposed = true;
            abortController.abort();
            teardowns.forEach((fn) => fn());
        };
    }, [allowWheelZoom, controllerRef, projection, url]);

    return (
        <div ref={hostRef} tabIndex={0} className="relative h-full w-full bg-black outline-none">
            {loading ? (
                <div className="pointer-events-none absolute inset-0 flex items-center justify-center gap-2 bg-black/65 text-xs text-white/85">
                    <Loader2 className="size-4 animate-spin" />
                    <span>全景加载中...</span>
                </div>
            ) : null}
        </div>
    );
}

export default function CanvasPanoramaViewer({
    src,
    alt,
    proxyGeneratedPanorama = false,
    projection = "sphere",
    onProjectionChange,
    expandOnDoubleClick = false,
    immersive = false,
    sourceBadge,
    onMoveStart,
    onOpen,
    onCaptureCurrentView,
    onExportFourViews,
}: CanvasPanoramaViewerProps) {
    const { message } = App.useApp();
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const controlStyle = { background: theme.toolbar.panel, color: theme.toolbar.item };

    // 节点内默认仅展示轻量静态预览图，点击「进入环视」才创建 WebGL 上下文；全屏模式自动进入环视。
    const [active, setActive] = useState(immersive);
    const [ready, setReady] = useState(false);
    const [failedReason, setFailedReason] = useState<string | null>(null);
    const [retrySeq, setRetrySeq] = useState(0);
    const [busyAction, setBusyAction] = useState<"capture" | "four-views" | null>(null);

    const controllerRef = useRef<PanoramaViewportController | null>(null);
    const lastViewRef = useRef<PanoramaView | null>(null);
    const mountedRef = useRef(true);
    const inlineEntryRef = useRef<PanoramaViewerEntry>({
        deactivate: () => {
            if (controllerRef.current) lastViewRef.current = controllerRef.current.getView();
            setActive(false);
            setReady(false);
        },
    });

    // 外部非同源图片在 WebGL 纹理拉取时经同源代理，彻底免疫未配 CORS 桶导致加载失败或导出污染。
    const panoramaSrc = proxyGeneratedPanorama || !isLocalOrRelativePanoramaUrl(src) ? getProxyUrl(src) : src;
    const projectionLabel = projection === "sphere" ? "720° 球面" : "360° 柱面";

    useEffect(() => {
        mountedRef.current = true;
        return () => {
            mountedRef.current = false;
        };
    }, []);

    // 上游换图后重置失败态，节点内退出环视避免旧纹理滞留。
    useEffect(() => {
        setFailedReason(null);
        setReady(false);
        lastViewRef.current = null;
        if (!immersive) {
            setActive(false);
        } else {
            setActive(true);
        }
    }, [immersive, src]);

    // 协调 WebGL 上下文槽位：全屏环视打开时自动让画布内节点退回静态预览；节点内同时最多活跃 4 个。
    useEffect(() => {
        if (immersive) {
            deactivateAllInlineViewers();
            return;
        }
        const entry = inlineEntryRef.current;
        if (active) {
            claimInlineViewerSlot(entry);
            return () => releaseInlineViewerSlot(entry);
        }
        releaseInlineViewerSlot(entry);
        return undefined;
    }, [active, immersive]);

    const rememberView = useCallback(() => {
        if (controllerRef.current) {
            lastViewRef.current = controllerRef.current.getView();
        }
    }, []);

    const enterPanorama = useCallback(() => {
        setFailedReason(null);
        setReady(false);
        setActive(true);
        setRetrySeq((seq) => seq + 1);
    }, []);

    const exitPanorama = useCallback(() => {
        rememberView();
        setActive(false);
        setReady(false);
    }, [rememberView]);

    const handleViewportReady = useCallback(() => {
        if (!mountedRef.current) return;
        setReady(true);
        setFailedReason(null);
    }, []);

    const handleViewportError = useCallback(
        (reason: string) => {
            if (!mountedRef.current) return;
            setReady(false);
            setFailedReason(reason);
            if (!immersive) {
                setActive(false);
            }
        },
        [immersive],
    );

    const handleCaptureCurrent = async () => {
        const controller = controllerRef.current;
        if (!controller || !onCaptureCurrentView || busyAction) return;
        const isAlive = () => mountedRef.current && controllerRef.current === controller;
        setBusyAction("capture");
        try {
            const blob = await controller.captureCurrentBlob();
            if (!isAlive()) return;
            await onCaptureCurrentView(blob);
        } catch (error) {
            if (mountedRef.current) {
                message.error(formatPanoramaExportError(error, "截取全景当前视角失败"));
            }
        } finally {
            if (mountedRef.current) setBusyAction(null);
        }
    };

    const handleExportFourViews = async () => {
        const controller = controllerRef.current;
        if (!controller || !onExportFourViews || busyAction) return;
        const isAlive = () => mountedRef.current && controllerRef.current === controller;
        setBusyAction("four-views");
        try {
            const views: PanoramaFourViewItem[] = [];
            for (const spec of FOUR_VIEW_SPECS) {
                if (!isAlive()) return;
                const blob = await controller.captureSquareAt(spec.yawDeg, 0, PANORAMA_FOUR_VIEW_SIZE);
                if (!isAlive()) return;
                views.push({ label: spec.label, yawDeg: spec.yawDeg, blob });
            }
            if (!isAlive()) return;
            await onExportFourViews(views);
        } catch (error) {
            if (mountedRef.current) {
                message.error(formatPanoramaExportError(error, "导出全景四向视图失败"));
            }
        } finally {
            if (mountedRef.current) setBusyAction(null);
        }
    };

    const handleKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
        const controller = controllerRef.current;
        if (!controller || !ready) return;
        const step = event.shiftKey ? PANORAMA_KEY_STEP * 2 : PANORAMA_KEY_STEP;
        let dLon = 0;
        let dLat = 0;
        if (event.key === "ArrowLeft") dLon = -step;
        else if (event.key === "ArrowRight") dLon = step;
        else if (event.key === "ArrowUp") dLat = step;
        else if (event.key === "ArrowDown") dLat = -step;
        else return;

        event.preventDefault();
        event.stopPropagation();
        controller.nudgeView(dLon, dLat);
    };

    const projectionToggle = onProjectionChange ? (
        <button
            type="button"
            title={projection === "sphere" ? "切换为 360° 柱面投影" : "切换为 720° 球面投影"}
            aria-label={projection === "sphere" ? "当前 720° 球面，点击切换 360° 柱面" : "当前 360° 柱面，点击切换 720° 球面"}
            className="inline-flex h-7 items-center gap-1 rounded-md px-2 text-[11px] font-medium opacity-85 backdrop-blur transition-opacity hover:opacity-100"
            style={controlStyle}
            onClick={(event) => {
                event.stopPropagation();
                rememberView();
                onProjectionChange(projection === "sphere" ? "cylinder" : "sphere");
            }}
            onMouseDown={(event) => event.stopPropagation()}
            onDoubleClick={(event) => event.stopPropagation()}
        >
            <Globe className="size-3.5" />
            <span>{projectionLabel}</span>
        </button>
    ) : null;

    // 节点静态预览态：零 WebGL 上下文，秒开，不拦截节点拖动与画布滚轮缩放。
    if (!immersive && !active) {
        return (
            <div
                className="relative h-full w-full overflow-hidden bg-black/85 outline-none"
                onDoubleClick={(event) => {
                    if (!expandOnDoubleClick || !onOpen) return;
                    event.stopPropagation();
                    onOpen();
                }}
            >
                <img src={src} alt={alt} draggable={false} className="pointer-events-none h-full w-full select-none object-cover opacity-90" />
                {sourceBadge ? (
                    <span className="pointer-events-none absolute left-2 top-2 z-20 rounded-md bg-black/60 px-2 py-0.5 text-[11px] text-white/90 backdrop-blur">
                        {sourceBadge}
                    </span>
                ) : null}
                {projectionToggle ? <div className="absolute right-2 top-2 z-20">{projectionToggle}</div> : null}
                <div
                    className="absolute inset-x-0 bottom-0 z-20 flex items-center justify-between gap-2 px-3 py-2"
                    style={{ background: "linear-gradient(to top, rgba(0,0,0,.85), rgba(0,0,0,.28))" }}
                    onMouseDown={(event) => event.stopPropagation()}
                    onDoubleClick={(event) => event.stopPropagation()}
                >
                    <span className="min-w-0 truncate text-[11px] text-white/90" style={{ textShadow: "0 1px 3px rgba(0,0,0,.85)" }}>
                        {failedReason ?? `${projectionLabel} · 全景预览`}
                    </span>
                    <div className="flex shrink-0 items-center gap-1.5">
                        {onOpen ? (
                            <button
                                type="button"
                                title="全屏环视"
                                aria-label="全屏环视"
                                className="flex size-7 items-center justify-center rounded-md bg-black/65 text-white/90 ring-1 ring-white/25 transition-colors hover:bg-black/85"
                                onClick={(event) => {
                                    event.stopPropagation();
                                    onOpen();
                                }}
                            >
                                <Maximize2 className="size-3.5" />
                            </button>
                        ) : null}
                        <button
                            type="button"
                            className="inline-flex h-7 items-center gap-1 rounded-md bg-black/75 px-2.5 text-[11px] font-medium text-white ring-1 ring-white/30 transition-colors hover:bg-black/95"
                            onClick={(event) => {
                                event.stopPropagation();
                                enterPanorama();
                            }}
                        >
                            {failedReason ? "重试环视" : "进入环视"}
                        </button>
                    </div>
                </div>
            </div>
        );
    }

    const showExportControls = ready && Boolean(onCaptureCurrentView || onExportFourViews);

    return (
        <div
            className="relative h-full w-full overflow-hidden bg-black outline-none"
            data-canvas-no-zoom={immersive ? "" : undefined}
            tabIndex={0}
            onKeyDown={handleKeyDown}
            onClick={(event) => event.stopPropagation()}
            onMouseDown={(event) => event.stopPropagation()}
            onDoubleClick={(event) => {
                if (immersive || !expandOnDoubleClick || !onOpen) return;
                event.stopPropagation();
                rememberView();
                onOpen();
            }}
            onContextMenu={
                immersive
                    ? (event) => {
                          event.preventDefault();
                          event.stopPropagation();
                      }
                    : undefined
            }
        >
            {failedReason && immersive ? (
                <div className="relative h-full w-full">
                    <img src={src} alt={alt} draggable={false} className="pointer-events-none h-full w-full select-none object-contain opacity-80" />
                    <div className="absolute inset-x-0 bottom-5 z-20 flex flex-col items-center gap-2 px-4">
                        <span className="rounded-md bg-black/75 px-3 py-1.5 text-xs text-white/90 backdrop-blur">{failedReason}</span>
                        <button
                            type="button"
                            className="rounded-md bg-white/15 px-3 py-1 text-xs font-medium text-white ring-1 ring-white/25 transition-colors hover:bg-white/25"
                            onClick={(event) => {
                                event.stopPropagation();
                                enterPanorama();
                            }}
                        >
                            重试加载
                        </button>
                    </div>
                </div>
            ) : (
                <PanoramaViewport
                    key={`${panoramaSrc}:${projection}:${retrySeq}`}
                    url={panoramaSrc}
                    projection={projection}
                    allowWheelZoom={immersive}
                    autoFocus={immersive}
                    initialView={lastViewRef.current}
                    controllerRef={controllerRef}
                    onReady={handleViewportReady}
                    onError={handleViewportError}
                />
            )}

            {/* 左上角：节点内提供拖拽手柄与来源徽标 */}
            {!immersive && (onMoveStart || sourceBadge) ? (
                <div className="absolute left-2 top-2 z-20 flex items-center gap-1.5">
                    {onMoveStart ? (
                        <button
                            type="button"
                            title="拖动节点"
                            aria-label="拖动节点"
                            className="flex size-7 cursor-grab items-center justify-center rounded-md opacity-80 backdrop-blur transition-opacity hover:opacity-100 active:cursor-grabbing"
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
                    {sourceBadge ? (
                        <span className="pointer-events-none rounded-md bg-black/60 px-2 py-0.5 text-[11px] text-white/90 backdrop-blur">
                            {sourceBadge}
                        </span>
                    ) : null}
                </div>
            ) : null}

            {/* 右上角：投影切换 + 重置视角 + 全屏/退出环视 */}
            <div
                className="absolute right-2 top-2 z-20 flex items-center gap-1.5"
                onClick={(event) => event.stopPropagation()}
                onMouseDown={(event) => event.stopPropagation()}
                onDoubleClick={(event) => event.stopPropagation()}
            >
                {projectionToggle}
                {ready ? (
                    <button
                        type="button"
                        title="重置视角"
                        aria-label="重置视角"
                        className="flex size-7 items-center justify-center rounded-md opacity-85 backdrop-blur transition-opacity hover:opacity-100"
                        style={controlStyle}
                        onClick={() => controllerRef.current?.setView(0, 0)}
                    >
                        <RotateCcw className="size-3.5" />
                    </button>
                ) : null}
                {!immersive && onOpen ? (
                    <button
                        type="button"
                        title="全屏环视"
                        aria-label="全屏环视"
                        className="flex size-7 items-center justify-center rounded-md opacity-85 backdrop-blur transition-opacity hover:opacity-100"
                        style={controlStyle}
                        onClick={() => {
                            rememberView();
                            onOpen();
                        }}
                    >
                        <Maximize2 className="size-3.5" />
                    </button>
                ) : null}
                {!immersive ? (
                    <button
                        type="button"
                        title="退出环视"
                        aria-label="退出环视"
                        className="flex size-7 items-center justify-center rounded-md bg-black/70 text-white/90 backdrop-blur transition-colors hover:bg-red-500/90"
                        onClick={exitPanorama}
                    >
                        <X className="size-3.5" />
                    </button>
                ) : null}
            </div>

            {/* 左下角：交互提示 */}
            {ready ? (
                <div className="pointer-events-none absolute bottom-2 left-2 z-20 rounded-md bg-black/55 px-2 py-0.5 text-[11px] text-white/80 backdrop-blur-sm">
                    {immersive ? `${projectionLabel} · 拖拽环视 · 方向键旋转 · 滚轮缩放` : `${projectionLabel} · 拖拽环视 · 方向键旋转`}
                </div>
            ) : null}

            {/* 右下角：视角截图与四向导出 */}
            {showExportControls ? (
                <div
                    className="absolute bottom-2 right-2 z-20 flex items-center gap-1.5"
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
                            className="inline-flex h-8 items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium opacity-90 shadow-xs backdrop-blur transition-opacity hover:opacity-100 disabled:opacity-50"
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
                            className="inline-flex h-8 items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium opacity-90 shadow-xs backdrop-blur transition-opacity hover:opacity-100 disabled:opacity-50"
                            style={controlStyle}
                            onClick={() => void handleExportFourViews()}
                        >
                            {busyAction === "four-views" ? <Loader2 className="size-3.5 animate-spin" /> : <Compass className="size-3.5" />}
                            {immersive ? <span>导出四向视图</span> : null}
                        </button>
                    ) : null}
                </div>
            ) : null}
        </div>
    );
}
