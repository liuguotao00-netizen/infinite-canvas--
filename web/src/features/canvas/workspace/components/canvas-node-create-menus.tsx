import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { ChevronRight, Images, Sparkles, Upload } from "lucide-react";

import { CANVAS_GLASS_BACKDROP_CLASS, canvasGlassPanelSurface, canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type Position, type ViewportTransform } from "@/shared/types/canvas";
import { getCanvasLiveViewport, subscribeCanvasGraphicsViewportPreview } from "@/features/canvas/viewport/live";
import type { CanvasOverlayBounds } from "@/features/canvas/lib/canvas-overlay-layout";
import { useCanvasOverlayLayer } from "./canvas-overlay-layer";
import { useCanvasOverlayLayout } from "./use-canvas-overlay-layout";

import { CANVAS_CONNECTION_CREATE_SPECS, CANVAS_GENERATE_SUBMENU_SPECS, CANVAS_TOP_LEVEL_CREATE_SPECS } from "@/features/canvas/editor/node-registry";
import type { PendingConnectionCreate } from "@/features/canvas/connection/draft";
import { getCanvasNodeIcon } from "./canvas-node-icons";

function renderCreateMenuIcon(type: CanvasNodeType) {
    const Icon = getCanvasNodeIcon(type);
    return <Icon className="size-5" />;
}

export function ConnectionCreateMenu({ pending, containerRef, onCreate, onClose, disabledReason }: { disabledReason: (type: CanvasNodeType) => string; pending: PendingConnectionCreate; containerRef: RefObject<HTMLDivElement | null>; onCreate: (type: CanvasNodeType) => void; onClose: () => void }) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const overlayLayer = useCanvasOverlayLayer("connection-create-menu");
    const overlayBounds = useCanvasOverlayLayout(containerRef);
    const menuRef = useRef<HTMLDivElement>(null);
    const [menuSize, setMenuSize] = useState({ width: 300, height: 360 });
    const placementRef = useRef({ position: pending.position, overlayBounds, menuSize });
    placementRef.current = { position: pending.position, overlayBounds, menuSize };

    useLayoutEffect(() => {
        if (!containerRef.current || !menuRef.current) return;
        const measure = () => {
            const rect = menuRef.current?.getBoundingClientRect();
            if (rect && rect.width > 0 && rect.height > 0) setMenuSize((current) => (current.width === rect.width && current.height === rect.height ? current : { width: rect.width, height: rect.height }));
        };
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(menuRef.current);
        return () => observer.disconnect();
    }, [containerRef]);

    useLayoutEffect(() => {
        const container = containerRef.current;
        const element = menuRef.current;
        if (!container || !element) return;
        const update = (liveViewport: ViewportTransform) => {
            const live = placementRef.current;
            const placement = computeMenuPlacement(live.position, liveViewport, live.overlayBounds, live.menuSize);
            element.style.left = `${placement.left}px`;
            element.style.top = `${placement.top}px`;
        };
        update(getCanvasLiveViewport(container));
        return subscribeCanvasGraphicsViewportPreview(container, update);
    }, [containerRef]);

    const placement = computeMenuPlacement(pending.position, containerRef.current ? getCanvasLiveViewport(containerRef.current) : { x: 0, y: 0, k: 1 }, overlayBounds, menuSize);
    return (
        <div
            ref={menuRef}
            className={`absolute w-[300px] rounded-[18px] border p-3 shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
            data-connection-create-menu
            data-canvas-no-zoom
            style={{ left: placement.left, top: placement.top, zIndex: overlayLayer.zIndex, ...canvasGlassPanelSurface(colorTheme) }}
            onPointerDownCapture={overlayLayer.activate}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            <div className="mb-2 flex items-center justify-between px-1">
                <span className="text-sm font-medium" style={{ color: theme.node.muted }}>
                    引用该节点生成
                </span>
                <button type="button" className="grid size-7 place-items-center rounded-lg text-base opacity-55 transition hover:bg-white/10 hover:opacity-100" onClick={onClose} aria-label="关闭">
                    ×
                </button>
            </div>
            <div className="grid gap-1">
                {CANVAS_CONNECTION_CREATE_SPECS.map((spec) => (
                    <ConnectionCreateOption
                        key={spec.type}
                        theme={theme}
                        icon={renderCreateMenuIcon(spec.type)}
                        title={spec.createMenu.title}
                        description={spec.createMenu.description}
                        reason={disabledReason(spec.type)}
                        onClick={() => onCreate(spec.type)}
                    />
                ))}
            </div>
        </div>
    );
}

export function ConnectionCreateOption({ theme, icon, title, description, onClick, reason }: { reason?: string; theme: (typeof canvasThemes)[keyof typeof canvasThemes]; icon: React.ReactNode; title: string; description?: string; onClick?: () => void }) {
    return (
        <button type="button" disabled={Boolean(reason)} title={reason || undefined} className="disabled:cursor-not-allowed disabled:opacity-60 flex h-16 w-full cursor-pointer items-center gap-3 rounded-2xl px-3 text-left transition" style={{ color: theme.node.text }} onClick={onClick} onMouseEnter={(event) => (event.currentTarget.style.background = theme.node.fill)} onMouseLeave={(event) => (event.currentTarget.style.background = "transparent")}>
            <span className="grid size-11 shrink-0 place-items-center rounded-xl" style={{ background: theme.node.fill, color: theme.node.muted }}>
                {icon}
            </span>
            <span className="min-w-0 flex-1">
                <span className="flex items-center gap-2 text-base font-semibold leading-5">{title}</span>
                {reason || description ? <span className="mt-1 block truncate text-sm" style={{ color: theme.node.muted }}>{reason || description}</span> : null}
            </span>
        </button>
    );
}

export function NodeCreateMenu({
    position,
    containerRef,
    onCreate,
    onUpload,
    onOpenAssetLibrary,
    onClose,
}: {
    position: Position;
    containerRef: RefObject<HTMLDivElement | null>;
    onCreate: (type: CanvasNodeType) => void;
    onUpload: () => void;
    onOpenAssetLibrary: () => void;
    onClose: () => void;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const menuRef = useRef<HTMLDivElement>(null);
    const [generateOpen, setGenerateOpen] = useState(false);
    const overlayLayer = useCanvasOverlayLayer("node-create-menu");
    const overlayBounds = useCanvasOverlayLayout(containerRef);
    const [menuSize, setMenuSize] = useState({ width: 300, height: 420 });
    const placementRef = useRef({ position, overlayBounds, menuSize });
    placementRef.current = { position, overlayBounds, menuSize };

    useLayoutEffect(() => {
        if (!containerRef.current || !menuRef.current) return;
        const measure = () => {
            const rect = menuRef.current?.getBoundingClientRect();
            if (rect && rect.width > 0 && rect.height > 0) setMenuSize((current) => (current.width === rect.width && current.height === rect.height ? current : { width: rect.width, height: rect.height }));
        };
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(menuRef.current);
        return () => observer.disconnect();
    }, [containerRef, generateOpen]);

    useLayoutEffect(() => {
        const container = containerRef.current;
        const element = menuRef.current;
        if (!container || !element) return;
        const update = (liveViewport: ViewportTransform) => {
            const live = placementRef.current;
            const placement = computeMenuPlacement(live.position, liveViewport, live.overlayBounds, live.menuSize);
            element.style.left = `${placement.left}px`;
            element.style.top = `${placement.top}px`;
        };
        update(getCanvasLiveViewport(container));
        return subscribeCanvasGraphicsViewportPreview(container, update);
    }, [containerRef]);

    useEffect(() => {
        const handlePointerDown = (event: PointerEvent) => {
            if (menuRef.current && !menuRef.current.contains(event.target as Node)) onClose();
        };
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            event.stopPropagation();
            onClose();
        };
        document.addEventListener("pointerdown", handlePointerDown, true);
        window.addEventListener("keydown", handleKeyDown, true);
        return () => {
            document.removeEventListener("pointerdown", handlePointerDown, true);
            window.removeEventListener("keydown", handleKeyDown, true);
        };
    }, [onClose]);

    const placement = computeMenuPlacement(position, containerRef.current ? getCanvasLiveViewport(containerRef.current) : { x: 0, y: 0, k: 1 }, overlayBounds, menuSize);
    const submenuOnLeft = overlayBounds.right - (placement.left + Math.min(menuSize.width || 300, 300)) < 288;
    return (
        <div ref={menuRef} className={`absolute w-[300px] rounded-[18px] border p-3 shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`} data-canvas-no-zoom data-node-create-menu style={{ left: placement.left, top: placement.top, zIndex: overlayLayer.zIndex, ...canvasGlassPanelSurface(colorTheme) }} onPointerDownCapture={overlayLayer.activate} onPointerDown={(event) => event.stopPropagation()}>
            <div className="mb-2 flex items-center justify-between px-1">
                <span className="text-sm font-medium" style={{ color: theme.node.muted }}>添加节点</span>
                <button type="button" className="grid size-7 place-items-center rounded-lg opacity-55 transition hover:opacity-100" onClick={onClose} aria-label="关闭">×</button>
            </div>
            <div className="grid gap-1">
                <div className="relative" onMouseEnter={() => setGenerateOpen(true)} onMouseLeave={() => setGenerateOpen(false)}>
                    <button
                        type="button"
                        className="flex h-16 w-full cursor-pointer items-center gap-3 rounded-2xl px-3 text-left transition"
                        style={{ color: theme.node.text, background: generateOpen ? theme.node.fill : "transparent" }}
                        aria-haspopup="menu"
                        aria-expanded={generateOpen}
                        onClick={() => setGenerateOpen(true)}
                    >
                        <span className="grid size-11 shrink-0 place-items-center rounded-xl" style={{ background: theme.node.fill, color: theme.node.muted }}>
                            <Sparkles className="size-5" />
                        </span>
                        <span className="min-w-0 flex-1">
                            <span className="flex items-center gap-2 text-base font-semibold leading-5">创建节点</span>
                            <span className="mt-1 block truncate text-sm" style={{ color: theme.node.muted }}>文本、图片、视频</span>
                        </span>
                        <ChevronRight className="size-4 shrink-0" style={{ color: theme.node.muted }} />
                    </button>
                    {generateOpen ? (
                        <div
                            data-node-submenu
                            className={`absolute top-0 w-[280px] ${submenuOnLeft ? "right-full pr-2" : "left-full pl-2"}`}
                            role="menu"
                        >
                            <div className={`grid gap-1 rounded-[18px] border p-3 shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`} style={canvasGlassPanelSurface(colorTheme)} onPointerDown={(event) => event.stopPropagation()}>
                                {CANVAS_GENERATE_SUBMENU_SPECS.map((spec) => (
                                    <ConnectionCreateOption
                                        key={spec.type}
                                        theme={theme}
                                        icon={renderCreateMenuIcon(spec.type)}
                                        title={spec.createMenu.title}
                                        description={spec.createMenu.description}
                                        onClick={() => onCreate(spec.type)}
                                    />
                                ))}
                            </div>
                        </div>
                    ) : null}
                </div>
                {CANVAS_TOP_LEVEL_CREATE_SPECS.map((spec) => (
                    <ConnectionCreateOption
                        key={spec.type}
                        theme={theme}
                        icon={renderCreateMenuIcon(spec.type)}
                        title={spec.createMenu.title}
                        description={spec.createMenu.description}
                        onClick={() => onCreate(spec.type)}
                    />
                ))}
                <div className="mb-2 mt-3 flex items-center justify-between px-1">
                    <span className="text-sm font-medium" style={{ color: theme.node.muted }}>添加资源</span>
                </div>
                <ConnectionCreateOption theme={theme} icon={<Upload className="size-5" />} title="上传" description="图片、视频或音频" onClick={onUpload} />
                <ConnectionCreateOption theme={theme} icon={<Images className="size-5" />} title="从素材库选择" description="文本、图片或视频" onClick={onOpenAssetLibrary} />
            </div>
        </div>
    );
}

function computeMenuPlacement(position: Position, viewport: ViewportTransform, bounds: CanvasOverlayBounds, size: { width: number; height: number }) {
    const screenX = viewport.x + position.x * viewport.k;
    const screenY = viewport.y + position.y * viewport.k;
    const maxWidth = Math.max(160, bounds.right - bounds.left);
    const maxHeight = Math.max(120, bounds.bottom - bounds.top);
    const width = Math.min(size.width || 300, maxWidth);
    const height = Math.min(size.height || 360, maxHeight);
    const left = Math.min(Math.max(screenX, bounds.left), Math.max(bounds.left, bounds.right - width));
    const top = Math.min(Math.max(screenY, bounds.top), Math.max(bounds.top, bounds.bottom - height));
    return { left, top };
}
